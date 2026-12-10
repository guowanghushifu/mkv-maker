package remux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver/guiservertest"
)

// fakeDiscTrack describes one MakeMKV track of the target playlist.
type fakeDiscTrack struct {
	typeCode   uint32
	lang       string
	codecID    string
	codecShort string
	layout     string
	channels   string
	flags      string
}

// Target playlist 00800: video, TrueHD + its AC3 core, Chinese DD, English
// PGS + forced-only derived PGS, Chinese PGS.
var fakeDisc = []fakeDiscTrack{
	{typeCode: guiserver.TypeCodeVideo, codecID: "V_MPEGH/ISO/HEVC"},
	{typeCode: guiserver.TypeCodeAudio, lang: "eng", codecID: "A_TRUEHD", codecShort: "TrueHD", layout: "7.1", channels: "8"},
	{typeCode: guiserver.TypeCodeAudio, lang: "eng", codecID: "A_AC3", codecShort: "DD", layout: "5.1", channels: "6", flags: "2304"},
	{typeCode: guiserver.TypeCodeAudio, lang: "chi", codecID: "A_AC3", codecShort: "DD", layout: "5.1", channels: "6"},
	{typeCode: guiserver.TypeCodeSubtitles, lang: "eng", codecID: "S_HDMV/PGS"},
	{typeCode: guiserver.TypeCodeSubtitles, lang: "eng", codecID: "S_HDMV/PGS", flags: "6144"},
	{typeCode: guiserver.TypeCodeSubtitles, lang: "chi", codecID: "S_HDMV/PGS"},
}

var langNames = map[string]string{"eng": "English", "chi": "Chinese"}

func (d fakeDiscTrack) attrs() map[uint32]string {
	return map[uint32]string{
		guiserver.AttrLangCode:           d.lang,
		guiserver.AttrLangName:           langNames[d.lang],
		guiserver.AttrCodecID:            d.codecID,
		guiserver.AttrCodecShort:         d.codecShort,
		guiserver.AttrAudioChannelLayout: d.layout,
		guiserver.AttrAudioChannelsCount: d.channels,
		guiserver.AttrStreamFlags:        d.flags,
		guiserver.AttrOrderWeight:        "0",
	}
}

func (d fakeDiscTrack) info(index int) makemkv.TrackInfo {
	typ := map[uint32]string{guiserver.TypeCodeVideo: "Video", guiserver.TypeCodeAudio: "Audio", guiserver.TypeCodeSubtitles: "Subtitles"}[d.typeCode]
	info := makemkv.TrackInfo{StreamIndex: index, Type: typ, LangCode: d.lang, LangName: langNames[d.lang], CodecID: d.codecID, CodecShort: d.codecShort, ChannelLayout: d.layout}
	info.Channels = map[string]int{"8": 8, "6": 6}[d.channels]
	info.StreamFlags = map[string]uint64{"2304": 2304, "6144": 6144}[d.flags]
	return info
}

func newFakeGuiserver(writableWeights bool) *guiservertest.Server {
	tracks := make([]*guiservertest.Track, len(fakeDisc))
	for i, d := range fakeDisc {
		tracks[i] = &guiservertest.Track{
			Enabled:  true,
			Codes:    map[uint32]uint32{guiserver.AttrType: d.typeCode},
			Attrs:    d.attrs(),
			Writable: map[uint32]bool{guiserver.AttrOrderWeight: writableWeights},
		}
	}
	return &guiservertest.Server{
		Profiles: []string{"Default", "Keep All But No Core"},
		Titles: []*guiservertest.Title{
			{Source: "00001.mpls", Enabled: true, Tracks: []*guiservertest.Track{{Enabled: true, Codes: map[uint32]uint32{guiserver.AttrType: guiserver.TypeCodeVideo}}}},
			{Source: "00800.mpls", Enabled: true, Tracks: tracks},
		},
		OnSave: func(_ *guiservertest.Server, folder string) []guiservertest.Callback {
			_ = os.WriteFile(filepath.Join(folder, "Disc_t01.mkv"), []byte("exported"), 0o644)
			return []guiservertest.Callback{
				guiservertest.TotalBar(guiserver.ProgressMax / 2),
				guiservertest.Message(5036, 260, "Copy complete. 1 titles saved."),
				guiservertest.TotalBar(guiserver.ProgressMax),
			}
		},
	}
}

// parseCache mirrors what the parse stage stores in the payload.
func parseCache(t *testing.T) MakeMKVTitleCache {
	t.Helper()
	infos := make([]makemkv.TrackInfo, len(fakeDisc))
	for i, d := range fakeDisc {
		infos[i] = d.info(i)
	}
	view, err := makemkv.BuildTitleView(makemkv.TitleInfo{PlaylistName: "00800.MPLS", Tracks: infos})
	if err != nil {
		t.Fatal(err)
	}
	cache := MakeMKVTitleCache{PlaylistName: "00800.MPLS", TitleID: 1}
	for _, v := range view.Audio {
		cache.Audio = append(cache.Audio, AudioTrack{ID: v.ID, SourceIndex: v.SourceIndex, Name: v.Name, Language: v.Language, CodecLabel: v.CodecLabel, Selected: true})
	}
	for _, v := range view.Subtitles {
		cache.Subtitles = append(cache.Subtitles, SubtitleTrack{ID: v.ID, SourceIndex: v.SourceIndex, Name: v.Name, Language: v.Language, Selected: true, Forced: v.Forced})
	}
	return cache
}

type guiserverFixture struct {
	discRoot string
	final    string
	srv      *guiservertest.Server
	runner   *JobRunner
	propArgs []string
	identify string
	progress []int
	mu       sync.Mutex
}

func newGuiserverFixture(t *testing.T, writableWeights bool) *guiserverFixture {
	t.Helper()
	discRoot := filepath.Join(t.TempDir(), "Disc")
	if err := os.MkdirAll(filepath.Join(discRoot, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(discRoot, "BDMV", "index.bdmv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := &guiserverFixture{
		discRoot: discRoot,
		final:    filepath.Join(t.TempDir(), "Movie.mkv"),
		srv:      newFakeGuiserver(writableWeights),
	}
	f.runner = NewJobRunner(&stubRunner{})
	f.runner.makeMKVMode = MakeMKVModeGuiserver
	f.runner.startGuiserver = func(func(string)) (*guiserver.Session, error) { return f.srv.Connect() }
	f.runner.inspectIntermediateTrackJSON = func(context.Context, string) ([]byte, error) { return []byte(f.identify), nil }
	f.runner.runMKVPropEdit = func(_ context.Context, args []string, _ func(string)) error {
		f.propArgs = append([]string(nil), args...)
		return nil
	}
	f.runner.onProgress = func(p int) {
		f.mu.Lock()
		f.progress = append(f.progress, p)
		f.mu.Unlock()
	}
	f.runner.runMakeMKVInfo = func(context.Context, string) ([]byte, error) {
		t.Fatal("legacy makemkv flow must not run")
		return nil, nil
	}
	return f
}

type draftTrack struct {
	sourceIndex int
	name, lang  string
	selected    bool
	isDefault   bool
	forced      bool
}

func (f *guiserverFixture) request(t *testing.T, audio, subtitles []draftTrack) StartRequest {
	t.Helper()
	cache := parseCache(t)
	var payload executionPayload
	payload.Source.Name = "Disc"
	payload.Source.Path = f.discRoot
	payload.Source.Type = "bdmv"
	payload.BDInfo.PlaylistName = "00800.MPLS"
	payload.Draft.PlaylistName = "00800.MPLS"
	payload.Draft.Video = VideoTrack{Name: "Main Video"}
	for _, a := range audio {
		payload.Draft.Audio = append(payload.Draft.Audio, AudioTrack{SourceIndex: a.sourceIndex, Name: a.name, Language: a.lang, Selected: a.selected, Default: a.isDefault})
	}
	for _, s := range subtitles {
		payload.Draft.Subtitles = append(payload.Draft.Subtitles, SubtitleTrack{SourceIndex: s.sourceIndex, Name: s.name, Language: s.lang, Selected: s.selected, Default: s.isDefault, Forced: s.forced})
	}
	raw, _ := json.Marshal(cache)
	payload.Draft.MakeMKV = raw
	payload.OutputPath = f.final
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return StartRequest{SourceName: "Disc", OutputPath: f.final, PlaylistName: "00800.MPLS", PayloadJSON: string(body)}
}

func identifyJSON(tracks ...[3]string) string {
	type track struct {
		Type       string            `json:"type"`
		CodecID    string            `json:"codec_id"`
		Properties map[string]string `json:"properties"`
	}
	out := struct {
		Tracks []track `json:"tracks"`
	}{}
	for _, t := range tracks {
		out.Tracks = append(out.Tracks, track{Type: t[0], CodecID: t[1], Properties: map[string]string{"language": t[2]}})
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func (f *guiserverFixture) assertCleanedUp(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.final), guiserverWorkDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected work dir to be removed, stat err=%v", err)
	}
}

func TestGuiserverExportSelectsTracksAndRelabelsHeaders(t *testing.T) {
	f := newGuiserverFixture(t, false)
	f.identify = identifyJSON(
		[3]string{"video", "V_MPEGH/ISO/HEVC", "und"},
		[3]string{"audio", "A_TRUEHD", "eng"},
		[3]string{"audio", "A_AC3", "chi"},
		[3]string{"subtitles", "S_HDMV/PGS", "chi"},
	)
	req := f.request(t,
		[]draftTrack{{0, "English TrueHD 7.1", "eng", true, true, false}, {1, "国语 DD 5.1", "chi", true, false, false}},
		[]draftTrack{{0, "English", "eng", false, false, false}, {1, "简体中文", "chi", true, true, true}},
	)

	var log strings.Builder
	_, _, err := f.runner.Execute(context.Background(), req, func(s string) { log.WriteString(s) })
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log.String())
	}

	if want := filepath.Join(f.discRoot, "BDMV", "index.bdmv"); f.srv.Opened != want {
		t.Fatalf("opened %q want %q", f.srv.Opened, want)
	}
	if f.srv.Profile != 1 {
		t.Fatalf("expected nocore profile index 1, got %d", f.srv.Profile)
	}
	if f.srv.Titles[0].Enabled || !f.srv.Titles[1].Enabled {
		t.Fatal("only the target playlist must stay enabled")
	}
	wantEnabled := []bool{true, true, false, true, false, false, true}
	for j, want := range wantEnabled {
		if got := f.srv.TrackEnabled(1, j); got != want {
			t.Fatalf("track %d enabled=%v want %v", j, got, want)
		}
	}
	if len(f.srv.SetInfoCalls) != 0 {
		t.Fatalf("natural order must not touch order weights: %+v", f.srv.SetInfoCalls)
	}
	if !strings.HasPrefix(f.srv.OutputFolder, filepath.Join(filepath.Dir(f.final), guiserverWorkDirName)+string(filepath.Separator)) {
		t.Fatalf("output folder %q must be inside the output directory", f.srv.OutputFolder)
	}

	wantProp := []string{
		filepath.Join(f.srv.OutputFolder, "Disc_t01.mkv"),
		"--edit", "track:v1", "--set", "name=Main Video",
		"--edit", "track:a1", "--set", "language=eng", "--set", "name=English TrueHD 7.1", "--set", "flag-default=1",
		"--edit", "track:a2", "--set", "language=zh-Hans", "--set", "name=国语 DD 5.1", "--set", "flag-default=0",
		"--edit", "track:s1", "--set", "language=zh-Hans", "--set", "name=简体中文", "--set", "flag-default=1", "--set", "flag-forced=1",
	}
	if !slices.Equal(f.propArgs, wantProp) {
		t.Fatalf("mkvpropedit args\n got %q\nwant %q", f.propArgs, wantProp)
	}
	if data, err := os.ReadFile(f.final); err != nil || string(data) != "exported" {
		t.Fatalf("final output: %q %v", data, err)
	}
	if !slices.Equal(f.progress, []int{50, 99}) {
		t.Fatalf("progress %v", f.progress)
	}
	if !strings.Contains(log.String(), "Copy complete. 1 titles saved.") {
		t.Fatalf("expected makemkv messages in the task log:\n%s", log.String())
	}
	if !f.srv.Exited {
		t.Fatal("expected makemkvcon to be asked to exit")
	}
	f.assertCleanedUp(t)
}

func TestGuiserverCustomOrderWritesOrderWeights(t *testing.T) {
	f := newGuiserverFixture(t, true)
	f.identify = identifyJSON(
		[3]string{"video", "V_MPEGH/ISO/HEVC", "und"},
		[3]string{"audio", "A_AC3", "chi"},
		[3]string{"audio", "A_TRUEHD", "eng"},
		[3]string{"subtitles", "S_HDMV/PGS", "chi"},
		[3]string{"subtitles", "S_HDMV/PGS", "eng"},
	)
	req := f.request(t,
		[]draftTrack{{1, "国语", "chi", true, true, false}, {0, "English", "eng", true, false, false}},
		[]draftTrack{{1, "简体中文", "chi", true, true, false}, {0, "English", "eng", true, false, false}},
	)
	if _, _, err := f.runner.Execute(context.Background(), req, nil); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var weights []string
	for _, call := range f.srv.SetInfoCalls {
		if call.Attr != guiserver.AttrOrderWeight {
			t.Fatalf("unexpected attribute write %+v", call)
		}
		weights = append(weights, call.Value)
	}
	// video(0)=1, chi DD(3)=2, TrueHD(1)=3, chi PGS(6)=4, eng PGS(4)=5
	got := []string{
		f.srv.Titles[1].Tracks[0].Attrs[guiserver.AttrOrderWeight],
		f.srv.Titles[1].Tracks[3].Attrs[guiserver.AttrOrderWeight],
		f.srv.Titles[1].Tracks[1].Attrs[guiserver.AttrOrderWeight],
		f.srv.Titles[1].Tracks[6].Attrs[guiserver.AttrOrderWeight],
		f.srv.Titles[1].Tracks[4].Attrs[guiserver.AttrOrderWeight],
	}
	if !slices.Equal(got, []string{"1", "2", "3", "4", "5"}) || len(weights) != 5 {
		t.Fatalf("weights %v (calls %v)", got, weights)
	}
	if _, err := os.Stat(f.final); err != nil {
		t.Fatalf("final output missing: %v", err)
	}
}

func TestGuiserverFailsWhenExportedOrderDoesNotMatch(t *testing.T) {
	f := newGuiserverFixture(t, true)
	// MakeMKV ignored the weights: natural order came out.
	f.identify = identifyJSON(
		[3]string{"video", "V_MPEGH/ISO/HEVC", "und"},
		[3]string{"audio", "A_TRUEHD", "eng"},
		[3]string{"audio", "A_AC3", "chi"},
	)
	req := f.request(t,
		[]draftTrack{{1, "国语", "chi", true, true, false}, {0, "English", "eng", true, false, false}},
		[]draftTrack{{0, "English", "eng", false, false, false}, {1, "简体中文", "chi", false, false, false}},
	)
	_, _, err := f.runner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "track order was not applied") {
		t.Fatalf("expected order verification failure, got %v", err)
	}
	if f.propArgs != nil {
		t.Fatal("mkvpropedit must not run on a mis-ordered file")
	}
	if _, err := os.Stat(f.final); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("final output must not be created")
	}
	f.assertCleanedUp(t)
}

func TestGuiserverFallsBackToCLIWhenOrderWeightIsReadOnly(t *testing.T) {
	f := newGuiserverFixture(t, false)
	legacyErr := errors.New("legacy flow reached")
	f.runner.runMakeMKVInfo = func(context.Context, string) ([]byte, error) { return nil, legacyErr }
	f.runner.tempDir = func() string { return t.TempDir() }
	req := f.request(t,
		[]draftTrack{{1, "国语", "chi", true, true, false}, {0, "English", "eng", true, false, false}},
		nil,
	)
	var log strings.Builder
	_, _, err := f.runner.Execute(context.Background(), req, func(s string) { log.WriteString(s) })
	if !errors.Is(err, legacyErr) {
		t.Fatalf("expected the legacy flow to run, got %v", err)
	}
	if f.srv.OutputFolder != "" {
		t.Fatal("guiserver must not start saving before falling back")
	}
	if !strings.Contains(log.String(), "falling back") {
		t.Fatalf("expected a fallback note in the log:\n%s", log.String())
	}
	f.assertCleanedUp(t)
}

func TestGuiserverRejectsTracksThatChangedSinceParsing(t *testing.T) {
	f := newGuiserverFixture(t, false)
	f.srv.Titles[1].Tracks[3].Attrs[guiserver.AttrLangCode] = "jpn"
	req := f.request(t, []draftTrack{{0, "English", "eng", true, true, false}}, nil)
	_, _, err := f.runner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "changed since parsing") {
		t.Fatalf("expected consistency failure, got %v", err)
	}
	if f.srv.OutputFolder != "" {
		t.Fatal("nothing may be exported after a consistency failure")
	}
}

func TestGuiserverReportsMakeMKVSaveFailure(t *testing.T) {
	f := newGuiserverFixture(t, false)
	f.srv.OnSave = func(*guiservertest.Server, string) []guiservertest.Callback {
		return []guiservertest.Callback{guiservertest.Message(5037, 516, "Copy complete. 0 titles saved, 1 failed.")}
	}
	req := f.request(t, []draftTrack{{0, "English", "eng", true, true, false}}, nil)
	_, _, err := f.runner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "0 titles saved, 1 failed") {
		t.Fatalf("expected save failure, got %v", err)
	}
	f.assertCleanedUp(t)
}

func TestGuiserverStopCancelsMakeMKVJobAndCleansUp(t *testing.T) {
	f := newGuiserverFixture(t, false)
	f.srv.HoldSave = true
	saving := make(chan struct{})
	f.srv.OnSave = func(_ *guiservertest.Server, folder string) []guiservertest.Callback {
		_ = os.WriteFile(filepath.Join(folder, "partial.mkv"), []byte("partial"), 0o644)
		close(saving)
		return []guiservertest.Callback{guiservertest.TotalBar(guiserver.ProgressMax / 4)}
	}
	req := f.request(t, []draftTrack{{0, "English", "eng", true, true, false}}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-saving
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, _, err := f.runner.Execute(ctx, req, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if !f.srv.Canceled {
		t.Fatal("expected apCallCancelAllJobs")
	}
	if _, err := os.Stat(f.final); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("final output must not exist after stop")
	}
	f.assertCleanedUp(t)
}

func TestManagerRunsGuiserverTaskWithPreviewAndProgress(t *testing.T) {
	f := newGuiserverFixture(t, false)
	f.identify = identifyJSON(
		[3]string{"video", "V_MPEGH/ISO/HEVC", "und"},
		[3]string{"audio", "A_TRUEHD", "eng"},
	)
	m := NewManager(&stubRunner{})
	defer m.Close()
	m.SetMakeMKVMode("guiserver")
	m.executor.startGuiserver = f.runner.startGuiserver
	m.executor.inspectIntermediateTrackJSON = f.runner.inspectIntermediateTrackJSON
	m.executor.runMKVPropEdit = f.runner.runMKVPropEdit

	task, err := m.Start(f.request(t, []draftTrack{{0, "English", "eng", true, true, false}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(task.CommandPreview, "makemkvcon guiserver A0001+std") {
		t.Fatalf("preview %q", task.CommandPreview)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, _ := m.Current()
		if current.Status != "running" {
			if current.Status != "succeeded" || current.ProgressPercent != 100 {
				logText, _ := m.CurrentLog()
				t.Fatalf("task %+v\n%s", current, logText)
			}
			if !strings.Contains(current.CommandPreview, "mkvpropedit") {
				t.Fatalf("final preview should list the header edits: %q", current.CommandPreview)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("task did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNormalizeMakeMKVMode(t *testing.T) {
	cases := map[string]string{"": MakeMKVModeGuiserver, "guiserver": MakeMKVModeGuiserver, " CLI ": MakeMKVModeCLI, "bogus": MakeMKVModeGuiserver}
	for in, want := range cases {
		if got := NormalizeMakeMKVMode(in); got != want {
			t.Fatalf("%q -> %q want %q", in, got, want)
		}
	}
}

func TestGuiserverOpenPath(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bdmv"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bdmv", "INDEX.BDMV"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := guiserverOpenPath(root), filepath.Join(root, "bdmv", "INDEX.BDMV"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := guiserverOpenPath("/bd/Movie.ISO"); got != "/bd/Movie.ISO" {
		t.Fatalf("iso path %q", got)
	}
	if got := guiserverOpenPath("/bd/Disc/BDMV"); got != "/bd/Disc/BDMV/index.bdmv" {
		t.Fatalf("bdmv dir %q", got)
	}
}

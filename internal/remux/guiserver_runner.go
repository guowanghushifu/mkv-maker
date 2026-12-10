package remux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

const (
	// MakeMKVModeCLI is the legacy two-stage flow: `makemkvcon mkv` exports the
	// whole playlist, then mkvmerge selects and relabels tracks.
	MakeMKVModeCLI = "cli"
	// MakeMKVModeGuiserver drives `makemkvcon guiserver` like the official GUI:
	// only the wanted tracks are exported, in one pass.
	MakeMKVModeGuiserver = "guiserver"

	// guiserverWorkDirName lives next to the final output so the finished file
	// is renamed, never copied, across mount points.
	guiserverWorkDirName = ".mkv-maker-tmp"
	// nocoreProfileName is <name> of docker/makemkv/defaults/nocore.mmcp.xml.
	nocoreProfileName = "Keep All But No Core"

	guiserverCancelWait = 30 * time.Second
	guiserverCloseWait  = 10 * time.Second
)

// errGuiserverFallback means guiserver cannot honour this job before any data
// was written; the job is re-run with the legacy CLI flow.
var errGuiserverFallback = errors.New("guiserver cannot honour this job")

// NormalizeMakeMKVMode maps MAKEMKV_MODE to a known mode (default guiserver).
func NormalizeMakeMKVMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), MakeMKVModeCLI) {
		return MakeMKVModeCLI
	}
	return MakeMKVModeGuiserver
}

func (r *JobRunner) usesGuiserver(draft Draft) bool {
	return r != nil && r.makeMKVMode == MakeMKVModeGuiserver && !strings.EqualFold(filepath.Ext(draft.SourcePath), ".mkv")
}

// guiserverTrack is one MakeMKV track of the target title.
type guiserverTrack struct {
	handle uint64
	info   makemkv.TrackInfo
}

// guiserverExport is what will be written: enabled stream indexes in output order.
type guiserverExport struct {
	video     []int
	audio     []int
	subtitles []int
}

func (e guiserverExport) order() []int {
	return slices.Concat(e.video, e.audio, e.subtitles)
}

func (e guiserverExport) naturalOrder() bool {
	return slices.IsSorted(e.audio) && slices.IsSorted(e.subtitles)
}

func (r *JobRunner) executeGuiserver(ctx context.Context, draft Draft, onOutput func(string)) error {
	emit := func(format string, args ...any) {
		if onOutput != nil {
			onOutput(fmt.Sprintf(format, args...) + "\n")
		}
	}

	finalPath := draft.OutputPath
	workRoot := filepath.Join(filepath.Dir(finalPath), guiserverWorkDirName)
	// Only one task runs at a time, so anything here is left over from an
	// interrupted task.
	if err := os.RemoveAll(workRoot); err != nil {
		return err
	}
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(workRoot); err != nil {
			emit("cleanup guiserver work dir failed dir=%s err=%v", workRoot, err)
			return
		}
		emit("cleanup guiserver work dir finished dir=%s", workRoot)
	}()
	workDir, err := os.MkdirTemp(workRoot, "task-")
	if err != nil {
		return err
	}

	openPath := guiserverOpenPath(makeMKVSourcePath(draft))
	emit("guiserver stage start open=%s playlist=%s workDir=%s finalOutput=%s", openPath, draft.Playlist, workDir, finalPath)

	var sess *guiserver.Session
	var mark guiserver.JobMark
	err = r.withMakeMKVDate(ctx, func() error {
		var startErr error
		sess, startErr = r.startGuiserver(func(line string) { emit("makemkvcon: %s", line) })
		if startErr != nil {
			return fmt.Errorf("start makemkvcon guiserver: %w", startErr)
		}
		sess.OnMessage = func(m guiserver.Message) { emit("%s", m.Text) }
		if err := r.guiserverSelectProfile(sess, emit); err != nil {
			return err
		}
		mark = sess.Mark()
		return sess.OpenFile(openPath)
	})
	if sess != nil {
		defer func() {
			if closeErr := sess.Close(guiserverCloseWait); closeErr != nil {
				emit("makemkvcon guiserver exit: %v", closeErr)
			}
		}()
	}
	if err != nil {
		return err
	}

	if err := sess.WaitJob(ctx, mark); err != nil {
		return r.guiserverStop(ctx, sess, err, emit)
	}
	for _, box := range sess.TakeErrorBoxes() {
		emit("makemkv reported an error while opening the source: %s", box.Text)
	}

	tracks, err := guiserverSelectTitle(sess, draft.Playlist)
	if err != nil {
		return err
	}
	export, err := guiserverPlanExport(draft, tracks)
	if err != nil {
		return err
	}
	if err := guiserverApplySelection(sess, tracks, export, emit); err != nil {
		return err
	}

	saving := false
	lastPercent := -1
	sess.OnProgress = func(total uint32) {
		if !saving {
			return
		}
		percent := min(int(uint64(total)*100/guiserver.ProgressMax), 99)
		if percent != lastPercent {
			lastPercent = percent
			r.reportProgress(percent)
		}
	}
	if err := sess.SetOutputFolder(workDir); err != nil {
		return err
	}
	mark = sess.Mark()
	saving = true
	emit("guiserver save start tracks=%s", describeStreamOrder(tracks, export))
	if err := sess.SaveAllSelectedTitlesToMkv(); err != nil {
		return err
	}
	if err := sess.WaitJob(ctx, mark); err != nil {
		return r.guiserverStop(ctx, sess, err, emit)
	}
	saving = false
	if boxes := sess.TakeErrorBoxes(); len(boxes) > 0 {
		return fmt.Errorf("makemkv failed to save the title: %s", boxes[len(boxes)-1].Text)
	}

	exported, err := defaultLocateIntermediateMKV(workDir)
	if err != nil {
		emit("guiserver output locate failed workDir=%s entries=%s err=%v", workDir, describeDirEntries(workDir), err)
		return err
	}
	emit("guiserver save completed file=%s state=%s", exported, describeFileState(exported))

	if err := r.verifyGuiserverOutput(ctx, exported, tracks, export, emit); err != nil {
		return err
	}
	propArgs := BuildMKVPropEditArgs(exported, draft)
	r.emitCommandPreview(guiserverCommandPreview(draft) + "\n\n" + FormatCommandPreview("mkvpropedit", propArgs))
	if err := r.runMKVPropEdit(ctx, propArgs, onOutput); err != nil {
		return fmt.Errorf("mkvpropedit: %w", err)
	}
	if err := r.finalizeOutput(exported, finalPath); err != nil {
		emit("finalize output failed from=%s to=%s err=%v", exported, finalPath, err)
		return err
	}
	emit("finalize output completed finalOutput=%s state=%s", finalPath, describeFileState(finalPath))
	return nil
}

// withMakeMKVDate runs fn inside the MAKEMKV_EXPIRE_DATE window, which covers
// process start-up and opening the source, like the CLI flow did.
func (r *JobRunner) withMakeMKVDate(ctx context.Context, fn func() error) error {
	_, err := makemkv.RunWithCommandDateOverride(r.makeMKVDateOverride, ctx, func(context.Context) (struct{}, error) {
		return struct{}{}, fn()
	})
	return err
}

func (r *JobRunner) defaultStartGuiserver(onStderr func(string)) (*guiserver.Session, error) {
	return guiserver.Start(guiserver.Options{
		Binary:   makemkvconBinaryPath,
		Env:      append(os.Environ(), "HOME=/config"),
		OnStderr: onStderr,
	})
}

func (r *JobRunner) defaultRunMKVPropEdit(ctx context.Context, args []string, onOutput func(string)) error {
	_, err := MKVMergeRunner{Binary: "mkvpropedit"}.Run(ctx, Draft{}, args, onOutput)
	return err
}

func (r *JobRunner) reportProgress(percent int) {
	if r != nil && r.onProgress != nil {
		r.onProgress(percent)
	}
}

// guiserverStop turns a failed wait into the task error, cancelling the
// MakeMKV job first when the task itself was cancelled.
func (r *JobRunner) guiserverStop(ctx context.Context, sess *guiserver.Session, err error, emit func(string, ...any)) error {
	if ctx.Err() == nil {
		return err
	}
	emit("cancelling makemkv job")
	if cancelErr := sess.CancelJob(guiserverCancelWait); cancelErr != nil {
		emit("cancel makemkv job: %v", cancelErr)
	}
	return ctx.Err()
}

// guiserverSelectProfile loads the string table and selects the nocore
// profile; it must run before OpenFile because switching rebuilds the titles.
func (r *JobRunner) guiserverSelectProfile(sess *guiserver.Session, emit func(string, ...any)) error {
	if version, _, err := sess.AppGetString(guiserver.AppStrVersion, 0, 0); err == nil {
		emit("makemkvcon guiserver connected version=%s", version)
	}
	if err := sess.LoadLanguageTable(); err != nil {
		emit("makemkv string table unavailable: %v", err)
	}
	profiles, err := sess.Profiles()
	if err != nil {
		return err
	}
	index := slices.IndexFunc(profiles, func(name string) bool {
		return strings.EqualFold(strings.TrimSpace(name), nocoreProfileName)
	})
	if index < 0 {
		return fmt.Errorf("makemkv profile %q not found (have %q); copy nocore.mmcp.xml into app_DataDir (/config/data)", nocoreProfileName, profiles)
	}
	active, err := sess.SetProfile(index)
	if err != nil {
		return err
	}
	if active != index {
		return fmt.Errorf("makemkv did not switch to profile %q", nocoreProfileName)
	}
	return nil
}

// guiserverSelectTitle enables only the title of the wanted playlist and
// returns its tracks with their MakeMKV attributes.
func guiserverSelectTitle(sess *guiserver.Session, playlist string) ([]guiserverTrack, error) {
	want := normalizePlaylistValue(playlist)
	titles := sess.Titles()
	target := -1
	seen := make([]string, 0, len(titles))
	for i, title := range titles {
		source, err := sess.Info(title.Handle, guiserver.AttrSourceFileName)
		if err != nil {
			return nil, err
		}
		seen = append(seen, source.Text)
		if target < 0 && normalizePlaylistValue(source.Text) == want {
			target = i
		}
	}
	if target < 0 {
		return nil, fmt.Errorf("playlist %s not found in makemkv titles %q", want, seen)
	}
	for i, title := range titles {
		if err := sess.SetEnabled(title.Handle, i == target); err != nil {
			return nil, err
		}
	}

	tracks := make([]guiserverTrack, 0, len(titles[target].Tracks))
	for j, handle := range titles[target].Tracks {
		if handle == 0 {
			return nil, fmt.Errorf("makemkv title %s track %d has no handle", want, j)
		}
		info, err := guiserverTrackInfo(sess, handle, j)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, guiserverTrack{handle: handle, info: info})
	}
	return tracks, nil
}

// guiserverTrackInfo reads the attributes `makemkvcon info --robot` prints as
// SINFO lines, so the robot filtering rules apply unchanged.
func guiserverTrackInfo(sess *guiserver.Session, handle uint64, index int) (makemkv.TrackInfo, error) {
	text := func(attr uint32) (string, error) {
		v, err := sess.Info(handle, attr)
		return strings.TrimSpace(v.Text), err
	}
	track := makemkv.TrackInfo{StreamIndex: index}
	typ, err := sess.Info(handle, guiserver.AttrType)
	if err != nil {
		return track, err
	}
	switch typ.Code {
	case guiserver.TypeCodeVideo:
		track.Type = "Video"
	case guiserver.TypeCodeAudio:
		track.Type = "Audio"
	case guiserver.TypeCodeSubtitles:
		track.Type = "Subtitles"
	default:
		track.Type = typ.Text
	}
	fields := []struct {
		attr uint32
		dst  *string
	}{
		{guiserver.AttrLangCode, &track.LangCode},
		{guiserver.AttrLangName, &track.LangName},
		{guiserver.AttrCodecID, &track.CodecID},
		{guiserver.AttrCodecShort, &track.CodecShort},
		{guiserver.AttrCodecLong, &track.CodecLong},
		{guiserver.AttrTreeInfo, &track.DisplayName},
		{guiserver.AttrMkvFlags, &track.MkvFlags},
		{guiserver.AttrMkvFlagsText, &track.MkvFlagsText},
		{guiserver.AttrAudioChannelLayout, &track.ChannelLayout},
	}
	for _, f := range fields {
		if *f.dst, err = text(f.attr); err != nil {
			return track, err
		}
	}
	channels, err := text(guiserver.AttrAudioChannelsCount)
	if err != nil {
		return track, err
	}
	track.Channels, _ = strconv.Atoi(channels)
	flags, err := text(guiserver.AttrStreamFlags)
	if err != nil {
		return track, err
	}
	track.StreamFlags, _ = strconv.ParseUint(flags, 0, 64)
	return track, nil
}

// guiserverPlanExport maps the draft (built from the parse-time robot output)
// onto the live guiserver tracks. Any disagreement fails the task: guessing
// could label a track with the wrong language.
func guiserverPlanExport(draft Draft, tracks []guiserverTrack) (guiserverExport, error) {
	infos := make([]makemkv.TrackInfo, len(tracks))
	for i, t := range tracks {
		infos[i] = t.info
	}
	view, err := makemkv.BuildTitleView(makemkv.TitleInfo{PlaylistName: draft.Playlist, Tracks: infos})
	if err != nil {
		return guiserverExport{}, err
	}
	if err := checkCacheMatchesView(draft.MakeMKV, view); err != nil {
		return guiserverExport{}, err
	}

	var export guiserverExport
	for _, t := range tracks {
		if t.info.Type == "Video" {
			export.video = append(export.video, t.info.StreamIndex)
		}
	}
	if len(export.video) == 0 {
		return guiserverExport{}, errors.New("makemkv title has no video track")
	}
	audioStreams := streamIndexBySourceIndex(view.Audio)
	for _, track := range draft.Audio {
		if !track.Selected {
			continue
		}
		stream, ok := audioStreams[track.SourceIndex]
		if !ok {
			return guiserverExport{}, fmt.Errorf("audio sourceIndex %d is out of range", track.SourceIndex)
		}
		export.audio = append(export.audio, stream)
	}
	subtitleStreams := streamIndexBySourceIndex(view.Subtitles)
	for _, track := range draft.Subtitles {
		if !track.Selected {
			continue
		}
		stream, ok := subtitleStreams[track.SourceIndex]
		if !ok {
			return guiserverExport{}, fmt.Errorf("subtitle sourceIndex %d is out of range", track.SourceIndex)
		}
		export.subtitles = append(export.subtitles, stream)
	}
	return export, nil
}

func streamIndexBySourceIndex(tracks []makemkv.VisibleTrack) map[int]int {
	out := make(map[int]int, len(tracks))
	for _, t := range tracks {
		out[t.SourceIndex] = t.StreamIndex
	}
	return out
}

func checkCacheMatchesView(cache MakeMKVTitleCache, view makemkv.TitleView) error {
	if len(cache.Audio) != len(view.Audio) || len(cache.Subtitles) != len(view.Subtitles) {
		return fmt.Errorf("makemkv tracks changed since parsing: audio %d -> %d, subtitles %d -> %d",
			len(cache.Audio), len(view.Audio), len(cache.Subtitles), len(view.Subtitles))
	}
	for i, want := range cache.Audio {
		got := view.Audio[i]
		if want.SourceIndex != got.SourceIndex || !strings.EqualFold(want.Language, got.Language) || want.CodecLabel != got.CodecLabel {
			return fmt.Errorf("makemkv audio track %d changed since parsing: %s %s -> %s %s",
				want.SourceIndex, want.Language, want.CodecLabel, got.Language, got.CodecLabel)
		}
	}
	for i, want := range cache.Subtitles {
		got := view.Subtitles[i]
		if want.SourceIndex != got.SourceIndex || !strings.EqualFold(want.Language, got.Language) {
			return fmt.Errorf("makemkv subtitle track %d changed since parsing: %s -> %s",
				want.SourceIndex, want.Language, got.Language)
		}
	}
	return nil
}

// guiserverApplySelection checks exactly the planned tracks and, when the
// user reordered tracks, writes ascending order weights.
func guiserverApplySelection(sess *guiserver.Session, tracks []guiserverTrack, export guiserverExport, emit func(string, ...any)) error {
	order := export.order()
	if !export.naturalOrder() {
		for _, stream := range order {
			weight, err := sess.Info(tracks[stream].handle, guiserver.AttrOrderWeight)
			if err != nil {
				return err
			}
			if !weight.Writable {
				emit("makemkv track %d order weight is not writable (current=%q)", stream, weight.Text)
				return fmt.Errorf("%w: custom track order needs a writable order weight", errGuiserverFallback)
			}
		}
	}

	enabled := make(map[int]bool, len(order))
	for _, stream := range order {
		enabled[stream] = true
	}
	for _, t := range tracks {
		if err := sess.SetEnabled(t.handle, enabled[t.info.StreamIndex]); err != nil {
			return err
		}
	}
	if export.naturalOrder() {
		return nil
	}
	for position, stream := range order {
		if _, err := sess.SetInfo(tracks[stream].handle, guiserver.AttrOrderWeight, strconv.Itoa(position+1)); err != nil {
			return err
		}
	}
	emit("makemkv order weights set for custom track order %v", order)
	return nil
}

type identifiedTrack struct {
	Type       string `json:"type"`
	CodecID    string `json:"codec_id"`
	Properties struct {
		Language string `json:"language"`
	} `json:"properties"`
}

// verifyGuiserverOutput reads the exported file's headers (mkvmerge -J, no
// remux) and checks that the tracks came out in the planned order.
func (r *JobRunner) verifyGuiserverOutput(ctx context.Context, path string, tracks []guiserverTrack, export guiserverExport, emit func(string, ...any)) error {
	raw, err := r.inspectIntermediateTrackJSON(ctx, path)
	if err != nil {
		return fmt.Errorf("identify exported mkv: %w", err)
	}
	var identified struct {
		Tracks []identifiedTrack `json:"tracks"`
	}
	if err := json.Unmarshal(raw, &identified); err != nil {
		return fmt.Errorf("identify exported mkv: %w", err)
	}
	byType := map[string][]identifiedTrack{}
	for _, t := range identified.Tracks {
		byType[t.Type] = append(byType[t.Type], t)
	}
	// Every video track is kept, as before; MakeMKV may combine video layers,
	// so a different video count is only noted. Audio and subtitles are
	// relabelled by position and must match exactly.
	if got := len(byType["video"]); got != len(export.video) {
		emit("note: exported mkv has %d video tracks, makemkv listed %d", got, len(export.video))
	}
	groups := []struct {
		kind    string
		streams []int
	}{{"audio", export.audio}, {"subtitles", export.subtitles}}
	for _, g := range groups {
		got := byType[g.kind]
		if len(got) != len(g.streams) {
			return fmt.Errorf("exported mkv has %d %s tracks, expected %d", len(got), g.kind, len(g.streams))
		}
		for k, stream := range g.streams {
			want := tracks[stream].info
			if normalizeLanguage(got[k].Properties.Language) != normalizeLanguage(want.LangCode) {
				return fmt.Errorf("exported %s track %d has language %q, expected %q (makemkv track %d); track order was not applied",
					g.kind, k+1, got[k].Properties.Language, want.LangCode, stream)
			}
			if !sameCodec(got[k].CodecID, want.CodecID) {
				emit("note: exported %s track %d codec %s, makemkv reported %s", g.kind, k+1, got[k].CodecID, want.CodecID)
			}
		}
	}
	return nil
}

func normalizeLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		return "und"
	}
	return lang
}

func sameCodec(a, b string) bool {
	a, b = strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	return a == b || b == "" || (strings.Contains(a, "PCM") && strings.Contains(b, "PCM"))
}

// BuildMKVPropEditArgs writes the same header values the mkvmerge flow set
// (names, languages, default/forced flags) without touching the payload.
// Tracks are addressed per type in output order (track:a1 = first audio).
func BuildMKVPropEditArgs(path string, d Draft) []string {
	args := []string{path}
	if d.Video.Name != "" {
		args = append(args, "--edit", "track:v1", "--set", "name="+d.Video.Name)
	}
	edit := func(selector, language, name string, isDefault bool) {
		args = append(args, "--edit", selector)
		if strings.TrimSpace(language) != "" {
			args = append(args, "--set", "language="+mkvmergeTrackLanguage(language))
		}
		args = append(args, "--set", "name="+name, "--set", "flag-default="+flagValue(isDefault))
	}
	audio := 0
	for _, track := range d.Audio {
		if track.Selected {
			audio++
			edit(fmt.Sprintf("track:a%d", audio), track.Language, track.Name, track.Default)
		}
	}
	subtitles := 0
	for _, track := range d.Subtitles {
		if track.Selected {
			subtitles++
			edit(fmt.Sprintf("track:s%d", subtitles), track.Language, track.Name, track.Default)
			if track.Forced {
				args = append(args, "--set", "flag-forced=1")
			}
		}
	}
	return args
}

func flagValue(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// guiserverOpenPath returns what the GUI's "Open files" would pass: the ISO
// itself or BDMV/index.bdmv.
func guiserverOpenPath(source string) string {
	source = strings.TrimSpace(source)
	if strings.EqualFold(filepath.Ext(source), ".iso") {
		return source
	}
	bdmv := source
	if !strings.EqualFold(filepath.Base(source), "BDMV") {
		bdmv = filepath.Join(source, entryNameFold(source, "BDMV"))
	}
	return filepath.Join(bdmv, entryNameFold(bdmv, "index.bdmv"))
}

// entryNameFold returns the on-disk spelling of name in dir, or name itself.
func entryNameFold(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}
	for _, entry := range entries {
		if entry.Name() == name {
			return name
		}
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			return entry.Name()
		}
	}
	return name
}

func describeStreamOrder(tracks []guiserverTrack, export guiserverExport) string {
	parts := make([]string, 0, len(tracks))
	for _, stream := range export.order() {
		info := tracks[stream].info
		parts = append(parts, fmt.Sprintf("#%d:%s/%s/%s", stream, info.Type, info.LangCode, info.CodecID))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// guiserverCommandPreview describes the export; guiserver has no command line.
func guiserverCommandPreview(d Draft) string {
	lines := []string{
		"makemkvcon guiserver A0001+std",
		"  open " + guiserverOpenPath(makeMKVSourcePath(d)),
		"  profile " + nocoreProfileName,
		"  title " + d.Playlist,
		"  output " + d.OutputPath,
	}
	if d.Video.Name != "" {
		lines = append(lines, "  video name="+d.Video.Name)
	}
	n := 0
	for _, t := range d.Audio {
		if t.Selected {
			n++
			lines = append(lines, fmt.Sprintf("  audio %d: %s %s %q%s", n, t.ID, mkvmergeTrackLanguage(t.Language), t.Name, flagSuffix(t.Default, false)))
		}
	}
	n = 0
	for _, t := range d.Subtitles {
		if t.Selected {
			n++
			lines = append(lines, fmt.Sprintf("  subtitle %d: %s %s %q%s", n, t.ID, mkvmergeTrackLanguage(t.Language), t.Name, flagSuffix(t.Default, t.Forced)))
		}
	}
	return strings.Join(lines, "\n")
}

func flagSuffix(isDefault, forced bool) string {
	s := ""
	if isDefault {
		s += " default"
	}
	if forced {
		s += " forced"
	}
	return s
}

package guiserver

import (
	"context"
	"io"
	"reflect"
	"sync"
	"testing"
)

func TestFindTitleByPlaylist(t *testing.T) {
	coll := TitleCollection{
		Titles: []Title{
			{Index: 0, Handle: 0x100, SourceFileName: "00010.mpls"},
			{Index: 1, Handle: 0x200, SourceFileName: "00800.MPLS"},
		},
	}

	got, err := FindTitleByPlaylist(coll, "00800")
	if err != nil {
		t.Fatalf("FindTitleByPlaylist(00800) error: %v", err)
	}
	if got.Handle != 0x200 {
		t.Fatalf("got handle %#x, want 0x200", got.Handle)
	}

	got, err = FindTitleByPlaylist(coll, "00010.mpls")
	if err != nil {
		t.Fatalf("FindTitleByPlaylist(00010.mpls) error: %v", err)
	}
	if got.Handle != 0x100 {
		t.Fatalf("got handle %#x, want 0x100", got.Handle)
	}

	if _, err := FindTitleByPlaylist(coll, ""); err == nil {
		t.Fatal("expected error for empty playlist")
	}
	if _, err := FindTitleByPlaylist(coll, "00999"); err == nil {
		t.Fatal("expected error for missing playlist")
	}
}

func TestCollectVisibleTracksFilteringAndCodecLabels(t *testing.T) {
	title := Title{
		Index:          0,
		Handle:         0x100,
		SourceFileName: "00800.mpls",
		Tracks: []Track{
			{Index: 0, Handle: 0x101, Type: "Video", Enabled: true, CodecShort: "HEVC"},
			{
				Index:         1,
				Handle:        0x102,
				Type:          "Audio",
				Enabled:       true,
				LangCode:      "eng",
				LangName:      "English",
				CodecID:       "A_TRUEHD",
				CodecShort:    "TrueHD",
				AudioChannels: 8,
				ChannelLayout: "7.1",
				TreeInfo:      "TrueHD Surround 7.1 English",
				MkvFlags:      "d",
			},
			{
				Index:         2,
				Handle:        0x103,
				Type:          "Audio",
				Enabled:       false,
				LangCode:      "eng",
				LangName:      "English",
				CodecID:       "A_AC3",
				CodecShort:    "DD",
				AudioChannels: 6,
				ChannelLayout: "5.1(side)",
				StreamFlags:   StreamFlagCoreAudio | StreamFlagDerivedStream,
				TreeInfo:      "DD Surround 5.1 English",
			},
			{
				Index:         3,
				Handle:        0x104,
				Type:          "Audio",
				Enabled:       true,
				LangCode:      "chi",
				LangName:      "Chinese",
				CodecID:       "A_DTS",
				CodecShort:    "DTS-HD MA",
				AudioChannels: 8,
				ChannelLayout: "7.1",
				TreeInfo:      "DTS-HD MA Surround 7.1 Chinese",
			},
			{
				Index:         4,
				Handle:        0x105,
				Type:          "Audio",
				Enabled:       false,
				LangCode:      "chi",
				LangName:      "Chinese",
				CodecID:       "A_DTS",
				CodecShort:    "DTS",
				AudioChannels: 6,
				ChannelLayout: "5.1",
				TreeInfo:      "DTS Core Compatibility Fallback (no flags)",
			},
			{
				Index:         5,
				Handle:        0x106,
				Type:          "Audio",
				Enabled:       true,
				LangCode:      "eng",
				LangName:      "English",
				CodecID:       "A_AC3",
				CodecShort:    "DD",
				AudioChannels: 2,
				ChannelLayout: "stereo",
				TreeInfo:      "Director Commentary",
				MkvFlagsText:  "not default",
			},
			{
				Index:       6,
				Handle:      0x107,
				Type:        "Audio",
				Enabled:     true,
				LangCode:    "eng",
				LangName:    "English",
				CodecShort:  "AAC",
				StreamFlags: StreamFlagProfileSecondaryStream,
				TreeInfo:    "Profile Secondary AAC",
			},
			{
				Index:    7,
				Handle:   0x108,
				Type:     "Subtitles",
				Enabled:  true,
				LangCode: "chi",
				LangName: "Chinese",
				TreeInfo: "PGS Chinese",
				MkvFlags: "df",
			},
			{
				Index:       8,
				Handle:      0x109,
				Type:        "Subtitles",
				Enabled:     false,
				LangCode:    "chi",
				LangName:    "Chinese",
				StreamFlags: StreamFlagForcedSubtitles | StreamFlagDerivedStream,
				TreeInfo:    "PGS Chinese (forced only)",
			},
			{
				Index:    9,
				Handle:   0x10a,
				Type:     "Subtitles",
				Enabled:  true,
				LangCode: "eng",
				LangName: "English",
				TreeInfo: "PGS English (forced only)",
			},
		},
	}

	audio, subtitles := CollectVisibleTracks(title)

	if len(audio) != 3 {
		t.Fatalf("expected 3 visible audio tracks, got %+v", audio)
	}
	if audio[0].ID != "A1" || audio[0].CodecLabel != "TrueHD.7.1" || !audio[0].Default || audio[0].Handle != 0x102 {
		t.Fatalf("audio[0] = %+v", audio[0])
	}
	if audio[1].ID != "A2" || audio[1].CodecLabel != "DTS-HD.MA.7.1" || audio[1].Default || audio[1].Handle != 0x104 {
		t.Fatalf("audio[1] = %+v", audio[1])
	}
	if audio[2].ID != "A3" || audio[2].CodecLabel != "DD.2.0" || audio[2].Default || audio[2].Handle != 0x106 {
		t.Fatalf("audio[2] = %+v (not default must stay false)", audio[2])
	}

	if len(subtitles) != 1 {
		t.Fatalf("expected 1 visible subtitle track, got %+v", subtitles)
	}
	if subtitles[0].ID != "S1" || subtitles[0].Handle != 0x108 || !subtitles[0].Default || !subtitles[0].Forced {
		t.Fatalf("subtitles[0] = %+v", subtitles[0])
	}
}

func TestNormalizeMakeMKVLangCode(t *testing.T) {
	cases := []struct {
		in       string
		want     string
		propedit bool
	}{
		{"chi", "chi", true},
		{"ZHO", "chi", true},
		{"zh", "chi", true},
		{"zh-Hans", "chi", true},
		{"ZH-Hant", "chi", true},
		{"eng", "eng", false},
		{" JPN ", "jpn", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, patch := NormalizeMakeMKVLangCode(tc.in)
		if got != tc.want || patch != tc.propedit {
			t.Fatalf("NormalizeMakeMKVLangCode(%q) = (%q, %v), want (%q, %v)", tc.in, got, patch, tc.want, tc.propedit)
		}
	}
}

func TestApplyExportSelectionStrictOrderAndFallbacks(t *testing.T) {
	type recordedCall struct {
		cmd  uint8
		args []uint32
		data string
	}

	prClient, pwServer := io.Pipe()
	prServer, pwClient := io.Pipe()

	var mu sync.Mutex
	var calls []recordedCall

	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer pwServer.Close()

		_, _ = pwServer.Write([]byte("A0001:pipe$"))
		_, _ = pwServer.Write([]byte{0xaa})
		var ack [1]byte
		if _, err := io.ReadFull(prServer, ack[:]); err != nil {
			return
		}

		scratch := make([]byte, DefaultScratchSize)
		for {
			cmd, args, data, err := RecvCmd(prServer, scratch)
			if err != nil {
				return
			}
			switch cmd {
			case CmdCallAppGetString:
				// Return NULL for interface lang to skip GetInterfaceLanguageData in this unit test.
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			case CmdCallSetUiItemState, CmdCallSetUiItemInfo:
				mu.Lock()
				calls = append(calls, recordedCall{
					cmd:  cmd,
					args: append([]uint32(nil), args...),
					data: DecodeCStr(data),
				})
				mu.Unlock()
				_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
			case CmdCallSignalExit:
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
				return
			default:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			}
		}
	}()

	client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
	if err != nil {
		t.Fatalf("OpenStreams error: %v", err)
	}
	defer func() {
		_ = client.Close()
		<-serverDone
	}()

	coll := TitleCollection{
		Handle: 0x1,
		Titles: []Title{
			{Index: 0, Handle: 0x10, SourceFileName: "00001.mpls", Enabled: true},
			{
				Index:                  1,
				Handle:                 0x20,
				SourceFileName:         "00800.mpls",
				Enabled:                true,
				OutputFileNameWritable: false, // force fallback
				Tracks: []Track{
					{Index: 0, Handle: 0x200, Type: "Video", Enabled: true, NameWritable: false}, // force video fallback
					{Index: 1, Handle: 0x201, Type: "Audio", Enabled: true, LangCode: "eng", NameWritable: true, LangCodeWritable: true, OrderWeightWritable: true, MkvFlagsWritable: true},
					{Index: 2, Handle: 0x202, Type: "Audio", Enabled: true, StreamFlags: StreamFlagCoreAudio | StreamFlagDerivedStream},
					{Index: 3, Handle: 0x203, Type: "Audio", Enabled: true, LangCode: "chi", NameWritable: true, LangCodeWritable: true, OrderWeightWritable: true, MkvFlagsWritable: true},
					{Index: 4, Handle: 0x204, Type: "Subtitles", Enabled: true, LangCode: "zh-Hans", NameWritable: false, LangCodeWritable: true, OrderWeightWritable: true, MkvFlagsWritable: true},
					{Index: 5, Handle: 0x205, Type: "Subtitles", Enabled: true, LangCode: "eng", NameWritable: true, LangCodeWritable: true, OrderWeightWritable: true, MkvFlagsWritable: true},
				},
			},
		},
	}

	videoName := "HEVC Main"
	chiName := "国语配音"
	engName := "English TrueHD"
	subChiName := "简体中文"
	chiLang := "zh-Hans"
	engLang := "eng"

	// Put audio track 3 BEFORE track 1 to verify OrderWeight 10 -> 20 and selector a1/a2!
	res, err := ApplyExportSelection(context.Background(), client, coll, ExportSpec{
		Playlist:       "00800",
		OutputFileName: "Movie.mkv",
		VideoName:      &videoName,
		Tracks: []TrackExportSpec{
			{Handle: 0x203, Name: &chiName, Language: &chiLang, Default: false, Forced: false}, // will clear MkvFlags with Mode=0!
			{Handle: 0x201, Name: &engName, Language: &engLang, Default: true, Forced: false},
			{Handle: 0x204, Name: &subChiName, Language: &chiLang, Default: true, Forced: true},
		},
	})
	if err != nil {
		t.Fatalf("ApplyExportSelection error: %v", err)
	}

	// Verify fallbacks and selectors in ApplyResult.
	if res.OutputFileNameApplied || res.OutputFileNameFallback != "Movie.mkv" {
		t.Fatalf("unexpected OutputFileName fallback: %+v", res)
	}
	if res.VideoNameFallback == nil || *res.VideoNameFallback != "HEVC Main" {
		t.Fatalf("unexpected VideoNameFallback: %+v", res.VideoNameFallback)
	}
	if len(res.Tracks) != 3 {
		t.Fatalf("expected 3 TrackApplyResult entries, got %d", len(res.Tracks))
	}
	if res.Tracks[0].Selector != "a1" || res.Tracks[0].OrderWeight != 10 || !res.Tracks[0].NeedsPropEditChinese || res.Tracks[0].NormalizedLangCode != "chi" {
		t.Fatalf("res.Tracks[0] = %+v", res.Tracks[0])
	}
	if res.Tracks[1].Selector != "a2" || res.Tracks[1].OrderWeight != 20 || res.Tracks[1].NeedsPropEditChinese {
		t.Fatalf("res.Tracks[1] = %+v", res.Tracks[1])
	}
	if res.Tracks[2].Selector != "s1" || res.Tracks[2].OrderWeight != 10 || !res.Tracks[2].NeedsPropEditChinese || res.Tracks[2].NameFallback == nil || *res.Tracks[2].NameFallback != "简体中文" {
		t.Fatalf("res.Tracks[2] = %+v", res.Tracks[2])
	}

	mu.Lock()
	defer mu.Unlock()

	// Verify exact operation sequence:
	// Phase 1 (indices 0..6): 2 Titles + 5 non-video Tracks SetUiItemState
	// Phase 2: OrderWeight, Name, LangCode (0x203: weight,name,lang; 0x201: weight,name,lang; 0x204: weight,lang) = 8 calls
	// Phase 3 (LAST): 3 AttrMkvFlags calls
	wantSeq := []recordedCall{
		// Phase 1: SetUiItemState
		{cmd: CmdCallSetUiItemState, args: []uint32{0x10, 0, UiItemStateSynced}},
		{cmd: CmdCallSetUiItemState, args: []uint32{0x20, 0, UiItemStateSynced | UiItemStateEnabled}},
		{cmd: CmdCallSetUiItemState, args: []uint32{0x201, 0, UiItemStateSynced | UiItemStateEnabled}},
		{cmd: CmdCallSetUiItemState, args: []uint32{0x202, 0, UiItemStateSynced}}, // core disabled
		{cmd: CmdCallSetUiItemState, args: []uint32{0x203, 0, UiItemStateSynced | UiItemStateEnabled}},
		{cmd: CmdCallSetUiItemState, args: []uint32{0x204, 0, UiItemStateSynced | UiItemStateEnabled}},
		{cmd: CmdCallSetUiItemState, args: []uint32{0x205, 0, UiItemStateSynced}}, // unselected subtitle disabled
		// Phase 2: OrderWeight, Name, LangCode
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x203, 0, AttrOrderWeight, SetUiInfoModeSet}, data: "10"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x203, 0, AttrName, SetUiInfoModeSet}, data: "国语配音"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x203, 0, AttrLangCode, SetUiInfoModeSet}, data: "chi"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x201, 0, AttrOrderWeight, SetUiInfoModeSet}, data: "20"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x201, 0, AttrName, SetUiInfoModeSet}, data: "English TrueHD"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x201, 0, AttrLangCode, SetUiInfoModeSet}, data: "eng"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x204, 0, AttrOrderWeight, SetUiInfoModeSet}, data: "10"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x204, 0, AttrLangCode, SetUiInfoModeSet}, data: "chi"},
		// Phase 3 (LAST): AttrMkvFlags (0x203 clears with Mode=0, dataSize=0!)
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x203, 0, AttrMkvFlags, SetUiInfoModeEmpty}, data: ""},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x201, 0, AttrMkvFlags, SetUiInfoModeSet}, data: "d"},
		{cmd: CmdCallSetUiItemInfo, args: []uint32{0x204, 0, AttrMkvFlags, SetUiInfoModeSet}, data: "df"},
	}

	if !reflect.DeepEqual(calls, wantSeq) {
		t.Fatalf("RPC call sequence mismatch:\ngot:  %+v\nwant: %+v", calls, wantSeq)
	}
}

func TestCollectVisibleTracksPreservesStandaloneDiscreteAC3AfterEAC3(t *testing.T) {
	t.Run("preserves enabled discrete AC3 5.1 after EAC3 7.1 when HasCoreAudio flag absent", func(t *testing.T) {
		title := Title{
			Tracks: []Track{
				{Index: 0, Handle: 0x100, Type: "Video", Enabled: true},
				{Index: 1, Handle: 0x101, Type: "Audio", Enabled: true, LangCode: "fre", CodecID: "A_EAC3", CodecShort: "DD+", AudioChannels: 8, ChannelLayout: "7.1"},
				{Index: 2, Handle: 0x102, Type: "Audio", Enabled: true, LangCode: "fre", CodecID: "A_AC3", CodecShort: "DD", AudioChannels: 6, ChannelLayout: "5.1"},
			},
		}

		audio, _ := CollectVisibleTracks(title)
		if len(audio) != 2 {
			t.Fatalf("expected both French EAC3 7.1 and discrete AC3 5.1 to remain visible, got %+v", audio)
		}
		if audio[0].Handle != 0x101 || audio[1].Handle != 0x102 {
			t.Fatalf("unexpected visible track handles: %+v", audio)
		}
	})

	t.Run("filters embedded core when predecessor declares StreamFlagHasCoreAudio", func(t *testing.T) {
		title := Title{
			Tracks: []Track{
				{Index: 0, Handle: 0x100, Type: "Video", Enabled: true},
				{Index: 1, Handle: 0x101, Type: "Audio", Enabled: true, LangCode: "eng", CodecID: "A_TRUEHD", CodecShort: "TrueHD", AudioChannels: 8, StreamFlags: StreamFlagHasCoreAudio},
				{Index: 2, Handle: 0x102, Type: "Audio", Enabled: true, LangCode: "eng", CodecID: "A_AC3", CodecShort: "DD", AudioChannels: 6},
			},
		}

		audio, _ := CollectVisibleTracks(title)
		if len(audio) != 1 || audio[0].Handle != 0x101 {
			t.Fatalf("expected core AC3 child to be filtered, got %+v", audio)
		}
	})

	t.Run("filters disabled DTS compatibility core without flags", func(t *testing.T) {
		title := Title{
			Tracks: []Track{
				{Index: 0, Handle: 0x100, Type: "Video", Enabled: true},
				{Index: 1, Handle: 0x101, Type: "Audio", Enabled: true, LangCode: "chi", CodecID: "A_DTS", CodecShort: "DTS-HD MA", AudioChannels: 8},
				{Index: 2, Handle: 0x102, Type: "Audio", Enabled: false, LangCode: "chi", CodecID: "A_DTS", CodecShort: "DTS", AudioChannels: 6},
			},
		}

		audio, _ := CollectVisibleTracks(title)
		if len(audio) != 1 || audio[0].Handle != 0x101 {
			t.Fatalf("expected disabled DTS core to be filtered, got %+v", audio)
		}
	})
}

func TestHydrateCollectionForPlaylistOnlyHydratesMatchingTitle(t *testing.T) {
	prClient, pwServer := io.Pipe()
	prServer, pwClient := io.Pipe()

	type fakeTrack struct {
		handle uint64
		attrs  map[uint32]string
	}
	type fakeTitle struct {
		handle uint64
		source string
		tracks []fakeTrack
	}

	titles := []fakeTitle{
		{
			handle: 0x100,
			source: "00001.mpls",
			tracks: []fakeTrack{{handle: 0x1001, attrs: map[uint32]string{AttrType: "Video"}}},
		},
		{
			handle: 0x200,
			source: "00800.MPLS",
			tracks: []fakeTrack{
				{handle: 0x2001, attrs: map[uint32]string{AttrType: "Video", AttrCodecShort: "HEVC"}},
				{handle: 0x2002, attrs: map[uint32]string{AttrType: "Audio", AttrLangCode: "eng", AttrCodecShort: "TrueHD", AttrAudioChannelLayoutName: "7.1"}},
			},
		},
		{
			handle: 0x300,
			source: "00002.mpls",
			tracks: []fakeTrack{{handle: 0x3001, attrs: map[uint32]string{AttrType: "Video"}}},
		},
	}

	var mu sync.Mutex
	var queried []uint64
	var sourceQueried []uint64

	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer pwServer.Close()

		_, _ = pwServer.Write([]byte("A0001:pipe$"))
		_, _ = pwServer.Write([]byte{0xaa})
		var ack [1]byte
		if _, err := io.ReadFull(prServer, ack[:]); err != nil {
			return
		}

		scratch := make([]byte, DefaultScratchSize)
		for {
			cmd, args, _, err := RecvCmd(prServer, scratch)
			if err != nil {
				return
			}
			switch cmd {
			case CmdCallAppGetString:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			case CmdCallOpenFile:
				_ = SendCmd(pwServer, CmdBackEnterJobMode, []uint32{0}, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
			case CmdCallOnIdle:
				_ = SendCmd(pwServer, CmdBackSetTitleCollInfo, []uint32{0x1, 0, uint32(len(titles))}, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				for i, title := range titles {
					loT, hiT := EncodeHandle(title.handle)
					_ = SendCmd(pwServer, CmdBackSetTitleInfo, []uint32{uint32(i), loT, hiT, uint32(len(title.tracks)), 0, 0, 0}, nil)
					_, _, _, _ = RecvCmd(prServer, scratch)
					for j, track := range title.tracks {
						loK, hiK := EncodeHandle(track.handle)
						_ = SendCmd(pwServer, CmdBackSetTrackInfo, []uint32{uint32(i), uint32(j), loK, hiK}, nil)
						_, _, _, _ = RecvCmd(prServer, scratch)
					}
				}
				_ = SendCmd(pwServer, CmdBackLeaveJobMode, nil, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
			case CmdCallGetUiItemState:
				h := DecodeHandle(args[0], args[1])
				mu.Lock()
				queried = append(queried, h)
				mu.Unlock()
				_ = SendCmd(pwServer, CmdReturn, []uint32{UiItemStateEnabled}, nil)
			case CmdCallGetUiItemInfo:
				h := DecodeHandle(args[0], args[1])
				attr := args[2]
				mu.Lock()
				queried = append(queried, h)
				if attr == AttrSourceFileName {
					sourceQueried = append(sourceQueried, h)
				}
				mu.Unlock()
				val := ""
				for _, title := range titles {
					if title.handle == h && attr == AttrSourceFileName {
						val = title.source
					}
					for _, tr := range title.tracks {
						if tr.handle == h {
							val = tr.attrs[attr]
						}
					}
				}
				if val != "" {
					_ = SendCmd(pwServer, CmdReturn, []uint32{0, 1, 0}, EncodeCStr(val))
				} else {
					_ = SendCmd(pwServer, CmdReturn, []uint32{0, 0, 0}, nil)
				}
			case CmdCallSignalExit:
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
				return
			default:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			}
		}
	}()

	client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
	if err != nil {
		t.Fatalf("OpenStreams error: %v", err)
	}
	defer func() {
		_ = client.Close()
		<-serverDone
	}()

	if err := client.OpenFile(context.Background(), "/fake/disc/BDMV/index.bdmv", 0); err != nil {
		t.Fatalf("OpenFile error: %v", err)
	}

	coll, target, err := HydrateCollectionForPlaylist(context.Background(), client, "00800.MPLS")
	if err != nil {
		t.Fatalf("HydrateCollectionForPlaylist returned error: %v", err)
	}
	if target.Handle != 0x200 || len(target.Tracks) != 2 {
		t.Fatalf("unexpected target title: %+v", target)
	}
	if len(coll.Titles) != 3 || coll.Titles[0].Handle != 0x100 || coll.Titles[1].Handle != 0x200 || coll.Titles[2].Handle != 0x300 {
		t.Fatalf("expected all title stubs preserved for disabling, got %+v", coll.Titles)
	}

	mu.Lock()
	queriedCopy := append([]uint64(nil), queried...)
	sourceQueriedCopy := append([]uint64(nil), sourceQueried...)
	mu.Unlock()

	for _, h := range queriedCopy {
		if h == 0x1001 || h == 0x3001 || h == 0x300 {
			t.Fatalf("unexpected IPC query for non-target handle %#x (queried=%v)", h, queriedCopy)
		}
	}
	if !reflect.DeepEqual(sourceQueriedCopy, []uint64{0x100, 0x200, 0x200}) {
		t.Fatalf("expected AttrSourceFileName queries only on [0x100, 0x200 (scan), 0x200 (hydrate)], got %v", sourceQueriedCopy)
	}

	if _, _, err := HydrateCollectionForPlaylist(context.Background(), client, "00999.MPLS"); err == nil || !containsString(err.Error(), "00999.MPLS") {
		t.Fatalf("expected missing playlist error for 00999.MPLS, got %v", err)
	}
}

func containsString(s, substr string) bool {
	return len(substr) == 0 || (len(s) >= len(substr) && indexString(s, substr) >= 0)
}

func indexString(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func TestCollectVisibleVideoAndAudioCodecLong(t *testing.T) {
	title := Title{
		Tracks: []Track{
			{
				Index:       0,
				Handle:      0x10,
				Type:        "Video",
				Name:        "Main Feature",
				CodecID:     "V_MPEGH/ISO/HEVC",
				CodecShort:  "MpegH",
				CodecLong:   "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+FEL+RPU)",
				VideoSize:   "3840x2160",
			},
			{
				Index:         1,
				Handle:        0x11,
				Type:          "Audio",
				Enabled:       true,
				LangCode:      "eng",
				CodecShort:    "TrueHD",
				CodecLong:     "TrueHD Atmos",
				ChannelLayout: "7.1",
			},
			{
				Index:         2,
				Handle:        0x12,
				Type:          "Audio",
				Enabled:       true,
				LangCode:      "eng",
				CodecShort:    "DTS",
				CodecLong:     "DTS:X Master Audio",
				ChannelLayout: "7.1",
			},
		},
	}

	video := CollectVisibleVideo(title)
	if video.Codec != "HEVC" || video.Resolution != "2160p" || !video.DolbyVision || video.DVProfile != "P7 FEL" || video.Name != "Main Feature" {
		t.Fatalf("unexpected VisibleVideo: %+v", video)
	}

	dvCases := []struct {
		name      string
		track     Track
		wantDV    bool
		wantProf  string
	}{
		{
			name: "BL+MEL+RPU yields P7 MEL",
			track: Track{
				Index:     0,
				Type:      "Video",
				CodecID:   "V_MPEGH/ISO/HEVC",
				CodecLong: "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+MEL+RPU)",
				VideoSize: "3840x2160",
			},
			wantDV:   true,
			wantProf: "P7 MEL",
		},
		{
			name: "dvh1 BL+FEL+RPU yields P7 FEL",
			track: Track{
				Index:     0,
				Type:      "Video",
				CodecID:   "V_MPEGH/ISO/HEVC",
				TreeInfo:  "MpegH HEVC Main10@L5.1 (dvh1.07.06 BL+FEL+RPU)",
				VideoSize: "3840x2160",
			},
			wantDV:   true,
			wantProf: "P7 FEL",
		},
		{
			name: "dvhe 07 BL+EL+RPU yields P7",
			track: Track{
				Index:     0,
				Type:      "Video",
				CodecID:   "V_MPEGH/ISO/HEVC",
				CodecLong: "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+EL+RPU)",
				VideoSize: "3840x2160",
			},
			wantDV:   true,
			wantProf: "P7",
		},
		{
			name: "dvhe 08 BL+RPU yields P8",
			track: Track{
				Index:     0,
				Type:      "Video",
				CodecID:   "V_MPEGH/ISO/HEVC",
				CodecLong: "MpegH HEVC Main10@L5.1 (dvhe.08.06 BL+RPU)",
				VideoSize: "3840x2160",
			},
			wantDV:   true,
			wantProf: "P8",
		},
		{
			name: "non-DV ignores video track Name",
			track: Track{
				Index:     0,
				Type:      "Video",
				Name:      "dvhe.07.06 BL+FEL+RPU",
				CodecID:   "V_MPEGH/ISO/HEVC",
				CodecLong: "MpegH HEVC Main10@L5.1",
				VideoSize: "3840x2160",
			},
			wantDV:   false,
			wantProf: "",
		},
	}
	for _, tc := range dvCases {
		t.Run(tc.name, func(t *testing.T) {
			got := CollectVisibleVideo(Title{Tracks: []Track{tc.track}})
			if got.DolbyVision != tc.wantDV || got.DVProfile != tc.wantProf {
				t.Fatalf("CollectVisibleVideo = %+v, want DolbyVision=%v DVProfile=%q", got, tc.wantDV, tc.wantProf)
			}
		})
	}

	audio, _ := CollectVisibleTracks(title)
	if len(audio) != 2 {
		t.Fatalf("expected 2 visible audio tracks, got %+v", audio)
	}
	if audio[0].CodecLabel != "TrueHD.Atmos.7.1" {
		t.Fatalf("expected TrueHD.Atmos.7.1, got %q", audio[0].CodecLabel)
	}
	if audio[1].CodecLabel != "DTS-HD.MA.7.1" {
		t.Fatalf("expected DTS-HD.MA.7.1 for DTS:X, got %q", audio[1].CodecLabel)
	}

	avcTitle := Title{
		Tracks: []Track{
			{Index: 0, Type: "Video", CodecID: "V_MPEG4/ISO/AVC", VideoSize: "1920x1080"},
		},
	}
	avcVideo := CollectVisibleVideo(avcTitle)
	if avcVideo.Codec != "AVC" || avcVideo.Resolution != "1080p" || avcVideo.DolbyVision {
		t.Fatalf("unexpected AVC video: %+v", avcVideo)
	}

	nonDVWithFlagTitle := Title{
		Tracks: []Track{
			{
				Index:       0,
				Type:        "Video",
				CodecID:     "V_MPEGH/ISO/HEVC",
				CodecShort:  "MpegH",
				CodecLong:   "MpegH HEVC Main10@L5.1",
				VideoSize:   "3840x2160",
				StreamFlags: 65536,
			},
		},
	}
	nonDVWithFlag := CollectVisibleVideo(nonDVWithFlagTitle)
	if nonDVWithFlag.DolbyVision {
		t.Fatalf("expected DolbyVision=false without dvhe/dvh1/dolby vision text even if StreamFlags=65536, got %+v", nonDVWithFlag)
	}
}

func TestApplyExportSelectionTitleNameAndOrderWeightFallbackSelectors(t *testing.T) {
	prClient, pwServer := io.Pipe()
	prServer, pwClient := io.Pipe()

	var mu sync.Mutex
	var titleNameWritten string
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer pwServer.Close()

		_, _ = pwServer.Write([]byte("A0001:pipe$"))
		_, _ = pwServer.Write([]byte{0xaa})
		var ack [1]byte
		if _, err := io.ReadFull(prServer, ack[:]); err != nil {
			return
		}

		scratch := make([]byte, DefaultScratchSize)
		for {
			cmd, args, data, err := RecvCmd(prServer, scratch)
			if err != nil {
				return
			}
			switch cmd {
			case CmdCallAppGetString:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			case CmdCallSetUiItemState:
				_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
			case CmdCallSetUiItemInfo:
				if DecodeHandle(args[0], args[1]) == 0x20 && args[2] == AttrName {
					mu.Lock()
					titleNameWritten = DecodeCStr(data)
					mu.Unlock()
				}
				_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
			case CmdCallSignalExit:
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
				return
			default:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			}
		}
	}()

	client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
	if err != nil {
		t.Fatalf("OpenStreams error: %v", err)
	}
	defer func() {
		_ = client.Close()
		<-serverDone
	}()

	coll := TitleCollection{
		Handle: 0x1,
		Titles: []Title{
			{
				Index:          0,
				Handle:         0x20,
				SourceFileName: "00800.mpls",
				NameWritable:   true,
				Tracks: []Track{
					{Index: 0, Handle: 0x200, Type: "Video"},
					{Index: 1, Handle: 0x201, Type: "Audio", OrderWeightWritable: false, LangCodeWritable: true},
					{Index: 2, Handle: 0x202, Type: "Audio", OrderWeightWritable: true, LangCodeWritable: true},
				},
			},
		},
	}

	titleName := "Custom Movie Title"
	chi := "zh-Hant"
	eng := "eng"
	// Reordered [0x202, 0x201], but 0x201 has OrderWeightWritable=false,
	// so MakeMKV exports 0x201 as a1 and 0x202 as a2.
	res, err := ApplyExportSelection(context.Background(), client, coll, ExportSpec{
		Playlist:  "00800",
		TitleName: &titleName,
		Tracks: []TrackExportSpec{
			{Handle: 0x202, Language: &chi},
			{Handle: 0x201, Language: &eng},
		},
	})
	if err != nil {
		t.Fatalf("ApplyExportSelection error: %v", err)
	}

	mu.Lock()
	gotTitleName := titleNameWritten
	mu.Unlock()
	if gotTitleName != "Custom Movie Title" {
		t.Fatalf("expected title name written to MakeMKV, got %q", gotTitleName)
	}
	if res.TitleNameFallback != nil {
		t.Fatalf("did not expect TitleNameFallback when writable, got %v", *res.TitleNameFallback)
	}
	if res.Tracks[0].Handle != 0x202 || res.Tracks[0].Selector != "a2" {
		t.Fatalf("expected reordered track 0x202 to receive source-order selector a2, got %+v", res.Tracks[0])
	}
	if res.Tracks[1].Handle != 0x201 || res.Tracks[1].Selector != "a1" {
		t.Fatalf("expected track 0x201 to receive source-order selector a1, got %+v", res.Tracks[1])
	}
}

func TestHydrateCollectionForPlaylistDetailedCountsMultiAngleMatches(t *testing.T) {
	prClient, pwServer := io.Pipe()
	prServer, pwClient := io.Pipe()

	titles := []struct {
		handle uint64
		source string
	}{
		{handle: 0x100, source: "00800.mpls"},
		{handle: 0x200, source: "00800.MPLS"},
		{handle: 0x300, source: "00001.mpls"},
	}

	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer pwServer.Close()

		_, _ = pwServer.Write([]byte("A0001:pipe$"))
		_, _ = pwServer.Write([]byte{0xaa})
		var ack [1]byte
		if _, err := io.ReadFull(prServer, ack[:]); err != nil {
			return
		}

		scratch := make([]byte, DefaultScratchSize)
		for {
			cmd, args, _, err := RecvCmd(prServer, scratch)
			if err != nil {
				return
			}
			switch cmd {
			case CmdCallAppGetString:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			case CmdCallOpenFile:
				_ = SendCmd(pwServer, CmdBackEnterJobMode, []uint32{0}, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
			case CmdCallOnIdle:
				_ = SendCmd(pwServer, CmdBackSetTitleCollInfo, []uint32{0x1, 0, uint32(len(titles))}, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				for i, title := range titles {
					loT, hiT := EncodeHandle(title.handle)
					_ = SendCmd(pwServer, CmdBackSetTitleInfo, []uint32{uint32(i), loT, hiT, 0, 0, 0, 0}, nil)
					_, _, _, _ = RecvCmd(prServer, scratch)
				}
				_ = SendCmd(pwServer, CmdBackLeaveJobMode, nil, nil)
				_, _, _, _ = RecvCmd(prServer, scratch)
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
			case CmdCallGetUiItemState:
				_ = SendCmd(pwServer, CmdReturn, []uint32{UiItemStateEnabled}, nil)
			case CmdCallGetUiItemInfo:
				h := DecodeHandle(args[0], args[1])
				sent := false
				if args[2] == AttrSourceFileName {
					for _, title := range titles {
						if title.handle == h {
							_ = SendCmd(pwServer, CmdReturn, []uint32{0, 1, 0}, EncodeCStr(title.source))
							sent = true
							break
						}
					}
				}
				if !sent {
					_ = SendCmd(pwServer, CmdReturn, []uint32{0, 0, 0}, nil)
				}
			case CmdCallSignalExit:
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
				return
			default:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			}
		}
	}()

	client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
	if err != nil {
		t.Fatalf("OpenStreams error: %v", err)
	}
	defer func() {
		_ = client.Close()
		<-serverDone
	}()

	if err := client.OpenFile(context.Background(), "/fake/disc/BDMV/index.bdmv", 0); err != nil {
		t.Fatalf("OpenFile error: %v", err)
	}

	_, target, matchCount, err := HydrateCollectionForPlaylistDetailed(context.Background(), client, "00800.MPLS")
	if err != nil {
		t.Fatalf("HydrateCollectionForPlaylistDetailed error: %v", err)
	}
	if matchCount != 2 || target.Handle != 0x100 {
		t.Fatalf("got matchCount=%d handle=%#x, want matchCount=2 handle=0x100", matchCount, target.Handle)
	}
}

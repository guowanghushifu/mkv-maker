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
				Enabled:       true,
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

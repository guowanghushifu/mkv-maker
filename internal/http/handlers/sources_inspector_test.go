package handlers

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

const (
	envWantInspectorGuiserverHelper = "GO_WANT_INSPECTOR_GUISERVER_HELPER"
	envInspectorHelperRecord        = "GO_INSPECTOR_HELPER_RECORD"
	envInspectorHelperProfiles      = "GO_INSPECTOR_HELPER_PROFILES"
	envInspectorHelperScenario      = "GO_INSPECTOR_HELPER_SCENARIO"
)

type inspectorHelperRecord struct {
	Args            []string `json:"args"`
	Home            string   `json:"home"`
	ExpertMode      int32    `json:"expertMode"`
	ExpertModeSet   bool     `json:"expertModeSet"`
	ProfileCalls    []string `json:"profileCalls,omitempty"`
	SelectedProfile string   `json:"selectedProfile"`
	OpenFilePath    string   `json:"openFilePath"`
	OpenFileFlags   uint32   `json:"openFileFlags"`
	CallOrder       []string `json:"callOrder,omitempty"`
	GracefulExit    bool     `json:"gracefulExit"`
}

func TestMain(m *testing.M) {
	if os.Getenv(envWantInspectorGuiserverHelper) == "1" {
		os.Exit(runInspectorGuiserverHelper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runInspectorGuiserverHelper(args []string) int {
	if len(args) != 2 || args[0] != "guiserver" || args[1] != guiserver.ABIVersion+"+std" {
		fmt.Fprintf(os.Stderr, "unexpected args: %v\n", args)
		return 2
	}

	rec := inspectorHelperRecord{
		Args: append([]string(nil), args...),
		Home: os.Getenv("HOME"),
	}
	writeRecord := func() {
		recordPath := os.Getenv(envInspectorHelperRecord)
		if recordPath == "" {
			return
		}
		payload, err := json.Marshal(rec)
		if err == nil {
			_ = os.WriteFile(recordPath, payload, 0o644)
		}
	}
	defer writeRecord()

	// Step 1-3 A0001+std handshake.
	_, _ = os.Stdout.Write([]byte(guiserver.ABIVersion + ":inspector-test$"))
	_, _ = os.Stdout.Write([]byte{0x0d, 0x0a, 0xaa})
	var ack [1]byte
	if _, err := io.ReadFull(os.Stdin, ack[:]); err != nil || ack[0] != 0xbb {
		fmt.Fprintf(os.Stderr, "bad handshake ack: %x err=%v\n", ack[0], err)
		return 3
	}

	langBlob := buildInspectorTestLangBlob(map[uint32]string{
		6200: "Title",
		6201: "Video",
		6202: "Audio",
		6203: "Subtitles",
	})

	profiles := parseHelperProfiles(os.Getenv(envInspectorHelperProfiles))
	currentProfile := 0
	scenario := os.Getenv(envInspectorHelperScenario)
	titles := buildHelperTitles(scenario)
	attrByHandle, disabledHandles := indexHelperItems(titles)

	jobPhase := ""
	scratch := make([]byte, guiserver.DefaultScratchSize)

	for {
		cmd, inArgs, inData, err := guiserver.RecvCmd(os.Stdin, scratch)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0
			}
			fmt.Fprintf(os.Stderr, "helper RecvCmd err: %v\n", err)
			return 4
		}

		switch cmd {
		case guiserver.CmdCallSignalExit:
			rec.GracefulExit = true
			rec.CallOrder = append(rec.CallOrder, "SignalExit")
			writeRecord()
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)
			return 0

		case guiserver.CmdCallAppGetString:
			id := helperArgAt(inArgs, 0)
			i1 := helperArgAt(inArgs, 1)
			switch id {
			case guiserver.VastrInterfaceLanguage:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr("en"))
			case guiserver.VastrProfileCount:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(strconv.Itoa(len(profiles))))
			case guiserver.VastrProfileString:
				if int(i1) < len(profiles) {
					_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(profiles[i1]))
				} else {
					_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
				}
			case guiserver.VastrCurrentProfile:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(strconv.Itoa(currentProfile)))
			default:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
			}

		case guiserver.CmdCallGetInterfaceLanguageData:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{4096, uint32(len(langBlob))}, langBlob)

		case guiserver.CmdCallUpdateAvailableDrives:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, nil)

		case guiserver.CmdCallSetSettingInt:
			if helperArgAt(inArgs, 0) == guiserver.SettingAppExpertMode {
				rec.ExpertMode = int32(helperArgAt(inArgs, 1))
				rec.ExpertModeSet = true
				rec.CallOrder = append(rec.CallOrder, "SetExpertMode")
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallSetProfile:
			idx := int(helperArgAt(inArgs, 0))
			if idx >= 0 && idx < len(profiles) {
				currentProfile = idx
				rec.SelectedProfile = profiles[idx]
				rec.ProfileCalls = append(rec.ProfileCalls, profiles[idx])
			}
			rec.CallOrder = append(rec.CallOrder, "SetProfile")
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{uint32(currentProfile)}, nil)

		case guiserver.CmdCallOpenFile:
			rec.OpenFileFlags = helperArgAt(inArgs, 0)
			rec.OpenFilePath = guiserver.DecodeCStr(inData)
			rec.CallOrder = append(rec.CallOrder, "OpenFile")
			writeRecord()
			if scenario == "reject_open" {
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
				continue
			}
			jobPhase = "open"
			if !helperCallback(guiserver.CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 5
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, nil)

		case guiserver.CmdCallOnIdle:
			if jobPhase == "open" {
				if !emitHelperTitleTree(titles, scratch) || !helperCallback(guiserver.CmdBackLeaveJobMode, nil, nil, scratch) {
					return 5
				}
				jobPhase = ""
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallGetUiItemState:
			h := guiserver.DecodeHandle(helperArgAt(inArgs, 0), helperArgAt(inArgs, 1))
			if disabledHandles[h] {
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
			} else {
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{guiserver.UiItemStateEnabled}, nil)
			}

		case guiserver.CmdCallGetUiItemInfo:
			h := guiserver.DecodeHandle(helperArgAt(inArgs, 0), helperArgAt(inArgs, 1))
			attrID := helperArgAt(inArgs, 2)
			sendHelperItemAttr(attrByHandle[h], attrID)

		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
		}
	}
}

type helperItem struct {
	Handle   uint64
	Disabled bool
	CodeType uint32
	Attrs    map[uint32]string
	Tracks   []helperItem
}

func buildHelperTitles(scenario string) []helperItem {
	if scenario == "dv_p7_fel" || scenario == "dv_p7_mel" {
		codecLong := "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+FEL+RPU)"
		if scenario == "dv_p7_mel" {
			codecLong = "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+MEL+RPU)"
		}
		return []helperItem{
			{
				Handle:   0x1000,
				CodeType: 6200,
				Attrs: map[uint32]string{
					guiserver.AttrSourceFileName: "00801.mpls",
				},
				Tracks: []helperItem{
					{
						Handle:   0x2000,
						CodeType: 6201,
						Attrs: map[uint32]string{
							guiserver.AttrCodecId:    "V_MPEGH/ISO/HEVC",
							guiserver.AttrCodecShort: "MpegH",
							guiserver.AttrCodecLong:  codecLong,
							guiserver.AttrVideoSize:  "3840x2160",
						},
					},
					{
						Handle:   0x2001,
						CodeType: 6202,
						Attrs: map[uint32]string{
							guiserver.AttrLangCode:               "eng",
							guiserver.AttrLangName:               "English",
							guiserver.AttrCodecId:                "A_TRUEHD",
							guiserver.AttrCodecShort:             "TrueHD",
							guiserver.AttrAudioChannelsCount:     "8",
							guiserver.AttrAudioChannelLayoutName: "7.1",
							guiserver.AttrTreeInfo:               "TrueHD Surround 7.1 English",
						},
					},
				},
			},
		}
	}

	if scenario == "no_usable_tracks" {
		return []helperItem{
			{
				Handle:   0x1000,
				CodeType: 6200,
				Attrs: map[uint32]string{
					guiserver.AttrSourceFileName: "00801.mpls",
				},
				Tracks: []helperItem{
					{
						Handle:   0x2000,
						CodeType: 6201,
						Attrs: map[uint32]string{
							guiserver.AttrCodecShort: "HEVC",
						},
					},
					{
						Handle:   0x2001,
						Disabled: true,
						CodeType: 6202,
						Attrs: map[uint32]string{
							guiserver.AttrLangCode:    "eng",
							guiserver.AttrCodecId:     "A_AC3",
							guiserver.AttrStreamFlags: strconv.FormatUint(guiserver.StreamFlagCoreAudio|guiserver.StreamFlagDerivedStream, 10),
							guiserver.AttrTreeInfo:    "DD Surround 5.1 English",
						},
					},
					{
						Handle:   0x2002,
						Disabled: true,
						CodeType: 6203,
						Attrs: map[uint32]string{
							guiserver.AttrLangCode:    "eng",
							guiserver.AttrStreamFlags: strconv.FormatUint(guiserver.StreamFlagForcedSubtitles|guiserver.StreamFlagDerivedStream, 10),
							guiserver.AttrTreeInfo:    "PGS English (forced only)",
						},
					},
				},
			},
		}
	}

	titles := make([]helperItem, 0, 5)
	for i := 0; i < 4; i++ {
		titles = append(titles, helperItem{
			Handle:   uint64(0x1000 + i),
			CodeType: 6200,
			Attrs: map[uint32]string{
				guiserver.AttrSourceFileName: fmt.Sprintf("0001%d.mpls", i),
			},
		})
	}
	titles = append(titles, helperItem{
		Handle:   0x1004,
		CodeType: 6200,
		Attrs: map[uint32]string{
			guiserver.AttrSourceFileName: "00801",
		},
		Tracks: []helperItem{
			{
				Handle:   0x2400,
				CodeType: 6201,
				Attrs: map[uint32]string{
					guiserver.AttrCodecShort: "HEVC",
				},
			},
			{
				Handle:   0x2401,
				CodeType: 6202,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:               "eng",
					guiserver.AttrLangName:               "English",
					guiserver.AttrCodecId:                "A_TRUEHD",
					guiserver.AttrCodecShort:             "TrueHD",
					guiserver.AttrAudioChannelsCount:     "8",
					guiserver.AttrAudioChannelLayoutName: "7.1",
					guiserver.AttrTreeInfo:               "TrueHD Surround 7.1 English",
					guiserver.AttrMkvFlags:               "d",
					guiserver.AttrMkvFlagsText:           "default",
				},
			},
			{
				Handle:   0x2402,
				Disabled: true,
				CodeType: 6202,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:               "eng",
					guiserver.AttrLangName:               "English",
					guiserver.AttrCodecId:                "A_AC3",
					guiserver.AttrCodecShort:             "DD",
					guiserver.AttrAudioChannelsCount:     "6",
					guiserver.AttrAudioChannelLayoutName: "5.1(side)",
					guiserver.AttrStreamFlags:            strconv.FormatUint(guiserver.StreamFlagCoreAudio|guiserver.StreamFlagDerivedStream, 10),
					guiserver.AttrTreeInfo:               "DD Surround 5.1 English",
				},
			},
			{
				Handle:   0x2403,
				CodeType: 6202,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:               "chi",
					guiserver.AttrLangName:               "Chinese",
					guiserver.AttrCodecId:                "A_DTS",
					guiserver.AttrCodecShort:             "DTS-HD MA",
					guiserver.AttrAudioChannelsCount:     "8",
					guiserver.AttrAudioChannelLayoutName: "7.1",
					guiserver.AttrTreeInfo:               "DTS-HD MA 7.1 Chinese",
				},
			},
			{
				Handle:   0x2404,
				Disabled: true,
				CodeType: 6202,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:               "chi",
					guiserver.AttrLangName:               "Chinese",
					guiserver.AttrCodecId:                "A_DTS",
					guiserver.AttrCodecShort:             "DTS",
					guiserver.AttrAudioChannelsCount:     "6",
					guiserver.AttrAudioChannelLayoutName: "5.1",
					guiserver.AttrTreeInfo:               "DTS Core Compatibility Fallback",
				},
			},
			{
				Handle:   0x2405,
				CodeType: 6202,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:               "eng",
					guiserver.AttrLangName:               "English",
					guiserver.AttrCodecId:                "A_AC3",
					guiserver.AttrCodecShort:             "DD",
					guiserver.AttrAudioChannelsCount:     "2",
					guiserver.AttrAudioChannelLayoutName: "stereo",
					guiserver.AttrTreeInfo:               "Director Commentary",
					guiserver.AttrMkvFlagsText:           "not default",
				},
			},
			{
				Handle:   0x2406,
				CodeType: 6203,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode: "chi",
					guiserver.AttrLangName: "Chinese",
					guiserver.AttrTreeInfo: "PGS Chinese",
					guiserver.AttrMkvFlags: "df",
				},
			},
			{
				Handle:   0x2407,
				Disabled: true,
				CodeType: 6203,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode:    "chi",
					guiserver.AttrLangName:    "Chinese",
					guiserver.AttrStreamFlags: strconv.FormatUint(guiserver.StreamFlagForcedSubtitles|guiserver.StreamFlagDerivedStream, 10),
					guiserver.AttrTreeInfo:    "PGS Chinese (forced only)",
				},
			},
			{
				Handle:   0x2408,
				CodeType: 6203,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode: "eng",
					guiserver.AttrLangName: "English",
					guiserver.AttrTreeInfo: "PGS English (forced only)",
				},
			},
			{
				Handle:   0x2409,
				CodeType: 6203,
				Attrs: map[uint32]string{
					guiserver.AttrLangCode: "eng",
					guiserver.AttrLangName: "English",
					guiserver.AttrTreeInfo: "PGS English",
				},
			},
		},
	})
	return titles
}

func indexHelperItems(titles []helperItem) (map[uint64]helperItem, map[uint64]bool) {
	items := make(map[uint64]helperItem)
	disabled := make(map[uint64]bool)
	for _, title := range titles {
		items[title.Handle] = title
		if title.Disabled {
			disabled[title.Handle] = true
		}
		for _, track := range title.Tracks {
			items[track.Handle] = track
			if track.Disabled {
				disabled[track.Handle] = true
			}
		}
	}
	return items, disabled
}

func emitHelperTitleTree(titles []helperItem, scratch []byte) bool {
	if !helperCallback(guiserver.CmdBackSetTitleCollInfo, []uint32{0x1, 0, uint32(len(titles))}, nil, scratch) {
		return false
	}
	for i, title := range titles {
		loT, hiT := guiserver.EncodeHandle(title.Handle)
		if !helperCallback(guiserver.CmdBackSetTitleInfo, []uint32{uint32(i), loT, hiT, uint32(len(title.Tracks)), 0, 0, 0}, nil, scratch) {
			return false
		}
		for j, track := range title.Tracks {
			loK, hiK := guiserver.EncodeHandle(track.Handle)
			if !helperCallback(guiserver.CmdBackSetTrackInfo, []uint32{uint32(i), uint32(j), loK, hiK}, nil, scratch) {
				return false
			}
		}
	}
	return true
}

func sendHelperItemAttr(item helperItem, attrID uint32) {
	if attrID == guiserver.AttrType && item.CodeType != 0 {
		_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{item.CodeType, 0, 0}, nil)
		return
	}
	if val, ok := item.Attrs[attrID]; ok {
		_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr(val))
		return
	}
	_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
}

func helperCallback(cmd uint8, args []uint32, data []byte, scratch []byte) bool {
	if err := guiserver.SendCmd(os.Stdout, cmd, args, data); err != nil {
		return false
	}
	replyCmd, _, _, err := guiserver.RecvCmd(os.Stdin, scratch)
	return err == nil && replyCmd == guiserver.CmdClientDone
}

func helperArgAt(args []uint32, idx int) uint32 {
	if idx < 0 || idx >= len(args) {
		return 0
	}
	return args[idx]
}

func parseHelperProfiles(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{"Default", "MKV Maker Direct"}
	}
	if trimmed == "NONE" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func buildInspectorTestLangBlob(entries map[uint32]string) []byte {
	codes := make([]uint32, 0, len(entries))
	for c := range entries {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })

	count := len(codes)
	raw := make([]byte, (1+2*count)*4)
	binary.LittleEndian.PutUint32(raw[0:4], uint32(count))

	for i, code := range codes {
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
		u32Off := uint32(len(raw) / 4)
		binary.LittleEndian.PutUint32(raw[(1+i)*4:(2+i)*4], code)
		binary.LittleEndian.PutUint32(raw[(1+count+i)*4:(2+count+i)*4], u32Off)

		u16s := append(utf16.Encode([]rune(entries[code])), 0)
		for _, v := range u16s {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], v)
			raw = append(raw, b[:]...)
		}
	}

	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return compressed.Bytes()
}

func createTestBDMVDisc(t *testing.T, discRoot string) string {
	t.Helper()
	indexPath := filepath.Join(discRoot, "BDMV", "index.bdmv")
	if err := os.MkdirAll(filepath.Dir(indexPath), 0o755); err != nil {
		t.Fatalf("mkdir BDMV failed: %v", err)
	}
	if err := os.WriteFile(indexPath, []byte("INDX0200"), 0o644); err != nil {
		t.Fatalf("write index.bdmv failed: %v", err)
	}
	return indexPath
}

func readHelperRecord(t *testing.T, path string) inspectorHelperRecord {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read helper record %q failed: %v", path, err)
	}
	var rec inspectorHelperRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("unmarshal helper record failed: %v", err)
	}
	return rec
}

func TestMakeMKVPlaylistInspectorAppliesDateOverrideToGuiserverCommand(t *testing.T) {
	root := t.TempDir()
	discRoot := filepath.Join(root, "Disc")
	indexPath := createTestBDMVDisc(t, discRoot)
	recordPath := filepath.Join(root, "record.json")

	t.Setenv(envWantInspectorGuiserverHelper, "1")
	t.Setenv(envInspectorHelperRecord, recordPath)

	expireDate := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
	override := makemkv.NewCommandDateOverride(&expireDate).
		WithNow(func() time.Time {
			return time.Date(2026, 4, 12, 10, 20, 30, 0, time.UTC)
		}).
		WithSince(func(time.Time) time.Duration { return 1 * time.Second }).
		WithAfter(func(time.Duration) <-chan time.Time { return make(chan time.Time) })

	var calls []time.Time
	override = override.WithSetSystemDate(func(_ context.Context, target time.Time) error {
		calls = append(calls, target)
		return nil
	})

	inspector := MakeMKVPlaylistInspector{
		Binary:       os.Args[0],
		dateOverride: override,
	}
	inspection, err := inspector.Inspect(context.Background(), filepath.Join(discRoot, "BDMV"), "00801.MPLS")
	if err != nil {
		t.Fatalf("Inspect returned error: %v", err)
	}
	if inspection.TitleID != 4 {
		t.Fatalf("expected title id 4, got %d", inspection.TitleID)
	}
	if len(calls) != 2 {
		t.Fatalf("expected rollback and restore around guiserver session, got %d date changes", len(calls))
	}

	rec := readHelperRecord(t, recordPath)
	if rec.OpenFilePath != indexPath || !rec.GracefulExit {
		t.Fatalf("unexpected helper record: %+v", rec)
	}
}

func TestMakeMKVPlaylistInspectorSkipsDateOverrideWhenExpireDateIsNil(t *testing.T) {
	root := t.TempDir()
	discRoot := filepath.Join(root, "Disc")
	createTestBDMVDisc(t, discRoot)

	t.Setenv(envWantInspectorGuiserverHelper, "1")

	nowCalled := false
	setDateCalled := false
	override := makemkv.NewCommandDateOverride(nil).
		WithNow(func() time.Time {
			nowCalled = true
			return time.Now()
		}).
		WithAfter(func(time.Duration) <-chan time.Time {
			t.Fatal("did not expect restore timer when expireDate is nil")
			return nil
		}).
		WithSetSystemDate(func(_ context.Context, _ time.Time) error {
			setDateCalled = true
			return nil
		})

	inspector := MakeMKVPlaylistInspector{
		Binary:       os.Args[0],
		dateOverride: override,
	}
	inspection, err := inspector.Inspect(context.Background(), filepath.Join(discRoot, "BDMV"), "00801.MPLS")
	if err != nil {
		t.Fatalf("Inspect returned error: %v", err)
	}
	if inspection.TitleID != 4 {
		t.Fatalf("expected title id 4, got %d", inspection.TitleID)
	}
	if nowCalled {
		t.Fatal("did not expect date comparison when expireDate is nil")
	}
	if setDateCalled {
		t.Fatal("did not expect system date adjustment when expireDate is nil")
	}
}

func TestMakeMKVPlaylistInspectorUsesExpireDateFieldWhenDateOverrideUnset(t *testing.T) {
	root := t.TempDir()
	discRoot := filepath.Join(root, "Disc")
	createTestBDMVDisc(t, discRoot)

	t.Setenv(envWantInspectorGuiserverHelper, "1")

	futureExpire := time.Now().AddDate(5, 0, 0)
	inspector := MakeMKVPlaylistInspector{
		Binary:     os.Args[0],
		ExpireDate: &futureExpire,
	}
	inspection, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS")
	if err != nil {
		t.Fatalf("Inspect returned error: %v", err)
	}
	if inspection.TitleID != 4 {
		t.Fatalf("expected title id 4, got %d", inspection.TitleID)
	}
}

func TestMakeMKVPlaylistInspectorConfiguresHomeDirExpertModeProfilesAndOpenPaths(t *testing.T) {
	t.Run("default homedir, primary profile, and BDMV root open path", func(t *testing.T) {
		root := t.TempDir()
		discRoot := filepath.Join(root, "MovieDisc")
		indexPath := createTestBDMVDisc(t, discRoot)
		recordPath := filepath.Join(root, "record.json")

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperRecord, recordPath)
		t.Setenv(envInspectorHelperProfiles, "Default,Keep All But No Core,MKV Maker Direct")

		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		if _, err := inspector.Inspect(context.Background(), discRoot, filepath.Join(discRoot, "BDMV", "PLAYLIST", "00801.MPLS")); err != nil {
			t.Fatalf("Inspect returned error: %v", err)
		}

		rec := readHelperRecord(t, recordPath)
		if rec.Home != "/config" {
			t.Fatalf("expected default HOME=/config, got %q", rec.Home)
		}
		if !rec.ExpertModeSet || rec.ExpertMode != 1 {
			t.Fatalf("expected ExpertMode=1 to be set, got set=%v val=%d", rec.ExpertModeSet, rec.ExpertMode)
		}
		if rec.SelectedProfile != "MKV Maker Direct" {
			t.Fatalf("expected primary profile %q, got %q (calls=%v)", "MKV Maker Direct", rec.SelectedProfile, rec.ProfileCalls)
		}
		if rec.OpenFilePath != indexPath || rec.OpenFileFlags != 0 {
			t.Fatalf("expected raw BDMV index open path %q flags=0, got %q flags=%d", indexPath, rec.OpenFilePath, rec.OpenFileFlags)
		}
		if strings.HasPrefix(strings.ToLower(rec.OpenFilePath), "file:") {
			t.Fatalf("expected raw path without file: prefix, got %q", rec.OpenFilePath)
		}
		wantOrder := []string{"SetExpertMode", "OpenFile", "SetProfile", "SignalExit"}
		if !reflect.DeepEqual(rec.CallOrder, wantOrder) {
			t.Fatalf("call order = %v, want %v", rec.CallOrder, wantOrder)
		}
	})

	t.Run("custom homedir, fallback profile, and ISO raw open path", func(t *testing.T) {
		root := t.TempDir()
		customHome := filepath.Join(root, "makemkv-home")
		isoPath := filepath.Join(root, "Nightcrawler.iso")
		if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
			t.Fatalf("write iso failed: %v", err)
		}
		recordPath := filepath.Join(root, "record.json")

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperRecord, recordPath)
		t.Setenv(envInspectorHelperProfiles, "Default,Keep All But No Core")

		inspector := MakeMKVPlaylistInspector{
			Binary:  os.Args[0],
			HomeDir: customHome,
		}
		if _, err := inspector.Inspect(context.Background(), "file:"+isoPath, "00801.MPLS"); err != nil {
			t.Fatalf("Inspect returned error: %v", err)
		}

		rec := readHelperRecord(t, recordPath)
		if rec.Home != customHome {
			t.Fatalf("expected HOME=%q, got %q", customHome, rec.Home)
		}
		if rec.SelectedProfile != "Keep All But No Core" {
			t.Fatalf("expected fallback profile %q, got %q", "Keep All But No Core", rec.SelectedProfile)
		}
		if rec.OpenFilePath != isoPath {
			t.Fatalf("expected raw ISO path %q without file: prefix, got %q", isoPath, rec.OpenFilePath)
		}
	})

	t.Run("missing custom profiles logs and continues with active profile", func(t *testing.T) {
		root := t.TempDir()
		discRoot := filepath.Join(root, "Disc")
		createTestBDMVDisc(t, discRoot)
		recordPath := filepath.Join(root, "record.json")

		var logBuf bytes.Buffer
		restoreLogs := captureStandardLogger(&logBuf)
		defer restoreLogs()

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperRecord, recordPath)
		t.Setenv(envInspectorHelperProfiles, "Default,FLAC")

		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		inspection, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS")
		if err != nil {
			t.Fatalf("expected Inspect to continue with active profile, got error: %v", err)
		}
		if inspection.TitleID != 4 {
			t.Fatalf("expected title id 4, got %d", inspection.TitleID)
		}

		rec := readHelperRecord(t, recordPath)
		if len(rec.ProfileCalls) != 0 || rec.SelectedProfile != "" {
			t.Fatalf("did not expect SetProfile when neither custom profile exists, got %v", rec.ProfileCalls)
		}
		if !strings.Contains(logBuf.String(), "continuing with active profile") {
			t.Fatalf("expected fallback log entry, got %q", logBuf.String())
		}
	})
}

func TestMakeMKVPlaylistInspectorFiltersCoreAudioForcedSubtitlesAndMapsInspection(t *testing.T) {
	root := t.TempDir()
	discRoot := filepath.Join(root, "Disc")
	createTestBDMVDisc(t, discRoot)

	t.Setenv(envWantInspectorGuiserverHelper, "1")

	inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
	inspection, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS")
	if err != nil {
		t.Fatalf("Inspect returned error: %v", err)
	}

	if inspection.TitleID != 4 {
		t.Fatalf("TitleID = %d, want 4", inspection.TitleID)
	}
	if inspection.PlaylistName != "00801.MPLS" {
		t.Fatalf("PlaylistName = %q, want %q", inspection.PlaylistName, "00801.MPLS")
	}
	if inspection.AngleCount != 1 {
		t.Fatalf("AngleCount = %d, want 1", inspection.AngleCount)
	}

	wantAudio := []resolveTrack{
		{
			ID:          "A1",
			SourceIndex: 0,
			Name:        "TrueHD Surround 7.1 English",
			Language:    "eng",
			CodecLabel:  "TrueHD.7.1",
			Selected:    true,
			Default:     true,
		},
		{
			ID:          "A2",
			SourceIndex: 1,
			Name:        "DTS-HD MA 7.1 Chinese",
			Language:    "chi",
			CodecLabel:  "DTS-HD.MA.7.1",
			Selected:    true,
			Default:     false,
		},
		{
			ID:          "A3",
			SourceIndex: 2,
			Name:        "Director Commentary",
			Language:    "eng",
			CodecLabel:  "DD.2.0",
			Selected:    true,
			Default:     false,
		},
	}
	if !reflect.DeepEqual(inspection.Audio, wantAudio) {
		t.Fatalf("Audio mismatch:\ngot:  %+v\nwant: %+v", inspection.Audio, wantAudio)
	}

	wantSubtitles := []resolveTrack{
		{
			ID:          "S1",
			SourceIndex: 0,
			Name:        "Chinese",
			Language:    "chi",
			Selected:    true,
			Default:     true,
			Forced:      true,
		},
		{
			ID:          "S2",
			SourceIndex: 1,
			Name:        "English",
			Language:    "eng",
			Selected:    true,
			Default:     false,
			Forced:      false,
		},
	}
	if !reflect.DeepEqual(inspection.Subtitles, wantSubtitles) {
		t.Fatalf("Subtitles mismatch:\ngot:  %+v\nwant: %+v", inspection.Subtitles, wantSubtitles)
	}
}

func TestMakeMKVPlaylistInspectorErrors(t *testing.T) {
	t.Run("empty playlist rejected", func(t *testing.T) {
		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		if _, err := inspector.Inspect(context.Background(), "/does/not/matter.iso", "   "); err == nil {
			t.Fatal("expected error for empty playlist")
		}
	})

	t.Run("missing BDMV entry returns error", func(t *testing.T) {
		emptyDir := t.TempDir()
		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		if _, err := inspector.Inspect(context.Background(), emptyDir, "00801.MPLS"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected os.ErrNotExist for missing BDMV entry, got %v", err)
		}
	})

	t.Run("playlist not found closes client cleanly", func(t *testing.T) {
		root := t.TempDir()
		discRoot := filepath.Join(root, "Disc")
		createTestBDMVDisc(t, discRoot)
		recordPath := filepath.Join(root, "record.json")

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperRecord, recordPath)

		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		if _, err := inspector.Inspect(context.Background(), discRoot, "00999.MPLS"); err == nil || !strings.Contains(err.Error(), "00999.MPLS") {
			t.Fatalf("expected missing playlist error, got %v", err)
		}
		if rec := readHelperRecord(t, recordPath); !rec.GracefulExit {
			t.Fatalf("expected client.Close to send SignalExit on error, got %+v", rec)
		}
	})

	t.Run("no usable tracks returns error", func(t *testing.T) {
		root := t.TempDir()
		discRoot := filepath.Join(root, "Disc")
		createTestBDMVDisc(t, discRoot)

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperScenario, "no_usable_tracks")

		inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
		_, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS")
		if err == nil || !strings.Contains(err.Error(), "title does not contain usable tracks") {
			t.Fatalf("expected unusable tracks error, got %v", err)
		}
	})

	t.Run("date override restored when OpenFile fails", func(t *testing.T) {
		root := t.TempDir()
		discRoot := filepath.Join(root, "Disc")
		createTestBDMVDisc(t, discRoot)

		t.Setenv(envWantInspectorGuiserverHelper, "1")
		t.Setenv(envInspectorHelperScenario, "reject_open")

		expireDate := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
		var calls []time.Time
		override := makemkv.NewCommandDateOverride(&expireDate).
			WithNow(func() time.Time { return time.Date(2026, 4, 12, 10, 20, 30, 0, time.UTC) }).
			WithSince(func(time.Time) time.Duration { return time.Second }).
			WithAfter(func(time.Duration) <-chan time.Time { return make(chan time.Time) }).
			WithSetSystemDate(func(_ context.Context, target time.Time) error {
				calls = append(calls, target)
				return nil
			})

		inspector := MakeMKVPlaylistInspector{
			Binary:       os.Args[0],
			dateOverride: override,
		}
		if _, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS"); err == nil {
			t.Fatal("expected OpenFile rejection error")
		}
		if len(calls) != 2 {
			t.Fatalf("expected DateOverride rollback + restore on OpenFile error, got %d calls", len(calls))
		}
	})
}

func TestMakeMKVPlaylistInspectorExtractsDolbyVisionProfileLayers(t *testing.T) {
	cases := []struct {
		name        string
		scenario    string
		wantProfile string
	}{
		{name: "P7 FEL", scenario: "dv_p7_fel", wantProfile: "P7 FEL"},
		{name: "P7 MEL", scenario: "dv_p7_mel", wantProfile: "P7 MEL"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			discRoot := filepath.Join(root, "Disc")
			createTestBDMVDisc(t, discRoot)

			t.Setenv(envWantInspectorGuiserverHelper, "1")
			t.Setenv(envInspectorHelperScenario, tc.scenario)

			inspector := MakeMKVPlaylistInspector{Binary: os.Args[0]}
			inspection, err := inspector.Inspect(context.Background(), discRoot, "00801.MPLS")
			if err != nil {
				t.Fatalf("Inspect returned error: %v", err)
			}
			if !inspection.Video.DolbyVision || inspection.Video.DVProfile != tc.wantProfile {
				t.Fatalf("Video = %+v, want DolbyVision=true DVProfile=%q", inspection.Video, tc.wantProfile)
			}
			if inspection.Video.Codec != "HEVC" || inspection.Video.Resolution != "2160p" {
				t.Fatalf("unexpected Video Codec/Resolution: %+v", inspection.Video)
			}
		})
	}
}

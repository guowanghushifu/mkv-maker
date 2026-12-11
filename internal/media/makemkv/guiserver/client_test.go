package guiserver

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_GUISERVER_HELPER") == "1" {
		os.Exit(runFakeGuiserverHelper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runFakeGuiserverHelper(args []string) int {
	if len(args) != 2 || args[0] != "guiserver" || args[1] != "A0001+std" {
		fmt.Fprintf(os.Stderr, "unexpected args: %v\n", args)
		return 2
	}
	if wantHome := os.Getenv("GO_GUISERVER_EXPECT_HOME"); wantHome != "" && os.Getenv("HOME") != wantHome {
		fmt.Fprintf(os.Stderr, "unexpected HOME=%q want=%q\n", os.Getenv("HOME"), wantHome)
		return 3
	}

	scenario := os.Getenv("GO_GUISERVER_SCENARIO")
	switch scenario {
	case "bad_abi":
		_, _ = os.Stdout.Write([]byte("A9999:bad$"))
		return 0
	case "hang_handshake":
		time.Sleep(5 * time.Second)
		return 0
	}

	// Step 1: banner, Step 2: noise + 0xaa, Step 3: wait for 0xbb.
	_, _ = os.Stdout.Write([]byte("A0001:std$"))
	_, _ = os.Stdout.Write([]byte{0x00, 0x0d, 0x0a, 0xaa})
	var ack [1]byte
	if _, err := io.ReadFull(os.Stdin, ack[:]); err != nil || ack[0] != 0xbb {
		fmt.Fprintf(os.Stderr, "bad ack byte: %x err=%v\n", ack[0], err)
		return 4
	}

	langBlob := buildTestLangBlob(map[uint32]string{
		6200: "Title",
		6201: "Video",
		6202: "Audio",
		6203: "Subtitles",
		5033: "Free space",
	})

	profiles := []string{"Default", "MKV Maker Direct"}
	currentProfile := 0
	expertMode := int32(0)
	preferredLang := "chi"
	preferredLangSet := true
	outputFolder := ""
	discOpened := false
	jobPhase := ""
	idleStep := 0
	scratch := make([]byte, DefaultScratchSize)

	for {
		cmd, inArgs, inData, err := RecvCmd(os.Stdin, scratch)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0
			}
			fmt.Fprintf(os.Stderr, "helper RecvCmd err: %v\n", err)
			return 5
		}

		switch cmd {
		case CmdCallSignalExit:
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)
			return 0

		case CmdCallAppGetString:
			id := argAt(inArgs, 0)
			i1 := argAt(inArgs, 1)
			switch id {
			case VastrInterfaceLanguage:
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, EncodeCStr("en"))
			case VastrProfileCount:
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, EncodeCStr(fmt.Sprintf("%d", len(profiles))))
			case VastrProfileString:
				if int(i1) < len(profiles) {
					_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, EncodeCStr(profiles[i1]))
				} else {
					_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
				}
			case VastrCurrentProfile:
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, EncodeCStr(fmt.Sprintf("%d", currentProfile)))
			default:
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
			}

		case CmdCallGetInterfaceLanguageData:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{4096, uint32(len(langBlob))}, langBlob)

		case CmdCallGetSettingInt:
			if argAt(inArgs, 0) == SettingAppExpertMode {
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{uint32(expertMode)}, nil)
			} else {
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
			}

		case CmdCallSetSettingInt:
			if argAt(inArgs, 0) == SettingAppExpertMode {
				expertMode = int32(argAt(inArgs, 1))
			}
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallGetSettingString:
			if argAt(inArgs, 0) == SettingAppPreferredLanguage && preferredLangSet {
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, EncodeCStr(preferredLang))
			} else {
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
			}

		case CmdCallSetSettingString:
			if argAt(inArgs, 0) == SettingAppPreferredLanguage {
				if argAt(inArgs, 1) == 0 || len(inData) == 0 {
					preferredLangSet = false
					preferredLang = ""
				} else {
					preferredLangSet = true
					preferredLang = DecodeCStr(inData)
				}
			}
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallSetProfile:
			idx := int(argAt(inArgs, 0))
			if idx >= 0 && idx < len(profiles) {
				currentProfile = idx
			}
			if discOpened {
				// Emit tree update callback when disc is already open.
				if !roundTripCallback(CmdBackSetTitleCollInfo, []uint32{0x1, 0, 1}, nil, scratch) {
					return 6
				}
			}
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{uint32(currentProfile)}, nil)

		case CmdCallUpdateAvailableDrives:
			jobPhase = "drives"
			idleStep = 0
			if !roundTripCallback(CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 6
			}
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, nil)

		case CmdCallOpenFile:
			discOpened = true
			jobPhase = "open"
			idleStep = 0
			if !roundTripCallback(CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 6
			}
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, nil)

		case CmdCallSetOutputFolder:
			outputFolder = DecodeCStr(inData)
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallSaveAllSelectedTitlesToMkv:
			if outputFolder == "" {
				_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
				continue
			}
			jobPhase = "save"
			idleStep = 0
			if !roundTripCallback(CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 6
			}
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{1}, nil)

		case CmdCallCancelAllJobs:
			if jobPhase == "save" {
				jobPhase = "canceling"
			}
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallOnIdle:
			switch jobPhase {
			case "drives":
				if !roundTripCallback(CmdBackUpdateDrive, []uint32{0, 0, DriveStateNoDrive, 0, 0}, nil, scratch) ||
					!roundTripCallback(CmdBackLeaveJobMode, nil, nil, scratch) {
					return 6
				}
				jobPhase = ""
			case "open":
				idleStep++
				if idleStep == 1 {
					if !roundTripCallback(CmdBackUpdateDrive, []uint32{0, 7, DriveStateInserted, DiskFsFlagBlurayFilesPresent, 2}, append(append(EncodeCStr("BD-ROM"), EncodeCStr("MOVIE_DISC")...), append(EncodeCStr("/dev/sr0"), 0xaa, 0xbb)...), scratch) {
						return 6
					}
				} else {
					loT, hiT := EncodeHandle(0x1000)
					loC, hiC := EncodeHandle(0x1001)
					loV, hiV := EncodeHandle(0x2000)
					loA, hiA := EncodeHandle(0x2001)
					loS, hiS := EncodeHandle(0x2002)
					if !roundTripCallback(CmdBackSetTitleCollInfo, []uint32{0x1, 0, 1}, nil, scratch) ||
						!roundTripCallback(CmdBackSetTitleInfo, []uint32{0, loT, hiT, 3, 1, loC, hiC}, nil, scratch) ||
						!roundTripCallback(CmdBackSetTrackInfo, []uint32{0, 0, loV, hiV}, nil, scratch) ||
						!roundTripCallback(CmdBackSetTrackInfo, []uint32{0, 1, loA, hiA}, nil, scratch) ||
						!roundTripCallback(CmdBackSetTrackInfo, []uint32{0, 2, loS, hiS}, nil, scratch) ||
						!roundTripCallback(CmdBackSetChapterInfo, []uint32{0, 0, 0x3000, 0}, nil, scratch) ||
						!roundTripCallback(CmdBackLeaveJobMode, nil, nil, scratch) {
						return 6
					}
					jobPhase = ""
				}
			case "save":
				idleStep++
				if idleStep == 1 {
					if !roundTripCallback(CmdBackSetTotalName, []uint32{6200}, nil, scratch) ||
						!roundTripCallback(CmdBackUpdateLayout, []uint32{6200, 1, 0, 1, 5033}, nil, scratch) ||
						!roundTripCallback(CmdBackUpdateCurrentInfo, []uint32{ProgressCurrentSourceName}, EncodeCStr("00800.mpls"), scratch) ||
						!roundTripCallback(CmdBackUpdateCurrentBar, []uint32{32768}, nil, scratch) ||
						!roundTripCallback(CmdBackUpdateTotalBar, []uint32{32768}, nil, scratch) {
						return 6
					}
				} else if scenario == "cancel_export" {
					// Stay in job mode until CmdCallCancelAllJobs arrives.
					if !roundTripCallback(CmdNop, nil, nil, scratch) {
						return 6
					}
				} else {
					var dlg bytes.Buffer
					msg := EncodeCStr("Confirm prompt")
					_ = binary.Write(&dlg, binary.BigEndian, uint16(len(msg)))
					dlg.Write(msg)
					_ = binary.Write(&dlg, binary.BigEndian, uint16(0x8000))
					_ = binary.Write(&dlg, binary.BigEndian, uint16(6203))

					if !roundTripCallback(CmdBackReportUiMessage, []uint32{1, UIMsgHidden, 0, 0}, EncodeCStr("hidden log"), scratch) ||
						!roundTripCallback(CmdBackReportUiMessage, []uint32{2, UIMsgBoxOK, 0, 0}, EncodeCStr("Saving MKV"), scratch) ||
						!roundTripCallback(CmdBackReportUiMessage, []uint32{3, UIMsgBoxYesNo, 0, 0}, EncodeCStr("Overwrite?"), scratch) ||
						!roundTripCallback(CmdBackReportUiDialog, []uint32{DialogSingleDriveTitle, 0, 2}, dlg.Bytes(), scratch) ||
						!roundTripCallback(CmdBackUpdateTotalBar, []uint32{ProgressMaxValue}, nil, scratch) ||
						!roundTripCallback(CmdBackLeaveJobMode, nil, nil, scratch) {
						return 6
					}
					jobPhase = ""
				}
			case "canceling":
				if !roundTripCallback(CmdBackLeaveJobMode, nil, nil, scratch) {
					return 6
				}
				jobPhase = ""
			}
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallGetUiItemState:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{UiItemStateEnabled}, nil)

		case CmdCallSetUiItemState:
			_ = SendCmd(os.Stdout, CmdReturn, nil, nil)

		case CmdCallGetUiItemInfo:
			h := DecodeHandle(argAt(inArgs, 0), argAt(inArgs, 1))
			attr := argAt(inArgs, 2)
			sendHelperAttr(h, attr)

		case CmdCallSetUiItemInfo:
			attr := argAt(inArgs, 2)
			mode := argAt(inArgs, 3)
			// Verify empty AttrMkvFlags uses Mode=0, dataSize=0!
			if attr == AttrMkvFlags && len(inData) == 0 && mode != SetUiInfoModeEmpty {
				fmt.Fprintf(os.Stderr, "expected Mode=0 for empty AttrMkvFlags, got mode=%d\n", mode)
				return 7
			}
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{UpdateHintItem}, nil)

		default:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0}, nil)
		}
	}
}

func sendHelperAttr(h uint64, attr uint32) {
	switch h {
	case 0x1000: // Title
		switch attr {
		case AttrType:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{6200, 0, 0}, nil)
		case AttrSourceFileName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 0}, EncodeCStr("00800.mpls"))
		case AttrOutputFileName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("title_t00.mkv"))
		default:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 0, 0}, nil)
		}
	case 0x2000: // Video j==0
		switch attr {
		case AttrType:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{6201, 0, 0}, nil)
		case AttrName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("Video"))
		default:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 0, 0}, nil)
		}
	case 0x2001: // Audio
		switch attr {
		case AttrType:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{6202, 0, 0}, nil)
		case AttrName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("Chinese Atmos"))
		case AttrLangCode:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("chi"))
		case AttrLangName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 0}, EncodeCStr("Chinese"))
		case AttrCodecShort:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 0}, EncodeCStr("TrueHD"))
		case AttrAudioChannelLayoutName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 0}, EncodeCStr("7.1"))
		case AttrOrderWeight, AttrMkvFlags:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr(""))
		default:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 0, 0}, nil)
		}
	case 0x2002: // Subtitle
		switch attr {
		case AttrType:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{6203, 0, 0}, nil)
		case AttrName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("Chinese"))
		case AttrLangCode:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr("chi"))
		case AttrLangName:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 0}, EncodeCStr("Chinese"))
		case AttrOrderWeight, AttrMkvFlags:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 1, 1}, EncodeCStr(""))
		default:
			_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 0, 0}, nil)
		}
	default:
		_ = SendCmd(os.Stdout, CmdReturn, []uint32{0, 0, 0}, nil)
	}
}

func roundTripCallback(cmd uint8, args []uint32, data []byte, scratch []byte) bool {
	if err := SendCmd(os.Stdout, cmd, args, data); err != nil {
		return false
	}
	replyCmd, _, _, err := RecvCmd(os.Stdin, scratch)
	return err == nil && replyCmd == CmdClientDone
}

func TestOpenSubprocessFullSessionAndDateOverride(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "config")
	t.Setenv("GO_WANT_GUISERVER_HELPER", "1")
	t.Setenv("GO_GUISERVER_SCENARIO", "full_session")
	t.Setenv("GO_GUISERVER_EXPECT_HOME", homeDir)

	expire := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 4, 12, 12, 0, 0, 0, time.UTC)
	var dateMu sync.Mutex
	var dateCalls []time.Time
	override := makemkv.NewCommandDateOverride(&expire).
		WithNow(func() time.Time { return now }).
		WithSince(func(time.Time) time.Duration { return time.Second }).
		WithAfter(func(time.Duration) <-chan time.Time { return make(chan time.Time) }).
		WithSetSystemDate(func(_ context.Context, target time.Time) error {
			dateMu.Lock()
			dateCalls = append(dateCalls, target)
			dateMu.Unlock()
			return nil
		})

	var logs []string
	var progress [][2]int
	confirmCalled := false

	client, err := Open(context.Background(), Config{
		Binary:       os.Args[0],
		HomeDir:      homeDir,
		DateOverride: override,
		IdleInterval: 5 * time.Millisecond,
		OnLog: func(s string) {
			logs = append(logs, s)
		},
		OnProgress: func(cur, tot int) {
			progress = append(progress, [2]int{cur, tot})
		},
		OnConfirm: func(code, flags uint32, text string) uint32 {
			confirmCalled = true
			return UIMsgYes
		},
	})
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}

	dateMu.Lock()
	if len(dateCalls) != 1 {
		t.Fatalf("expected 1 rollback date call on Open, got %d", len(dateCalls))
	}
	dateMu.Unlock()

	ctx := context.Background()
	if err := client.SetSettingInt(ctx, SettingAppExpertMode, 1); err != nil {
		t.Fatalf("SetSettingInt error: %v", err)
	}
	if v, err := client.GetSettingInt(ctx, SettingAppExpertMode); err != nil || v != 1 {
		t.Fatalf("GetSettingInt = (%d, %v)", v, err)
	}
	if v, ok, err := client.GetSettingString(ctx, SettingAppPreferredLanguage); err != nil || !ok || v != "chi" {
		t.Fatalf("GetSettingString = (%q, %v, %v)", v, ok, err)
	}
	if err := client.SetSettingString(ctx, SettingAppPreferredLanguage, nil); err != nil {
		t.Fatalf("SetSettingString(nil) error: %v", err)
	}
	if _, ok, err := client.GetSettingString(ctx, SettingAppPreferredLanguage); err != nil || ok {
		t.Fatalf("expected cleared setting to return ok=false, got (%v, %v)", ok, err)
	}

	profiles, curr, err := client.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles error: %v", err)
	}
	if !reflect.DeepEqual(profiles, []string{"Default", "MKV Maker Direct"}) || curr != 0 {
		t.Fatalf("ListProfiles = (%v, %d)", profiles, curr)
	}

	idx, treeUpdated, err := client.SelectProfileByName(ctx, "mkv maker direct")
	if err != nil || idx != 1 || treeUpdated {
		t.Fatalf("SelectProfileByName = (%d, %v, %v)", idx, treeUpdated, err)
	}

	if err := client.OpenFile(ctx, "/fake/disc/BDMV/index.bdmv", 0); err != nil {
		t.Fatalf("OpenFile error: %v", err)
	}
	if drives := client.Drives(); len(drives) != 1 || drives[0].DiskName != "MOVIE_DISC" {
		t.Fatalf("Drives = %+v", drives)
	}

	// Changing profile after disc open reports treeUpdated=true.
	if _, updated, err := client.SetProfile(ctx, 0); err != nil || !updated {
		t.Fatalf("SetProfile after open = (updated=%v, err=%v)", updated, err)
	}
	// Restore disc handles for hydration.
	if err := client.OpenFile(ctx, "/fake/disc/BDMV/index.bdmv", 0); err != nil {
		t.Fatalf("re-OpenFile error: %v", err)
	}

	coll, err := HydrateCollection(ctx, client)
	if err != nil {
		t.Fatalf("HydrateCollection error: %v", err)
	}
	title, err := FindTitleByPlaylist(coll, "00800.MPLS")
	if err != nil {
		t.Fatalf("FindTitleByPlaylist error: %v", err)
	}
	audio, subs := CollectVisibleTracks(title)
	if len(audio) != 1 || audio[0].CodecLabel != "TrueHD.7.1" || len(subs) != 1 {
		t.Fatalf("CollectVisibleTracks = (audio=%+v, subs=%+v)", audio, subs)
	}

	chi := "zh-Hans"
	res, err := ApplyExportSelection(ctx, client, coll, ExportSpec{
		Playlist:       "00800.mpls",
		OutputFileName: "out.mkv",
		Tracks: []TrackExportSpec{
			{Handle: audio[0].Handle, Language: &chi, Default: false},
			{Handle: subs[0].Handle, Language: &chi, Default: true, Forced: true},
		},
	})
	if err != nil {
		t.Fatalf("ApplyExportSelection error: %v", err)
	}
	if !res.OutputFileNameApplied || len(res.Tracks) != 2 || !res.Tracks[0].NeedsPropEditChinese {
		t.Fatalf("unexpected ApplyResult: %+v", res)
	}

	if err := client.SetOutputFolder(ctx, "/remux/.work"); err != nil {
		t.Fatalf("SetOutputFolder error: %v", err)
	}
	if err := client.SaveAllSelectedTitlesToMkv(ctx); err != nil {
		t.Fatalf("SaveAllSelectedTitlesToMkv error: %v", err)
	}

	if !confirmCalled {
		t.Fatal("expected OnConfirm to be invoked")
	}
	if len(progress) < 2 || progress[len(progress)-1] != [2]int{ProgressMaxValue, ProgressMaxValue} {
		t.Fatalf("unexpected progress events: %+v", progress)
	}
	// Verify UIMsgHidden was skipped while Saving MKV, Overwrite?, and dialog were logged.
	for _, entry := range logs {
		if entry == "hidden log" {
			t.Fatalf("UIMsgHidden message leaked to OnLog: %v", logs)
		}
	}
	if len(logs) < 3 {
		t.Fatalf("expected >= 3 logged messages, got %v", logs)
	}

	if err := client.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	dateMu.Lock()
	if len(dateCalls) != 2 {
		t.Fatalf("expected DateOverride restore on Close, got %d date changes", len(dateCalls))
	}
	dateMu.Unlock()
}

func TestSubprocessSaveCancelAllJobs(t *testing.T) {
	t.Setenv("GO_WANT_GUISERVER_HELPER", "1")
	t.Setenv("GO_GUISERVER_SCENARIO", "cancel_export")

	client, err := Open(context.Background(), Config{
		Binary:       os.Args[0],
		IdleInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	defer client.Close()

	if err := client.SetOutputFolder(context.Background(), "/remux/.work"); err != nil {
		t.Fatalf("SetOutputFolder error: %v", err)
	}

	cancelCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err = client.SaveAllSelectedTitlesToMkv(cancelCtx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on canceled export, got %v", err)
	}

	// Client must still be healthy after graceful cancellation.
	if _, _, err := client.ListProfiles(context.Background()); err != nil {
		t.Fatalf("expected client to remain responsive after CancelAllJobs, got %v", err)
	}
}

func TestOpenSubprocessStartupTimeoutAndBadABIRestoreDateOverride(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scenario string
		timeout  time.Duration
	}{
		{name: "bad_abi", scenario: "bad_abi", timeout: time.Second},
		{name: "hang_handshake", scenario: "hang_handshake", timeout: 60 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GO_WANT_GUISERVER_HELPER", "1")
			t.Setenv("GO_GUISERVER_SCENARIO", tc.scenario)

			expire := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
			now := time.Date(2026, 4, 12, 12, 0, 0, 0, time.UTC)
			var mu sync.Mutex
			calls := 0
			override := makemkv.NewCommandDateOverride(&expire).
				WithNow(func() time.Time { return now }).
				WithSince(func(time.Time) time.Duration { return time.Second }).
				WithAfter(func(time.Duration) <-chan time.Time { return make(chan time.Time) }).
				WithSetSystemDate(func(context.Context, time.Time) error {
					mu.Lock()
					calls++
					mu.Unlock()
					return nil
				})

			_, err := Open(context.Background(), Config{
				Binary:         os.Args[0],
				DateOverride:   override,
				StartupTimeout: tc.timeout,
			})
			if err == nil {
				t.Fatalf("expected Open(%s) to fail", tc.name)
			}
			mu.Lock()
			gotCalls := calls
			mu.Unlock()
			if gotCalls != 2 {
				t.Fatalf("expected DateOverride rollback + restore on Open failure, got %d calls", gotCalls)
			}
		})
	}
}

func TestPipeClientProtocolDetails(t *testing.T) {
	prClient, pwServer := io.Pipe()
	prServer, pwClient := io.Pipe()

	var serverErr error
	var observedFrames [][]byte
	var mu sync.Mutex
	done := make(chan struct{})

	go func() {
		defer close(done)
		defer pwServer.Close()

		// Step 1-3 handshake with leading bytes before 0xaa.
		_, _ = pwServer.Write([]byte("A0001:pipe$"))
		_, _ = pwServer.Write([]byte{0x01, 0x02, 0xaa})
		var ack [1]byte
		if _, err := io.ReadFull(prServer, ack[:]); err != nil || ack[0] != 0xbb {
			serverErr = fmt.Errorf("bad ack: %x %v", ack[0], err)
			return
		}

		scratch := make([]byte, DefaultScratchSize)
		for {
			cmd, args, data, err := RecvCmd(prServer, scratch)
			if err != nil {
				return
			}
			// Capture raw header + payload behavior for SetUiItemInfo & SetSettingString.
			switch cmd {
			case CmdCallAppGetString:
				_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
			case CmdCallSetUiItemInfo:
				mu.Lock()
				var raw bytes.Buffer
				_ = SendCmd(&raw, cmd, args, data)
				observedFrames = append(observedFrames, raw.Bytes())
				mu.Unlock()
				_ = SendCmd(pwServer, CmdReturn, []uint32{UpdateHintItemAndTitleFlags}, nil)
			case CmdCallSetSettingString:
				mu.Lock()
				var raw bytes.Buffer
				_ = SendCmd(&raw, cmd, args, data)
				observedFrames = append(observedFrames, raw.Bytes())
				mu.Unlock()
				_ = SendCmd(pwServer, CmdReturn, nil, nil)
			case CmdCallSaveAllSelectedTitlesToMkv:
				// Exercise apNop, BOXWARNING, BOXYESNO (with nil OnConfirm -> UIMsgNo), apBackReportUiDialog, and apBackExit.
				_ = SendCmd(pwServer, CmdNop, nil, nil)
				c1, _, _, _ := RecvCmd(prServer, scratch)
				if c1 != CmdClientDone {
					serverErr = fmt.Errorf("after apNop got %d", c1)
					return
				}

				_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{10, UIMsgBoxWarning, 0, 0}, EncodeCStr("warn"))
				c2, a2, d2, _ := RecvCmd(prServer, scratch)
				if c2 != CmdClientDone || len(a2) != 1 || a2[0] != UIMsgYes || len(d2) != 0 {
					serverErr = fmt.Errorf("BOXWARNING reply mismatch: cmd=%d args=%v len=%d", c2, a2, len(d2))
					return
				}

				_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{11, UIMsgBoxYesNoReg, 0, 0}, EncodeCStr("register?"))
				c3, a3, d3, _ := RecvCmd(prServer, scratch)
				if c3 != CmdClientDone || len(a3) != 1 || a3[0] != UIMsgNo || len(d3) != 0 {
					serverErr = fmt.Errorf("BOXYESNO default reply mismatch: cmd=%d args=%v len=%d", c3, a3, len(d3))
					return
				}

				var dlg bytes.Buffer
				_ = binary.Write(&dlg, binary.BigEndian, uint16(5))
				dlg.Write(EncodeCStr("Ask?"))
				_ = SendCmd(pwServer, CmdBackReportUiDialog, []uint32{DialogDvdManualTitle, 0, 1}, dlg.Bytes())
				c4, a4, d4, _ := RecvCmd(prServer, scratch)
				if c4 != CmdClientDone || len(a4) != 1 || a4[0] != UIMsgNo || !bytes.Equal(d4, []byte{0}) {
					serverErr = fmt.Errorf("ReportUiDialog reply mismatch: cmd=%d args=%v data=%x", c4, a4, d4)
					return
				}

				_ = SendCmd(pwServer, CmdBackExit, nil, nil)
				return
			case CmdCallSignalExit:
				_ = SendCmd(pwServer, CmdBackExit, nil, nil)
				return
			}
		}
	}()

	var logged []string
	client, err := OpenStreams(context.Background(), prClient, pwClient, Config{
		OnLog: func(s string) { logged = append(logged, s) },
	})
	if err != nil {
		t.Fatalf("OpenStreams error: %v", err)
	}

	// Empty SetUiItemInfo MUST send args[3]=0, dataSize=0!
	hint, err := client.SetUiItemInfo(context.Background(), 0x1234, AttrMkvFlags, "")
	if err != nil || hint != UpdateHintItemAndTitleFlags {
		t.Fatalf("SetUiItemInfo('') = (%d, %v)", hint, err)
	}
	if _, err := client.SetUiItemInfo(context.Background(), 0x1234, AttrMkvFlags, "df"); err != nil {
		t.Fatalf("SetUiItemInfo('df') error: %v", err)
	}
	if err := client.SetSettingString(context.Background(), SettingAppProxy, nil); err != nil {
		t.Fatalf("SetSettingString(nil) error: %v", err)
	}
	emptyStr := ""
	if err := client.SetSettingString(context.Background(), SettingAppProxy, &emptyStr); err != nil {
		t.Fatalf("SetSettingString('') error: %v", err)
	}

	// SaveAllSelectedTitlesToMkv should hit apBackExit -> ErrBackendExited.
	err = client.SaveAllSelectedTitlesToMkv(context.Background())
	if !errors.Is(err, ErrBackendExited) {
		t.Fatalf("expected ErrBackendExited, got %v", err)
	}
	_ = client.Close()
	<-done

	if serverErr != nil {
		t.Fatalf("server verification failed: %v", serverErr)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(observedFrames) != 4 {
		t.Fatalf("expected 4 observed frames, got %d", len(observedFrames))
	}

	// Check SetUiItemInfo("", AttrMkvFlags) exact header: cmd=35, argCount=4, dataSize=0, args[3]=0.
	hdr0 := binary.LittleEndian.Uint32(observedFrames[0][0:4])
	c0, ac0, ds0 := UnpackCmdHeader(hdr0)
	mode0 := binary.LittleEndian.Uint32(observedFrames[0][16:20])
	if c0 != CmdCallSetUiItemInfo || ac0 != 4 || ds0 != 0 || mode0 != 0 || len(observedFrames[0]) != 20 {
		t.Fatalf("empty SetUiItemInfo frame = (%d,%d,%d) mode=%d len=%d", c0, ac0, ds0, mode0, len(observedFrames[0]))
	}

	// Check SetUiItemInfo("df") exact header: Mode=1, dataSize=3.
	hdr1 := binary.LittleEndian.Uint32(observedFrames[1][0:4])
	_, _, ds1 := UnpackCmdHeader(hdr1)
	mode1 := binary.LittleEndian.Uint32(observedFrames[1][16:20])
	if mode1 != 1 || ds1 != 3 {
		t.Fatalf("non-empty SetUiItemInfo frame mode=%d ds=%d", mode1, ds1)
	}

	// Check SetSettingString(nil): args[1]=0, dataSize=0.
	hdr2 := binary.LittleEndian.Uint32(observedFrames[2][0:4])
	_, _, ds2 := UnpackCmdHeader(hdr2)
	flag2 := binary.LittleEndian.Uint32(observedFrames[2][8:12])
	if flag2 != 0 || ds2 != 0 {
		t.Fatalf("nil SetSettingString flag=%d ds=%d", flag2, ds2)
	}

	// Check SetSettingString(&""): args[1]=1, dataSize=1.
	hdr3 := binary.LittleEndian.Uint32(observedFrames[3][0:4])
	_, _, ds3 := UnpackCmdHeader(hdr3)
	flag3 := binary.LittleEndian.Uint32(observedFrames[3][8:12])
	if flag3 != 1 || ds3 != 1 {
		t.Fatalf("empty non-nil SetSettingString flag=%d ds=%d", flag3, ds3)
	}

	if !strings.Contains(strings.Join(logged, "\n"), "Ask?") {
		t.Fatalf("expected dialog text in OnLog, got %v", logged)
	}
}

func TestClientUpdateAvailableDrives(t *testing.T) {
	t.Setenv("GO_WANT_GUISERVER_HELPER", "1")
	t.Setenv("GO_GUISERVER_SCENARIO", "full_session")

	var mu sync.Mutex
	var traces []string
	client, err := Open(context.Background(), Config{
		Binary:       os.Args[0],
		IdleInterval: 5 * time.Millisecond,
		OnTrace: func(s string) {
			mu.Lock()
			traces = append(traces, s)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	defer client.Close()

	if err := client.UpdateAvailableDrives(context.Background(), 0); err != nil {
		t.Fatalf("UpdateAvailableDrives error: %v", err)
	}

	drives := client.Drives()
	drive, ok := drives[0]
	if !ok {
		t.Fatalf("expected drive[0] update, got %+v", drives)
	}
	if drive.State != DriveStateNoDrive {
		t.Fatalf("drive[0].State = %d, want %d", drive.State, DriveStateNoDrive)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(traces) == 0 {
		t.Fatal("expected OnTrace callbacks to be recorded")
	}
}

func TestOpenFileAndSaveReportMakeMKVUIErrors(t *testing.T) {
	t.Run("OpenFile returns error when disc open reports fatal message and no titles", func(t *testing.T) {
		prClient, pwServer := io.Pipe()
		prServer, pwClient := io.Pipe()

		done := make(chan struct{})
		go func() {
			defer close(done)
			defer pwServer.Close()

			_, _ = pwServer.Write([]byte("A0001:pipe$"))
			_, _ = pwServer.Write([]byte{0xaa})
			var ack [1]byte
			if _, err := io.ReadFull(prServer, ack[:]); err != nil {
				return
			}

			scratch := make([]byte, DefaultScratchSize)
			for {
				cmd, _, _, err := RecvCmd(prServer, scratch)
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
					_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{10, UIMsgBoxError, 0, 0}, EncodeCStr("This application version is too old. Please download the latest version at http://www.makemkv.com/"))
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{11, UIMsgBoxOK, 0, 0}, EncodeCStr("Failed to open disc"))
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdBackLeaveJobMode, nil, nil)
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdReturn, nil, nil)
				case CmdCallSignalExit:
					_ = SendCmd(pwServer, CmdReturn, nil, nil)
					return
				}
			}
		}()

		client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
		if err != nil {
			t.Fatalf("OpenStreams error: %v", err)
		}
		defer func() {
			_ = client.Close()
			<-done
		}()

		err = client.OpenFile(context.Background(), "/fake/disc/BDMV/index.bdmv", 0)
		if err == nil || !strings.Contains(err.Error(), "too old") || !strings.Contains(err.Error(), "Failed to open disc") {
			t.Fatalf("expected OpenFile to surface MakeMKV UI errors, got %v", err)
		}
	})

	t.Run("SaveAllSelectedTitlesToMkv returns error on UIMsgBoxError or failed title summary", func(t *testing.T) {
		prClient, pwServer := io.Pipe()
		prServer, pwClient := io.Pipe()

		done := make(chan struct{})
		go func() {
			defer close(done)
			defer pwServer.Close()

			_, _ = pwServer.Write([]byte("A0001:pipe$"))
			_, _ = pwServer.Write([]byte{0xaa})
			var ack [1]byte
			if _, err := io.ReadFull(prServer, ack[:]); err != nil {
				return
			}

			scratch := make([]byte, DefaultScratchSize)
			for {
				cmd, _, _, err := RecvCmd(prServer, scratch)
				if err != nil {
					return
				}
				switch cmd {
				case CmdCallAppGetString:
					_ = SendCmd(pwServer, CmdReturn, []uint32{0}, nil)
				case CmdCallSaveAllSelectedTitlesToMkv:
					_ = SendCmd(pwServer, CmdBackEnterJobMode, []uint32{0}, nil)
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdReturn, []uint32{1}, nil)
				case CmdCallOnIdle:
					_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{20, UIMsgBoxError, 0, 0}, EncodeCStr("Error 'Posix error - No space left on device'"))
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdBackReportUiMessage, []uint32{21, UIMsgBoxOK, 0, 0}, EncodeCStr("0 titles saved, 1 failed"))
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdBackLeaveJobMode, nil, nil)
					_, _, _, _ = RecvCmd(prServer, scratch)
					_ = SendCmd(pwServer, CmdReturn, nil, nil)
				case CmdCallSignalExit:
					_ = SendCmd(pwServer, CmdReturn, nil, nil)
					return
				}
			}
		}()

		client, err := OpenStreams(context.Background(), prClient, pwClient, Config{})
		if err != nil {
			t.Fatalf("OpenStreams error: %v", err)
		}
		defer func() {
			_ = client.Close()
			<-done
		}()

		err = client.SaveAllSelectedTitlesToMkv(context.Background())
		if err == nil || !strings.Contains(err.Error(), "No space left on device") || !strings.Contains(err.Error(), "0 titles saved, 1 failed") {
			t.Fatalf("expected SaveAllSelectedTitlesToMkv to fail with UI errors, got %v", err)
		}
	})
}

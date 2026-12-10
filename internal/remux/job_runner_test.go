package remux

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
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

func init() {
	if os.Getenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER") == "1" && len(os.Args) >= 3 && os.Args[1] == "guiserver" {
		os.Exit(runJobRunnerGuiserverHelper(os.Args[1:]))
	}
}

type fileWritingRunner struct {
	run func(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, error)
}

func (r fileWritingRunner) Run(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
	return r.run(ctx, draft, args, onOutput)
}

type guiserverTraceCall struct {
	Cmd     uint8    `json:"cmd"`
	Handle  uint64   `json:"handle,omitempty"`
	Attr    uint32   `json:"attr,omitempty"`
	Mode    uint32   `json:"mode,omitempty"`
	State   uint32   `json:"state,omitempty"`
	Data    string   `json:"data,omitempty"`
	RawArgs []uint32 `json:"rawArgs,omitempty"`
}

type guiserverTrace struct {
	Home            string               `json:"home"`
	ExpertMode      int32                `json:"expertMode"`
	SelectedProfile string               `json:"selectedProfile"`
	OpenFilePath    string               `json:"openFilePath"`
	OpenFileFlags   uint32               `json:"openFileFlags"`
	OutputFolder    string               `json:"outputFolder"`
	SignalExitSeen  bool                 `json:"signalExitSeen"`
	Calls           []guiserverTraceCall `json:"calls"`
}

func runJobRunnerGuiserverHelper(args []string) int {
	if len(args) != 2 || args[0] != "guiserver" || args[1] != guiserver.ABIVersion+"+std" {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected args: %v\n", args)
		return 2
	}
	if wantHome := os.Getenv("JOBRUNNER_GUISERVER_EXPECT_HOME"); wantHome != "" && os.Getenv("HOME") != wantHome {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected HOME=%q want=%q\n", os.Getenv("HOME"), wantHome)
		return 3
	}

	_, _ = os.Stdout.Write([]byte(guiserver.ABIVersion + ":jobrunner-helper$"))
	_, _ = os.Stdout.Write([]byte{0x00, 0xaa})
	var ack [1]byte
	if _, err := io.ReadFull(os.Stdin, ack[:]); err != nil || ack[0] != 0xbb {
		_, _ = fmt.Fprintf(os.Stderr, "bad ack: %x err=%v\n", ack[0], err)
		return 4
	}

	langBlob := buildJobRunnerTestLangBlob(map[uint32]string{
		6200: "Title",
		6201: "Video",
		6202: "Audio",
		6203: "Subtitles",
	})

	profiles := []string{"Default", "MKV Maker Direct"}
	if rawProfiles := strings.TrimSpace(os.Getenv("JOBRUNNER_GUISERVER_PROFILES")); rawProfiles != "" {
		profiles = strings.Split(rawProfiles, ",")
	}
	scenario := os.Getenv("JOBRUNNER_GUISERVER_SCENARIO")
	writableVideoName := os.Getenv("JOBRUNNER_GUISERVER_WRITABLE_VIDEO_NAME") != "0"
	writableOutputName := os.Getenv("JOBRUNNER_GUISERVER_WRITABLE_OUTPUT_NAME") != "0"

	trace := guiserverTrace{
		Home: os.Getenv("HOME"),
	}
	currentProfile := 0
	outputFileName := "title_t00.mkv"
	jobPhase := ""
	idleStep := 0
	scratch := make([]byte, guiserver.DefaultScratchSize)

	writeTrace := func() {
		traceFile := strings.TrimSpace(os.Getenv("JOBRUNNER_GUISERVER_TRACE_FILE"))
		if traceFile == "" {
			return
		}
		if payload, err := json.Marshal(trace); err == nil {
			_ = os.WriteFile(traceFile, payload, 0o644)
		}
	}

	for {
		cmd, inArgs, inData, err := guiserver.RecvCmd(os.Stdin, scratch)
		if err != nil {
			writeTrace()
			if errors.Is(err, io.EOF) {
				return 0
			}
			_, _ = fmt.Fprintf(os.Stderr, "helper RecvCmd err: %v\n", err)
			return 5
		}

		switch cmd {
		case guiserver.CmdCallSignalExit:
			trace.SignalExitSeen = true
			writeTrace()
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)
			return 0

		case guiserver.CmdCallAppGetString:
			id := helperArgAt(inArgs, 0)
			i1 := helperArgAt(inArgs, 1)
			switch id {
			case guiserver.VastrInterfaceLanguage:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr("en"))
			case guiserver.VastrProfileCount:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(fmt.Sprintf("%d", len(profiles))))
			case guiserver.VastrProfileString:
				if int(i1) < len(profiles) {
					_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(profiles[i1]))
				} else {
					_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
				}
			case guiserver.VastrCurrentProfile:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, guiserver.EncodeCStr(fmt.Sprintf("%d", currentProfile)))
			default:
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
			}

		case guiserver.CmdCallGetInterfaceLanguageData:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{4096, uint32(len(langBlob))}, langBlob)

		case guiserver.CmdCallUpdateAvailableDrives:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, nil)

		case guiserver.CmdCallSetSettingInt:
			if helperArgAt(inArgs, 0) == guiserver.SettingAppExpertMode {
				trace.ExpertMode = int32(helperArgAt(inArgs, 1))
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallSetProfile:
			idx := int(helperArgAt(inArgs, 0))
			if idx >= 0 && idx < len(profiles) {
				currentProfile = idx
				trace.SelectedProfile = strings.TrimSpace(profiles[idx])
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{uint32(currentProfile)}, nil)

		case guiserver.CmdCallOpenFile:
			trace.OpenFileFlags = helperArgAt(inArgs, 0)
			trace.OpenFilePath = guiserver.DecodeCStr(inData)
			jobPhase = "open"
			idleStep = 0
			if !helperRoundTripCallback(guiserver.CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 6
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, nil)

		case guiserver.CmdCallSetOutputFolder:
			trace.OutputFolder = guiserver.DecodeCStr(inData)
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallSaveAllSelectedTitlesToMkv:
			if trace.OutputFolder == "" {
				_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
				continue
			}
			jobPhase = "save"
			idleStep = 0
			if !helperRoundTripCallback(guiserver.CmdBackEnterJobMode, []uint32{0}, nil, scratch) {
				return 6
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{1}, nil)

		case guiserver.CmdCallOnIdle:
			switch jobPhase {
			case "open":
				idleStep++
				if idleStep == 1 {
					// Emit open-phase progress that JobRunner must ignore until saving starts.
					if !helperRoundTripCallback(guiserver.CmdBackUpdateTotalBar, []uint32{guiserver.ProgressMaxValue}, nil, scratch) {
						return 6
					}
				} else {
					loT0, hiT0 := guiserver.EncodeHandle(0x1000)
					loT1, hiT1 := guiserver.EncodeHandle(0x1001)
					loC0, hiC0 := guiserver.EncodeHandle(0x1100)
					loC1, hiC1 := guiserver.EncodeHandle(0x1101)
					loV, hiV := guiserver.EncodeHandle(0x2000)
					loA0, hiA0 := guiserver.EncodeHandle(0x2001)
					loACore, hiACore := guiserver.EncodeHandle(0x2002)
					loA1, hiA1 := guiserver.EncodeHandle(0x2003)
					loS0, hiS0 := guiserver.EncodeHandle(0x2004)
					loSFrc, hiSFrc := guiserver.EncodeHandle(0x2005)
					loS1, hiS1 := guiserver.EncodeHandle(0x2006)
					if !helperRoundTripCallback(guiserver.CmdBackSetTitleCollInfo, []uint32{0x1, 0, 2}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTitleInfo, []uint32{0, loT0, hiT0, 0, 0, loC0, hiC0}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTitleInfo, []uint32{1, loT1, hiT1, 7, 1, loC1, hiC1}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 0, loV, hiV}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 1, loA0, hiA0}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 2, loACore, hiACore}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 3, loA1, hiA1}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 4, loS0, hiS0}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 5, loSFrc, hiSFrc}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackSetTrackInfo, []uint32{1, 6, loS1, hiS1}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackLeaveJobMode, nil, nil, scratch) {
						return 6
					}
					jobPhase = ""
				}

			case "save":
				idleStep++
				if idleStep == 1 {
					if !helperRoundTripCallback(guiserver.CmdBackReportUiMessage, []uint32{2, guiserver.UIMsgBoxOK, 0, 0}, guiserver.EncodeCStr("Saving 1 titles into directory "+trace.OutputFolder), scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackUpdateTotalBar, []uint32{16384}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackUpdateTotalBar, []uint32{32768}, nil, scratch) {
						return 6
					}
				} else if scenario == "save_fail" {
					_ = helperRoundTripCallback(guiserver.CmdBackReportUiMessage, []uint32{3, guiserver.UIMsgBoxError, 0, 0}, guiserver.EncodeCStr("Copy failed on disc read"), scratch)
					writeTrace()
					_ = guiserver.SendCmd(os.Stdout, guiserver.CmdBackExit, nil, nil)
					return 0
				} else {
					if scenario != "no_mkv" {
						if err := os.MkdirAll(trace.OutputFolder, 0o755); err != nil {
							return 8
						}
						targetFile := filepath.Join(trace.OutputFolder, outputFileName)
						if err := os.WriteFile(targetFile, []byte("guiserver-mkv-data"), 0o644); err != nil {
							return 8
						}
					}
					if !helperRoundTripCallback(guiserver.CmdBackUpdateTotalBar, []uint32{guiserver.ProgressMaxValue}, nil, scratch) ||
						!helperRoundTripCallback(guiserver.CmdBackLeaveJobMode, nil, nil, scratch) {
						return 6
					}
					jobPhase = ""
				}
			}
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallGetUiItemState:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{guiserver.UiItemStateEnabled}, nil)

		case guiserver.CmdCallSetUiItemState:
			h := guiserver.DecodeHandle(helperArgAt(inArgs, 0), helperArgAt(inArgs, 1))
			trace.Calls = append(trace.Calls, guiserverTraceCall{
				Cmd:    cmd,
				Handle: h,
				State:  helperArgAt(inArgs, 2),
			})
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, nil, nil)

		case guiserver.CmdCallGetUiItemInfo:
			h := guiserver.DecodeHandle(helperArgAt(inArgs, 0), helperArgAt(inArgs, 1))
			attr := helperArgAt(inArgs, 2)
			sendJobRunnerHelperAttr(h, attr, writableVideoName, writableOutputName)

		case guiserver.CmdCallSetUiItemInfo:
			h := guiserver.DecodeHandle(helperArgAt(inArgs, 0), helperArgAt(inArgs, 1))
			attr := helperArgAt(inArgs, 2)
			mode := helperArgAt(inArgs, 3)
			if attr == guiserver.AttrMkvFlags && len(inData) == 0 && mode != guiserver.SetUiInfoModeEmpty {
				_, _ = fmt.Fprintf(os.Stderr, "expected Mode=0 for empty AttrMkvFlags, got mode=%d\n", mode)
				return 7
			}
			val := guiserver.DecodeCStr(inData)
			if h == 0x1001 && attr == guiserver.AttrOutputFileName && mode == guiserver.SetUiInfoModeSet && val != "" {
				outputFileName = val
			}
			trace.Calls = append(trace.Calls, guiserverTraceCall{
				Cmd:    cmd,
				Handle: h,
				Attr:   attr,
				Mode:   mode,
				Data:   val,
			})
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{guiserver.UpdateHintItem}, nil)

		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0}, nil)
		}
	}
}

func sendJobRunnerHelperAttr(h uint64, attr uint32, writableVideoName, writableOutputName bool) {
	wVideo := uint32(0)
	if writableVideoName {
		wVideo = 1
	}
	wOut := uint32(0)
	if writableOutputName {
		wOut = 1
	}

	switch h {
	case 0x1000: // Other title 00001.mpls
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6200, 0, 0}, nil)
		case guiserver.AttrSourceFileName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("00001.mpls"))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x1001: // Target title 00801.mpls
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6200, 0, 0}, nil)
		case guiserver.AttrSourceFileName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("00801.mpls"))
		case guiserver.AttrOutputFileName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, wOut}, guiserver.EncodeCStr("title_t00.mkv"))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2000: // Video j==0
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6201, 0, 0}, nil)
		case guiserver.AttrName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, wVideo}, guiserver.EncodeCStr("Video"))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2001: // Visible Audio 0: English TrueHD
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6202, 0, 0}, nil)
		case guiserver.AttrName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("English Atmos"))
		case guiserver.AttrLangCode:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("eng"))
		case guiserver.AttrLangName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("English"))
		case guiserver.AttrCodecId:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("A_TRUEHD"))
		case guiserver.AttrCodecShort:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("TrueHD"))
		case guiserver.AttrAudioChannelsCount:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("8"))
		case guiserver.AttrAudioChannelLayoutName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("7.1"))
		case guiserver.AttrOrderWeight, guiserver.AttrMkvFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr(""))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2002: // Hidden Core Audio
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6202, 0, 0}, nil)
		case guiserver.AttrCodecId:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("A_AC3"))
		case guiserver.AttrStreamFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr(fmt.Sprintf("%d", guiserver.StreamFlagCoreAudio|guiserver.StreamFlagDerivedStream)))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2003: // Visible Audio 1: Chinese DTS-HD MA
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6202, 0, 0}, nil)
		case guiserver.AttrName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("Chinese DTS"))
		case guiserver.AttrLangCode:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("chi"))
		case guiserver.AttrLangName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("Chinese"))
		case guiserver.AttrCodecId:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("A_DTS"))
		case guiserver.AttrCodecShort:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("DTS-HD MA"))
		case guiserver.AttrAudioChannelsCount:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("8"))
		case guiserver.AttrAudioChannelLayoutName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("7.1"))
		case guiserver.AttrOrderWeight, guiserver.AttrMkvFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr(""))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2004: // Visible Subtitle 0: English PGS
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6203, 0, 0}, nil)
		case guiserver.AttrName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("English PGS"))
		case guiserver.AttrLangCode:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("eng"))
		case guiserver.AttrLangName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("English"))
		case guiserver.AttrOrderWeight, guiserver.AttrMkvFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr(""))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2005: // Hidden Forced Subtitle
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6203, 0, 0}, nil)
		case guiserver.AttrLangCode:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("chi"))
		case guiserver.AttrStreamFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr(fmt.Sprintf("%d", guiserver.StreamFlagForcedSubtitles|guiserver.StreamFlagDerivedStream)))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	case 0x2006: // Visible Subtitle 1: Chinese PGS
		switch attr {
		case guiserver.AttrType:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{6203, 0, 0}, nil)
		case guiserver.AttrName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("Chinese PGS"))
		case guiserver.AttrLangCode:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr("chi"))
		case guiserver.AttrLangName:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 0}, guiserver.EncodeCStr("Chinese"))
		case guiserver.AttrOrderWeight, guiserver.AttrMkvFlags:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 1, 1}, guiserver.EncodeCStr(""))
		default:
			_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
		}

	default:
		_ = guiserver.SendCmd(os.Stdout, guiserver.CmdReturn, []uint32{0, 0, 0}, nil)
	}
}

func helperRoundTripCallback(cmd uint8, args []uint32, data []byte, scratch []byte) bool {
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

func buildJobRunnerTestLangBlob(entries map[uint32]string) []byte {
	keys := make([]uint32, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	count := len(keys)
	headerBytes := (1 + 2*count) * 4
	raw := make([]byte, headerBytes)
	binary.LittleEndian.PutUint32(raw[0:4], uint32(count))

	for i, k := range keys {
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
		u32Off := uint32(len(raw) / 4)
		binary.LittleEndian.PutUint32(raw[(1+i)*4:(2+i)*4], k)
		binary.LittleEndian.PutUint32(raw[(1+count+i)*4:(2+count+i)*4], u32Off)

		encoded := utf16.Encode([]rune(entries[k]))
		encoded = append(encoded, 0)
		for _, u := range encoded {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], u)
			raw = append(raw, b[:]...)
		}
	}

	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return compressed.Bytes()
}

func marshalPayload(t *testing.T, payload any) string {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return string(encoded)
}

func TestBuildExecutionDraftUsesExistingPlaylistPathCaseInsensitive(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	playlistPath := filepath.Join(sourcePath, "PLAYLIST", "00801.mpls")
	entryPath := filepath.Join(sourcePath, "index.bdmv")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	if err := os.WriteFile(entryPath, []byte("bdmv"), 0o644); err != nil {
		t.Fatalf("write entry failed: %v", err)
	}

	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Disc", "path": sourcePath, "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 4, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": "/remux/Disc.mkv",
		}),
	}

	draft, err := runner.BuildExecutionDraft(req)
	if err != nil {
		t.Fatalf("BuildExecutionDraft returned error: %v", err)
	}
	if draft.SourcePath != playlistPath {
		t.Fatalf("expected SourcePath %q, got %q", playlistPath, draft.SourcePath)
	}
	if draft.MakeMKVSourcePath != sourcePath {
		t.Fatalf("expected MakeMKVSourcePath %q, got %q", sourcePath, draft.MakeMKVSourcePath)
	}

	preview, err := runner.CommandPreview(req)
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if !strings.HasPrefix(preview, "makemkvcon guiserver A0001+std\n") {
		t.Fatalf("expected single-pass guiserver preview, got %q", preview)
	}
	if !strings.Contains(preview, entryPath) {
		t.Fatalf("expected preview to contain open path %q, got %q", entryPath, preview)
	}
	if !strings.Contains(preview, "00801.MPLS") || !strings.Contains(preview, "/remux/Disc.mkv") {
		t.Fatalf("expected preview to contain playlist and output path, got %q", preview)
	}
	if strings.Contains(preview, "mkvpropedit") {
		t.Fatalf("did not expect mkvpropedit hint when no Chinese tracks are selected, got %q", preview)
	}
}

func TestBuildExecutionDraftPreservesISOPathForMakeMKVStage(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Nightcrawler",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   "/remux/Nightcrawler.mkv",
		PlaylistName: "00800.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Nightcrawler", "path": "/bd_input/Nightcrawler.iso", "type": "iso"},
			"bdinfo": map[string]any{"playlistName": "00800.MPLS"},
			"draft": map[string]any{
				"playlistName": "00800.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00800.MPLS", "titleId": 4, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": "/remux/Nightcrawler.mkv",
		}),
	}

	draft, err := runner.BuildExecutionDraft(req)
	if err != nil {
		t.Fatalf("BuildExecutionDraft returned error: %v", err)
	}
	if draft.SourcePath != "/bd_input/Nightcrawler.iso" {
		t.Fatalf("expected ISO SourcePath to be preserved, got %q", draft.SourcePath)
	}
	if draft.MakeMKVSourcePath != "/bd_input/Nightcrawler.iso" {
		t.Fatalf("expected MakeMKVSourcePath to preserve ISO path, got %q", draft.MakeMKVSourcePath)
	}

	preview, err := runner.CommandPreview(req)
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if !strings.HasPrefix(preview, "makemkvcon guiserver A0001+std\n") {
		t.Fatalf("expected single-pass guiserver preview, got %q", preview)
	}
	wantISO := filepath.Clean("/bd_input/Nightcrawler.iso")
	if !strings.Contains(preview, wantISO) {
		t.Fatalf("expected preview to contain ISO open path %q, got %q", wantISO, preview)
	}
}

func TestJobRunnerCommandPreviewShowsPropEditHintOnlyForSelectedChineseTracks(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	makeReq := func(audioLang string, audioSelected bool, subLang string, subSelected bool) StartRequest {
		return StartRequest{
			SourceName:   "Disc",
			OutputName:   "Disc.mkv",
			OutputPath:   "/remux/Disc.mkv",
			PlaylistName: "00800.MPLS",
			PayloadJSON: marshalPayload(t, map[string]any{
				"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc.iso", "type": "iso"},
				"bdinfo": map[string]any{"playlistName": "00800.MPLS"},
				"draft": map[string]any{
					"playlistName": "00800.MPLS",
					"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
					"audio": []any{
						map[string]any{"id": "A1", "sourceIndex": 0, "name": "Audio", "language": audioLang, "selected": audioSelected},
					},
					"subtitles": []any{
						map[string]any{"id": "S1", "sourceIndex": 0, "name": "Sub", "language": subLang, "selected": subSelected},
					},
					"makemkv": map[string]any{"playlistName": "00800.MPLS", "titleId": 0, "audio": []any{}, "subtitles": []any{}},
				},
				"outputPath": "/remux/Disc.mkv",
			}),
		}
	}

	previewWithChinese, err := runner.CommandPreview(makeReq("eng", true, "chi", true))
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if !strings.Contains(previewWithChinese, "+ mkvpropedit zh-Hans") {
		t.Fatalf("expected + mkvpropedit zh-Hans in preview, got %q", previewWithChinese)
	}

	previewUnselectedChinese, err := runner.CommandPreview(makeReq("eng", true, "zh-Hans", false))
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if strings.Contains(previewUnselectedChinese, "+ mkvpropedit zh-Hans") {
		t.Fatalf("did not expect + mkvpropedit zh-Hans for unselected track, got %q", previewUnselectedChinese)
	}
}

func TestBuildExecutionDraftMarksMissingMakeMKVTitleIDAsInvalidSentinel(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Nightcrawler",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   "/remux/Nightcrawler.mkv",
		PlaylistName: "00800.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Nightcrawler", "path": "/bd_input/Nightcrawler.iso", "type": "iso"},
			"bdinfo": map[string]any{"playlistName": "00800.MPLS"},
			"draft": map[string]any{
				"playlistName": "00800.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00800.MPLS", "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": "/remux/Nightcrawler.mkv",
		}),
	}

	draft, err := runner.BuildExecutionDraft(req)
	if err != nil {
		t.Fatalf("BuildExecutionDraft returned error: %v", err)
	}
	if draft.MakeMKV.TitleID != -1 {
		t.Fatalf("expected missing MakeMKV title id to decode as -1, got %d", draft.MakeMKV.TitleID)
	}
}

func TestBuildExecutionDraftPreservesMakeMKVCacheAndSourceIndexes(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc", "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"title":          "Disc",
				"playlistName":   "00801.MPLS",
				"dvMergeEnabled": true,
				"segmentPaths":   []string{"/bd_input/Disc/BDMV/STREAM/00001.m2ts"},
				"video":          map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p", "hdrType": "DV.HDR"},
				"audio":          []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English Atmos", "language": "eng", "codecLabel": "TrueHD.7.1", "default": true, "selected": true}},
				"subtitles":      []any{map[string]any{"id": "S1", "sourceIndex": 1, "name": "English", "language": "eng", "default": false, "selected": true, "forced": true}},
				"makemkv": map[string]any{
					"playlistName": "00801.MPLS",
					"titleId":      3,
					"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English Atmos", "language": "eng", "codecLabel": "TrueHD.7.1", "default": true, "selected": true}},
					"subtitles":    []any{map[string]any{"id": "S1", "sourceIndex": 1, "name": "English", "language": "eng", "default": false, "selected": true, "forced": true}},
				},
			},
			"outputPath": "/remux/Disc.mkv",
		}),
	}

	draft, err := runner.BuildExecutionDraft(req)
	if err != nil {
		t.Fatalf("BuildExecutionDraft returned error: %v", err)
	}
	if draft.MakeMKV.TitleID != 3 || draft.MakeMKV.PlaylistName != "00801.MPLS" {
		t.Fatalf("expected MakeMKV cache metadata to be preserved, got %+v", draft.MakeMKV)
	}
	if len(draft.Audio) != 1 || draft.Audio[0].SourceIndex != 0 {
		t.Fatalf("expected audio sourceIndex to be preserved, got %+v", draft.Audio)
	}
	if len(draft.Subtitles) != 1 || draft.Subtitles[0].SourceIndex != 1 {
		t.Fatalf("expected subtitle sourceIndex to be preserved, got %+v", draft.Subtitles)
	}
	if len(draft.MakeMKV.Audio) != 1 || draft.MakeMKV.Audio[0].SourceIndex != 0 {
		t.Fatalf("expected MakeMKV audio cache to preserve sourceIndex, got %+v", draft.MakeMKV.Audio)
	}
	if len(draft.MakeMKV.Subtitles) != 1 || draft.MakeMKV.Subtitles[0].SourceIndex != 1 {
		t.Fatalf("expected MakeMKV subtitle cache to preserve sourceIndex, got %+v", draft.MakeMKV.Subtitles)
	}
}

func TestBuildExecutionDraftPreservesIntermediateMKVSourcePath(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", "/remux/Disc.mkv"),
	}

	draft, err := runner.BuildExecutionDraft(req)
	if err != nil {
		t.Fatalf("BuildExecutionDraft returned error: %v", err)
	}
	if draft.SourcePath != "/tmp/intermediate.mkv" {
		t.Fatalf("expected intermediate mkv source path to be preserved, got %q", draft.SourcePath)
	}
}

func TestBuildExecutionDraftRequiresMakeMKVCacheForBDMVSource(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc", "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"title":        "Disc",
				"playlistName": "00801.MPLS",
				"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English", "language": "eng", "selected": true}},
				"subtitles":    []any{map[string]any{"id": "S1", "sourceIndex": 1, "name": "English", "language": "eng", "selected": true}},
			},
			"outputPath": "/remux/Disc.mkv",
		}),
	}

	_, err := runner.BuildExecutionDraft(req)
	if err == nil || !strings.Contains(err.Error(), "makemkv cache") {
		t.Fatalf("expected missing makemkv cache error, got %v", err)
	}
}

func TestBuildExecutionDraftRejectsMismatchedMakeMKVPlaylist(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc", "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"title":        "Disc",
				"playlistName": "00801.MPLS",
				"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English", "language": "eng", "selected": true}},
				"makemkv": map[string]any{
					"playlistName": "00001.MPLS",
					"titleId":      3,
					"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English", "language": "eng", "selected": true}},
				},
			},
			"outputPath": "/remux/Disc.mkv",
		}),
	}

	_, err := runner.BuildExecutionDraft(req)
	if err == nil || !strings.Contains(err.Error(), "makemkv cache playlist") {
		t.Fatalf("expected mismatched playlist error, got %v", err)
	}
}

func TestJobRunnerCommandPreviewUsesTemporaryOutputPath(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", "/remux/Disc.mkv"),
	}

	preview, err := runner.CommandPreview(req)
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if !strings.Contains(preview, "/remux/Disc.mkv.tmp") {
		t.Fatalf("expected preview to use temporary output path, got %q", preview)
	}
	if strings.Contains(preview, "\n  --output /remux/Disc.mkv\n") {
		t.Fatalf("expected preview not to use final output path directly, got %q", preview)
	}
}

func TestJobRunnerCommandPreviewForIntermediateMKVDoesNotRunDirectGuiserver(t *testing.T) {
	runner := NewJobRunner(&stubRunner{})
	runner.runMakeMKVDirect = func(context.Context, Draft, string, func(string), func(int)) (guiserver.ApplyResult, error) {
		t.Fatal("expected CommandPreview not to invoke runMakeMKVDirect")
		return guiserver.ApplyResult{}, nil
	}
	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   "/remux/Disc.mkv",
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", "/remux/Disc.mkv"),
	}

	preview, err := runner.CommandPreview(req)
	if err != nil {
		t.Fatalf("CommandPreview returned error: %v", err)
	}
	if !strings.HasPrefix(preview, "mkvmerge\n") {
		t.Fatalf("expected mkvmerge preview, got %q", preview)
	}
}

func TestJobRunnerExecuteRenamesTemporaryOutputAfterSuccessfulRun(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			if draft.OutputPath != tempPath {
				t.Fatalf("expected runner output path %q, got %q", tempPath, draft.OutputPath)
			}
			if err := os.WriteFile(draft.OutputPath, []byte("muxed"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			if onOutput != nil {
				onOutput("Progress: 100%")
			}
			return "Progress: 100%", nil
		},
	})

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	_, _, err := runner.Execute(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if _, err := os.Stat(finalPath); err != nil {
		t.Fatalf("expected final output to exist: %v", err)
	}
	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary output to be removed, got %v", err)
	}
}

func TestJobRunnerExecuteRemovesTemporaryOutputAfterFailure(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			if err := os.WriteFile(draft.OutputPath, []byte("partial"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			return "", errors.New("runner exploded")
		},
	})

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	_, _, err := runner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "runner exploded") {
		t.Fatalf("expected runner error, got %v", err)
	}
	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary output to be removed, got %v", err)
	}
	if _, err := os.Stat(finalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected final output not to exist, got %v", err)
	}
}

func TestJobRunnerExecuteRemovesStaleTemporaryOutputBeforeRun(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	if err := os.WriteFile(tempPath, []byte("stale"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			content, err := os.ReadFile(draft.OutputPath)
			if err == nil && string(content) == "stale" {
				t.Fatalf("expected stale temporary output to be removed before run")
			}
			if err := os.WriteFile(draft.OutputPath, []byte("fresh"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			return "", nil
		},
	})

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	_, _, err := runner.Execute(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(content) != "fresh" {
		t.Fatalf("expected final output to contain fresh data, got %q", string(content))
	}
}

func TestJobRunnerExecuteRemovesTemporaryOutputWhenFinalizeRenameFails(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			if err := os.WriteFile(draft.OutputPath, []byte("muxed"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			return "", nil
		},
	})
	runner.renameOutput = func(_, _ string) error {
		return errors.New("rename failed")
	}

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	_, _, err := runner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "rename failed") {
		t.Fatalf("expected rename failure, got %v", err)
	}
	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary output to be removed, got %v", err)
	}
}

func TestJobRunnerExecuteLogsSecondPassDiagnosticsOnSuccess(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			if err := os.WriteFile(draft.OutputPath, []byte("muxed"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			if onOutput != nil {
				onOutput("Progress: 100%")
			}
			return "Progress: 100%", nil
		},
	})

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	var taskLog bytes.Buffer
	_, _, err := runner.Execute(context.Background(), req, func(chunk string) {
		taskLog.WriteString(chunk)
		taskLog.WriteString("\n")
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}

	logs := taskLog.String()
	if !strings.Contains(logs, "mkvmerge stage start") {
		t.Fatalf("expected logs to include mkvmerge start diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "mkvmerge stage completed") {
		t.Fatalf("expected logs to include mkvmerge completion diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "finalize output start") {
		t.Fatalf("expected logs to include finalize start diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "finalize output completed") {
		t.Fatalf("expected logs to include finalize completion diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, tempPath) || !strings.Contains(logs, finalPath) {
		t.Fatalf("expected logs to mention temp and final output paths, got %q", logs)
	}
}

func TestJobRunnerExecuteLogsSecondPassDiagnosticsOnFailure(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Disc.mkv")
	tempPath := finalPath + ".tmp"

	runner := NewJobRunner(fileWritingRunner{
		run: func(_ context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
			_ = args
			if err := os.WriteFile(draft.OutputPath, []byte("partial"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			return "", errors.New("runner exploded")
		},
	})

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON:  validIntermediatePayloadJSON("Disc", "/tmp/intermediate.mkv", "00801.MPLS", finalPath),
	}

	var taskLog bytes.Buffer
	_, _, err := runner.Execute(context.Background(), req, func(chunk string) {
		taskLog.WriteString(chunk)
		taskLog.WriteString("\n")
	})
	if err == nil || !strings.Contains(err.Error(), "runner exploded") {
		t.Fatalf("expected runner error, got %v", err)
	}

	logs := taskLog.String()
	if !strings.Contains(logs, "mkvmerge stage start") {
		t.Fatalf("expected logs to include mkvmerge start diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "mkvmerge stage failed") {
		t.Fatalf("expected logs to include mkvmerge failure diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "cleanup temporary output after mkvmerge error") {
		t.Fatalf("expected logs to include temp output cleanup diagnostics, got %q", logs)
	}
	if !strings.Contains(logs, "cleanup temporary output finished") {
		t.Fatalf("expected logs to include temp output cleanup completion, got %q", logs)
	}
	if !strings.Contains(logs, tempPath) {
		t.Fatalf("expected logs to mention temp output path, got %q", logs)
	}
}

func TestBuildDirectExportSpecPreservesSliceOrderAndValidatesSourceIndex(t *testing.T) {
	title := guiserver.Title{
		Index:          1,
		Handle:         0x1001,
		SourceFileName: "00801.mpls",
		Tracks: []guiserver.Track{
			{Index: 0, Handle: 0x2000, Type: "Video"},
			{Index: 1, Handle: 0x2001, Type: "Audio", CodecID: "A_TRUEHD", LangCode: "eng"},
			{Index: 2, Handle: 0x2002, Type: "Audio", CodecID: "A_AC3", StreamFlags: guiserver.StreamFlagCoreAudio | guiserver.StreamFlagDerivedStream},
			{Index: 3, Handle: 0x2003, Type: "Audio", CodecID: "A_DTS", LangCode: "chi"},
			{Index: 4, Handle: 0x2004, Type: "Subtitles", LangCode: "eng"},
			{Index: 5, Handle: 0x2005, Type: "Subtitles", LangCode: "chi", StreamFlags: guiserver.StreamFlagForcedSubtitles | guiserver.StreamFlagDerivedStream},
			{Index: 6, Handle: 0x2006, Type: "Subtitles", LangCode: "chi"},
		},
	}

	draft := Draft{
		Playlist:   "00801.MPLS",
		OutputPath: filepath.Join("/remux", "Movie.mkv"),
		Video:      VideoTrack{Name: "HEVC Main"},
		Audio: []AudioTrack{
			{ID: "A2", SourceIndex: 1, Name: "Chinese DTS", Language: "zh-Hans", Default: true, Selected: true},
			{ID: "A1", SourceIndex: 0, Name: "English Atmos", Language: "eng", Default: false, Selected: true},
		},
		Subtitles: []SubtitleTrack{
			{ID: "S1", SourceIndex: 0, Name: "English PGS", Language: "eng", Selected: false},
			{ID: "S2", SourceIndex: 1, Name: "Chinese PGS", Language: "chi", Default: true, Forced: true, Selected: true},
		},
	}

	spec, err := buildDirectExportSpec(draft, title, 1)
	if err != nil {
		t.Fatalf("buildDirectExportSpec returned error: %v", err)
	}
	if spec.OutputFileName != "Movie.mkv" {
		t.Fatalf("expected OutputFileName Movie.mkv, got %q", spec.OutputFileName)
	}
	if spec.VideoName == nil || *spec.VideoName != "HEVC Main" {
		t.Fatalf("expected VideoName HEVC Main, got %v", spec.VideoName)
	}
	if len(spec.Tracks) != 3 {
		t.Fatalf("expected 3 selected tracks, got %d", len(spec.Tracks))
	}
	// Audio order must preserve draft.Audio slice order (track 3 before track 1).
	if spec.Tracks[0].Handle != 0x2003 || *spec.Tracks[0].TrackIndex != 3 || !spec.Tracks[0].Default {
		t.Fatalf("unexpected first track spec: %+v", spec.Tracks[0])
	}
	if spec.Tracks[1].Handle != 0x2001 || *spec.Tracks[1].TrackIndex != 1 || spec.Tracks[1].Default {
		t.Fatalf("unexpected second track spec: %+v", spec.Tracks[1])
	}
	// Unselected subtitle SourceIndex=0 skipped; SourceIndex=1 maps to track index 6 (skipping hidden forced track 5).
	if spec.Tracks[2].Handle != 0x2006 || *spec.Tracks[2].TrackIndex != 6 || !spec.Tracks[2].Default || !spec.Tracks[2].Forced {
		t.Fatalf("unexpected subtitle track spec: %+v", spec.Tracks[2])
	}

	// Out-of-range audio sourceIndex must fail cleanly.
	badAudioDraft := draft
	badAudioDraft.Audio = []AudioTrack{{SourceIndex: 2, Selected: true}}
	if _, err := buildDirectExportSpec(badAudioDraft, title, 1); err == nil || !strings.Contains(err.Error(), "audio sourceIndex 2") {
		t.Fatalf("expected out-of-range audio sourceIndex error, got %v", err)
	}

	// Out-of-range subtitle sourceIndex must fail cleanly.
	badSubDraft := draft
	badSubDraft.Subtitles = []SubtitleTrack{{SourceIndex: -1, Selected: true}}
	if _, err := buildDirectExportSpec(badSubDraft, title, 1); err == nil || !strings.Contains(err.Error(), "subtitle sourceIndex -1") {
		t.Fatalf("expected out-of-range subtitle sourceIndex error, got %v", err)
	}
}

func TestResolveDirectTargetTitleFallsBackToTitleIDWhenPlaylistEmpty(t *testing.T) {
	coll := guiserver.TitleCollection{
		Titles: []guiserver.Title{
			{Index: 0, Handle: 0x100, SourceFileName: "00001.mpls"},
			{Index: 4, Handle: 0x200, SourceFileName: "00801.mpls"},
		},
	}

	title, idx, err := resolveDirectTargetTitle(coll, Draft{
		Playlist: "",
		MakeMKV:  MakeMKVTitleCache{TitleID: 4},
	})
	if err != nil {
		t.Fatalf("resolveDirectTargetTitle returned error: %v", err)
	}
	if title.Handle != 0x200 || idx != 1 {
		t.Fatalf("unexpected fallback title (%+v, idx=%d)", title, idx)
	}
}

func TestBuildPropEditSpecMapsChineseAndFallbacks(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }

	spec := buildPropEditSpec(guiserver.ApplyResult{
		VideoNameFallback: strPtr("HEVC Main"),
		Tracks: []guiserver.TrackApplyResult{
			{Selector: "a1", NeedsPropEditChinese: true, LangFallback: strPtr("chi")},
			{Selector: "a2", NeedsPropEditChinese: false}, // no-op track omitted
			{Selector: "s1", NeedsPropEditChinese: false, LangFallback: strPtr("jpn"), NameFallback: strPtr("Japanese"), DefaultFallback: boolPtr(true), ForcedFallback: boolPtr(false)},
		},
	})

	if spec.VideoName == nil || *spec.VideoName != "HEVC Main" {
		t.Fatalf("expected VideoName HEVC Main, got %v", spec.VideoName)
	}
	if len(spec.Tracks) != 2 {
		t.Fatalf("expected 2 track patches, got %+v", spec.Tracks)
	}
	if spec.Tracks[0].Selector != "a1" || spec.Tracks[0].Language != "zh-Hans" {
		t.Fatalf("unexpected first track patch: %+v", spec.Tracks[0])
	}
	if spec.Tracks[1].Selector != "s1" || spec.Tracks[1].Language != "jpn" || *spec.Tracks[1].Name != "Japanese" || !*spec.Tracks[1].Default || *spec.Tracks[1].Forced {
		t.Fatalf("unexpected second track patch: %+v", spec.Tracks[1])
	}
}

func TestJobRunnerExecuteDirectCreatesHiddenWorkDirInOutputParentAndCleansUpOnSuccess(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "nested", "Disc.mkv")

	var observedWorkDir string
	jobRunner := NewJobRunner(nil)
	jobRunner.tempDir = func() string {
		t.Fatal("did not expect /remux_tmp tempDir to be consulted for direct BDMV/ISO execution")
		return "/remux_tmp"
	}
	jobRunner.runMakeMKVDirect = func(_ context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		observedWorkDir = workDir
		if filepath.Dir(workDir) != filepath.Dir(finalPath) {
			t.Fatalf("expected workDir %q inside output parent %q", workDir, filepath.Dir(finalPath))
		}
		if !strings.HasPrefix(filepath.Base(workDir), ".makemkv-work-") {
			t.Fatalf("expected hidden workDir prefix .makemkv-work-, got %q", filepath.Base(workDir))
		}
		if err := os.WriteFile(filepath.Join(workDir, filepath.Base(draft.OutputPath)), []byte("direct-mkv"), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		return guiserver.ApplyResult{}, nil
	}
	jobRunner.runPropEdit = func(context.Context, string, PropEditSpec, func(string)) error {
		return nil
	}

	req := StartRequest{
		SourceName:   "Disc",
		OutputName:   "Disc.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc/BDMV", "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 4, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": finalPath,
		}),
	}

	var logs bytes.Buffer
	_, _, err := jobRunner.Execute(context.Background(), req, func(chunk string) {
		logs.WriteString(chunk)
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	data, err := os.ReadFile(finalPath)
	if err != nil || string(data) != "direct-mkv" {
		t.Fatalf("expected finalized mkv content, got (%q, %v)", string(data), err)
	}
	if _, err := os.Stat(observedWorkDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected workDir %q to be removed after success, got %v", observedWorkDir, err)
	}
	if !strings.Contains(logs.String(), "cleanup intermediate artifacts after success") {
		t.Fatalf("expected cleanup after success diagnostic, got %q", logs.String())
	}
}

func TestJobRunnerExecuteDirectCleansWorkDirOnAllFailureModes(t *testing.T) {
	for _, tc := range []struct {
		name         string
		writeMKV     bool
		directErr    error
		propEditErr  error
		renameErr    error
		wantErrMatch string
	}{
		{name: "guiserver error", directErr: errors.New("guiserver exploded"), wantErrMatch: "guiserver exploded"},
		{name: "missing intermediate mkv", writeMKV: false, wantErrMatch: "intermediate mkv not found"},
		{name: "propedit error", writeMKV: true, propEditErr: errors.New("propedit exploded"), wantErrMatch: "propedit exploded"},
		{name: "rename error", writeMKV: true, renameErr: errors.New("rename exploded"), wantErrMatch: "rename exploded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outputRoot := t.TempDir()
			finalPath := filepath.Join(outputRoot, "Disc.mkv")
			var observedWorkDir string

			jobRunner := NewJobRunner(nil)
			jobRunner.runMakeMKVDirect = func(_ context.Context, _ Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
				observedWorkDir = workDir
				if tc.writeMKV {
					if err := os.WriteFile(filepath.Join(workDir, "Disc.mkv"), []byte("partial"), 0o644); err != nil {
						t.Fatalf("WriteFile failed: %v", err)
					}
				} else {
					_ = os.WriteFile(filepath.Join(workDir, "makemkv.log"), []byte("no mkv"), 0o644)
				}
				return guiserver.ApplyResult{}, tc.directErr
			}
			jobRunner.runPropEdit = func(context.Context, string, PropEditSpec, func(string)) error {
				return tc.propEditErr
			}
			if tc.renameErr != nil {
				jobRunner.renameOutput = func(_, _ string) error {
					return tc.renameErr
				}
			}

			req := StartRequest{
				SourceName:   "Disc",
				OutputName:   "Disc.mkv",
				OutputPath:   finalPath,
				PlaylistName: "00801.MPLS",
				PayloadJSON: marshalPayload(t, map[string]any{
					"source": map[string]any{"name": "Disc", "path": "/bd_input/Disc.iso", "type": "iso"},
					"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
					"draft": map[string]any{
						"playlistName": "00801.MPLS",
						"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
						"audio":        []any{},
						"subtitles":    []any{},
						"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 4, "audio": []any{}, "subtitles": []any{}},
					},
					"outputPath": finalPath,
				}),
			}

			var logs bytes.Buffer
			_, _, err := jobRunner.Execute(context.Background(), req, func(chunk string) {
				logs.WriteString(chunk)
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErrMatch) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErrMatch, err)
			}
			if _, statErr := os.Stat(observedWorkDir); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected workDir %q to be removed on failure, got %v", observedWorkDir, statErr)
			}
			if _, statErr := os.Stat(finalPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected finalPath %q not to exist, got %v", finalPath, statErr)
			}
			if !strings.Contains(logs.String(), "cleanup intermediate artifacts after error") {
				t.Fatalf("expected error cleanup diagnostic, got %q", logs.String())
			}
		})
	}
}

func TestJobRunnerExecuteSubprocessGuiserverAndPropEditBDMVSuccess(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	root := t.TempDir()
	bdmvDir := filepath.Join(root, "input", "MovieDisc", "BDMV")
	entryPath := filepath.Join(bdmvDir, "INDEX.BDM")
	if err := os.MkdirAll(filepath.Join(bdmvDir, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(entryPath, []byte("bdmv"), 0o644); err != nil {
		t.Fatalf("WriteFile entry failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bdmvDir, "PLAYLIST", "00801.mpls"), []byte("mpls"), 0o644); err != nil {
		t.Fatalf("WriteFile mpls failed: %v", err)
	}

	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll binDir failed: %v", err)
	}
	propEditBinName := defaultMKVPropEditBinary
	if runtime.GOOS == "windows" {
		propEditBinName += ".exe"
	}
	copyTestBinary(t, exePath, filepath.Join(binDir, propEditBinName))

	traceFile := filepath.Join(root, "guiserver-trace.json")
	propEditArgsFile := filepath.Join(root, "propedit-args.json")
	outputDir := filepath.Join(root, "output")
	finalPath := filepath.Join(outputDir, "Movie.mkv")

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER", "1")
	t.Setenv("JOBRUNNER_GUISERVER_EXPECT_HOME", "/config")
	t.Setenv("JOBRUNNER_GUISERVER_TRACE_FILE", traceFile)
	t.Setenv("JOBRUNNER_GUISERVER_WRITABLE_VIDEO_NAME", "0")
	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "success")
	t.Setenv("PROPEDIT_HELPER_ARGS_FILE", propEditArgsFile)

	originalPath := makemkvconBinaryPath
	makemkvconBinaryPath = exePath
	defer func() {
		makemkvconBinaryPath = originalPath
	}()

	expireDate := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
	var dateMu sync.Mutex
	var dateChanges []time.Time

	jobRunner := NewJobRunner(nil)
	jobRunner.makeMKVDateOverride = makemkv.NewCommandDateOverride(&expireDate).
		WithNow(func() time.Time { return time.Date(2026, 4, 12, 10, 20, 30, 0, time.UTC) }).
		WithSince(func(time.Time) time.Duration { return time.Second }).
		WithAfter(func(time.Duration) <-chan time.Time { return make(chan time.Time) }).
		WithSetSystemDate(func(_ context.Context, target time.Time) error {
			dateMu.Lock()
			dateChanges = append(dateChanges, target)
			dateMu.Unlock()
			return nil
		})

	var progressMu sync.Mutex
	var progressEvents []int
	jobRunner.onProgress = func(p int) {
		progressMu.Lock()
		progressEvents = append(progressEvents, p)
		progressMu.Unlock()
	}

	req := StartRequest{
		SourceName:   "MovieDisc",
		OutputName:   "Movie.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "MovieDisc", "path": bdmvDir, "type": "bdmv"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio": []any{
					map[string]any{"id": "A2", "sourceIndex": 1, "name": "国语配音", "language": "zh-Hans", "default": true, "selected": true},
					map[string]any{"id": "A1", "sourceIndex": 0, "name": "English Atmos", "language": "eng", "default": false, "selected": true},
				},
				"subtitles": []any{
					map[string]any{"id": "S1", "sourceIndex": 0, "name": "English PGS", "language": "eng", "selected": false},
					map[string]any{"id": "S2", "sourceIndex": 1, "name": "简体中文", "language": "chi", "default": true, "forced": true, "selected": true},
				},
				"makemkv": map[string]any{"playlistName": "00801.MPLS", "titleId": 1, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": finalPath,
		}),
	}

	var logs bytes.Buffer
	_, streamed, err := jobRunner.Execute(context.Background(), req, func(chunk string) {
		logs.WriteString(chunk)
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v\nlogs:\n%s", err, logs.String())
	}
	if !streamed {
		t.Fatal("expected streamed=true when onOutput callback is provided")
	}

	// Verify final MKV exists and hidden work dir was cleaned up.
	gotData, err := os.ReadFile(finalPath)
	if err != nil || string(gotData) != "guiserver-mkv-data" {
		t.Fatalf("expected final MKV content, got (%q, %v)", string(gotData), err)
	}
	outputEntries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatalf("ReadDir(outputDir) failed: %v", err)
	}
	if len(outputEntries) != 1 || outputEntries[0].Name() != "Movie.mkv" {
		t.Fatalf("expected only Movie.mkv in outputDir (hidden workDir cleaned up), got %v", describeDirEntries(outputDir))
	}

	// Verify DateOverride rolled back before guiserver startup and restored on Close.
	dateMu.Lock()
	if len(dateChanges) != 2 {
		t.Fatalf("expected 2 date changes (rollback + restore), got %d", len(dateChanges))
	}
	dateMu.Unlock()

	// Verify progress only recorded saving-phase updates (25, 50, 100), ignoring OpenFile's 100%.
	progressMu.Lock()
	gotProgress := slices.Clone(progressEvents)
	progressMu.Unlock()
	if !slices.Equal(gotProgress, []int{25, 50, 100}) {
		t.Fatalf("expected saving progress [25 50 100], got %v", gotProgress)
	}

	// Verify logs contain both guiserver OnLog and mkvpropedit output.
	logText := logs.String()
	if !strings.Contains(logText, "Saving 1 titles into directory") || !strings.Contains(logText, "The changes are written to the file.") {
		t.Fatalf("expected guiserver and mkvpropedit output in logs, got %q", logText)
	}

	// Verify guiserver RPC trace.
	rawTrace, err := os.ReadFile(traceFile)
	if err != nil {
		t.Fatalf("ReadFile(traceFile) failed: %v", err)
	}
	var trace guiserverTrace
	if err := json.Unmarshal(rawTrace, &trace); err != nil {
		t.Fatalf("Unmarshal trace failed: %v", err)
	}
	if trace.ExpertMode != 1 || trace.SelectedProfile != "MKV Maker Direct" || !trace.SignalExitSeen {
		t.Fatalf("unexpected guiserver session trace: %+v", trace)
	}
	if trace.OpenFilePath != entryPath || trace.OpenFileFlags != 0 {
		t.Fatalf("expected raw OpenFilePath %q (flags=0), got (%q, %d)", entryPath, trace.OpenFilePath, trace.OpenFileFlags)
	}
	if !strings.HasPrefix(filepath.Base(trace.OutputFolder), ".makemkv-work-") || filepath.Dir(trace.OutputFolder) != outputDir {
		t.Fatalf("unexpected OutputFolder %q", trace.OutputFolder)
	}

	// Verify strict RPC ordering: SetUiItemState -> OrderWeight/Name/LangCode -> AttrMkvFlags -> OutputFileName,
	// and verify cleared MkvFlags uses Mode=0 (SetUiInfoModeEmpty) and hidden/unselected tracks are disabled.
	sawMetadataWrite := false
	sawMkvFlagsWrite := false
	sawClearedEngFlags := false
	sawDisabledCore := false
	sawDisabledForced := false
	sawDisabledUnselectedSub := false
	for _, call := range trace.Calls {
		switch call.Cmd {
		case guiserver.CmdCallSetUiItemState:
			if sawMetadataWrite || sawMkvFlagsWrite {
				t.Fatalf("SetUiItemState called after SetUiItemInfo in trace: %+v", trace.Calls)
			}
			if call.Handle == 0x2002 && call.State == guiserver.UiItemStateSynced {
				sawDisabledCore = true
			}
			if call.Handle == 0x2005 && call.State == guiserver.UiItemStateSynced {
				sawDisabledForced = true
			}
			if call.Handle == 0x2004 && call.State == guiserver.UiItemStateSynced {
				sawDisabledUnselectedSub = true
			}
		case guiserver.CmdCallSetUiItemInfo:
			if call.Attr == guiserver.AttrMkvFlags {
				sawMkvFlagsWrite = true
				if call.Handle == 0x2001 && call.Mode == guiserver.SetUiInfoModeEmpty && call.Data == "" {
					sawClearedEngFlags = true
				}
			} else if call.Attr == guiserver.AttrOrderWeight || call.Attr == guiserver.AttrName || call.Attr == guiserver.AttrLangCode {
				if sawMkvFlagsWrite {
					t.Fatalf("metadata write attr=%d happened after AttrMkvFlags in trace: %+v", call.Attr, trace.Calls)
				}
				sawMetadataWrite = true
			}
		}
	}
	if !sawDisabledCore || !sawDisabledForced || !sawDisabledUnselectedSub || !sawClearedEngFlags {
		t.Fatalf("missing expected track state/flag checks: core=%t forced=%t unselectedSub=%t clearedEngFlags=%t",
			sawDisabledCore, sawDisabledForced, sawDisabledUnselectedSub, sawClearedEngFlags)
	}

	// Verify mkvpropedit args received zh-Hans for a1 & s1 plus VideoName fallback.
	rawPropArgs, err := os.ReadFile(propEditArgsFile)
	if err != nil {
		t.Fatalf("ReadFile(propEditArgsFile) failed: %v", err)
	}
	var propArgs []string
	if err := json.Unmarshal(rawPropArgs, &propArgs); err != nil {
		t.Fatalf("Unmarshal propArgs failed: %v", err)
	}
	wantPropArgs := []string{
		filepath.Join(trace.OutputFolder, "Movie.mkv"),
		"--edit", "track:v1", "--set", "name=Main Video",
		"--edit", "track:a1", "--set", "language=zh-Hans",
		"--edit", "track:s1", "--set", "language=zh-Hans",
	}
	if !slices.Equal(propArgs, wantPropArgs) {
		t.Fatalf("mkvpropedit args = %#v, want %#v", propArgs, wantPropArgs)
	}
}

func TestJobRunnerExecuteSubprocessGuiserverSkipsPropEditWhenNoChineseOrFallbacks(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	root := t.TempDir()
	isoPath := filepath.Join(root, "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	propEditBinName := defaultMKVPropEditBinary
	if runtime.GOOS == "windows" {
		propEditBinName += ".exe"
	}
	copyTestBinary(t, exePath, filepath.Join(binDir, propEditBinName))

	propEditArgsFile := filepath.Join(root, "propedit-should-not-exist.json")
	finalPath := filepath.Join(root, "output", "Movie.mkv")

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER", "1")
	t.Setenv("JOBRUNNER_GUISERVER_WRITABLE_VIDEO_NAME", "1")
	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_ARGS_FILE", propEditArgsFile)

	originalPath := makemkvconBinaryPath
	makemkvconBinaryPath = exePath
	defer func() {
		makemkvconBinaryPath = originalPath
	}()

	jobRunner := NewJobRunner(nil)
	req := StartRequest{
		SourceName:   "Movie",
		OutputName:   "Movie.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Movie", "path": isoPath, "type": "iso"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio": []any{
					map[string]any{"id": "A1", "sourceIndex": 0, "name": "English Atmos", "language": "eng", "default": true, "selected": true},
				},
				"subtitles": []any{
					map[string]any{"id": "S1", "sourceIndex": 0, "name": "English PGS", "language": "eng", "selected": true},
				},
				"makemkv": map[string]any{"playlistName": "00801.MPLS", "titleId": 1, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": finalPath,
		}),
	}

	if _, _, err := jobRunner.Execute(context.Background(), req, nil); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if _, err := os.Stat(propEditArgsFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected mkvpropedit not to be invoked when no patches needed, stat err=%v", err)
	}
	if _, err := os.Stat(finalPath); err != nil {
		t.Fatalf("expected finalPath to exist, got %v", err)
	}
}

func TestJobRunnerExecuteSubprocessGuiserverProfileFallbackAndWarning(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	for _, tc := range []struct {
		name            string
		profiles        string
		wantSelected    string
		wantWarningText string
	}{
		{
			name:         "falls back to Keep All But No Core",
			profiles:     "Default,Keep All But No Core",
			wantSelected: "Keep All But No Core",
		},
		{
			name:            "warns and continues when neither profile exists",
			profiles:        "Default",
			wantSelected:    "",
			wantWarningText: "warning: could not select MakeMKV profile",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			isoPath := filepath.Join(root, "Movie.iso")
			if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			traceFile := filepath.Join(root, "trace.json")
			finalPath := filepath.Join(root, "out", "Movie.mkv")

			t.Setenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER", "1")
			t.Setenv("JOBRUNNER_GUISERVER_PROFILES", tc.profiles)
			t.Setenv("JOBRUNNER_GUISERVER_TRACE_FILE", traceFile)

			originalPath := makemkvconBinaryPath
			makemkvconBinaryPath = exePath
			defer func() {
				makemkvconBinaryPath = originalPath
			}()

			jobRunner := NewJobRunner(nil)
			req := StartRequest{
				SourceName:   "Movie",
				OutputName:   "Movie.mkv",
				OutputPath:   finalPath,
				PlaylistName: "00801.MPLS",
				PayloadJSON: marshalPayload(t, map[string]any{
					"source": map[string]any{"name": "Movie", "path": isoPath, "type": "iso"},
					"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
					"draft": map[string]any{
						"playlistName": "00801.MPLS",
						"video":        map[string]any{"name": "", "codec": "HEVC", "resolution": "2160p"},
						"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English", "language": "eng", "selected": true}},
						"subtitles":    []any{},
						"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 1, "audio": []any{}, "subtitles": []any{}},
					},
					"outputPath": finalPath,
				}),
			}

			var logs bytes.Buffer
			if _, _, err := jobRunner.Execute(context.Background(), req, func(chunk string) {
				logs.WriteString(chunk)
			}); err != nil {
				t.Fatalf("Execute returned error: %v", err)
			}

			rawTrace, err := os.ReadFile(traceFile)
			if err != nil {
				t.Fatalf("ReadFile(traceFile) failed: %v", err)
			}
			var trace guiserverTrace
			if err := json.Unmarshal(rawTrace, &trace); err != nil {
				t.Fatalf("Unmarshal trace failed: %v", err)
			}
			if trace.SelectedProfile != tc.wantSelected {
				t.Fatalf("SelectedProfile = %q, want %q", trace.SelectedProfile, tc.wantSelected)
			}
			if tc.wantWarningText != "" && !strings.Contains(logs.String(), tc.wantWarningText) {
				t.Fatalf("expected warning %q in logs, got %q", tc.wantWarningText, logs.String())
			}
		})
	}
}

func TestJobRunnerExecuteSubprocessGuiserverISOCleansUpOnPropEditFailure(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	root := t.TempDir()
	isoPath := filepath.Join(root, "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	propEditBinName := defaultMKVPropEditBinary
	if runtime.GOOS == "windows" {
		propEditBinName += ".exe"
	}
	copyTestBinary(t, exePath, filepath.Join(binDir, propEditBinName))

	outputDir := filepath.Join(root, "output")
	finalPath := filepath.Join(outputDir, "Movie.mkv")

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER", "1")
	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "fail")

	originalPath := makemkvconBinaryPath
	makemkvconBinaryPath = exePath
	defer func() {
		makemkvconBinaryPath = originalPath
	}()

	jobRunner := NewJobRunner(nil)
	req := StartRequest{
		SourceName:   "Movie",
		OutputName:   "Movie.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Movie", "path": isoPath, "type": "iso"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{map[string]any{"id": "A2", "sourceIndex": 1, "name": "国语", "language": "chi", "selected": true}},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 1, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": finalPath,
		}),
	}

	_, _, err = jobRunner.Execute(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "mkvpropedit failed") {
		t.Fatalf("expected mkvpropedit failure error, got %v", err)
	}
	if _, statErr := os.Stat(finalPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected finalPath not to exist after failure, got %v", statErr)
	}
	entries, readErr := os.ReadDir(outputDir)
	if readErr != nil {
		t.Fatalf("ReadDir(outputDir) failed: %v", readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("expected outputDir to have no leftover hidden workDir, got %v", describeDirEntries(outputDir))
	}
}

func TestJobRunnerSkipsDateOverrideWhenExpireDateIsNil(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	root := t.TempDir()
	isoPath := filepath.Join(root, "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	finalPath := filepath.Join(root, "out", "Movie.mkv")

	t.Setenv("GO_WANT_JOBRUNNER_GUISERVER_HELPER", "1")

	originalPath := makemkvconBinaryPath
	makemkvconBinaryPath = exePath
	defer func() {
		makemkvconBinaryPath = originalPath
	}()

	nowCalled := false
	setDateCalled := false
	jobRunner := NewJobRunner(nil)
	jobRunner.makeMKVDateOverride = makemkv.NewCommandDateOverride(nil).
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

	req := StartRequest{
		SourceName:   "Movie",
		OutputName:   "Movie.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00801.MPLS",
		PayloadJSON: marshalPayload(t, map[string]any{
			"source": map[string]any{"name": "Movie", "path": isoPath, "type": "iso"},
			"bdinfo": map[string]any{"playlistName": "00801.MPLS"},
			"draft": map[string]any{
				"playlistName": "00801.MPLS",
				"video":        map[string]any{"name": "", "codec": "HEVC", "resolution": "2160p"},
				"audio":        []any{map[string]any{"id": "A1", "sourceIndex": 0, "name": "English", "language": "eng", "selected": true}},
				"subtitles":    []any{},
				"makemkv":      map[string]any{"playlistName": "00801.MPLS", "titleId": 1, "audio": []any{}, "subtitles": []any{}},
			},
			"outputPath": finalPath,
		}),
	}

	if _, _, err := jobRunner.Execute(context.Background(), req, nil); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if nowCalled {
		t.Fatal("did not expect date comparison when expireDate is nil")
	}
	if setDateCalled {
		t.Fatal("did not expect system date adjustment when expireDate is nil")
	}
}

func TestNormalizeRunnerErrorPreservesBinaryName(t *testing.T) {
	if got := normalizeRunnerError(errors.New("plain error")); got != "plain error" {
		t.Fatalf("expected plain error unchanged, got %q", got)
	}
}

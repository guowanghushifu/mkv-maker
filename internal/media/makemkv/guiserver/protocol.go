package guiserver

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

// Protocol limits and timing constants matching MakeMKV 2.1.0 guiserver A0001+std.
const (
	ABIVersion          = "A0001"
	MaxArgs             = 32
	MaxStrBufSize       = 65008
	MaxWriteStr         = 65000
	SemTimeout          = 29 * time.Second
	DefaultIdleInterval = 90 * time.Millisecond

	// MinScratchSize is the minimum RecvCmd scratch buffer capacity (4B header + 32*4B args + 65008B strbuf).
	MinScratchSize = 4 + MaxArgs*4 + MaxStrBufSize
	// DefaultScratchSize allocates >= 66 KiB for RecvCmd pipe reads.
	DefaultScratchSize = 66 * 1024
)

// Shared-memory/control flags and miscellaneous protocol constants.
const (
	ShmemFlagStart uint32 = 0x01000000
	ShmemFlagExit  uint32 = 0x02000000
	ShmemFlagNoMem uint32 = 0x04000000

	MaxCdromDevices             uint32 = 16
	ProgressMaxValue                   = 65536
	ProgressMaxLayoutItems             = 10
	AppLocMax                   uint32 = 7000
	ProgressCurrentSourceName   uint32 = 65280
	ProgressAppSaveMkvFreeSpace uint32 = 5033

	NotifyUpdateLayoutFlagNoTime uint32 = 1
	OpenFlagManualMode           uint32 = 1
	BackupFlagDecryptVideo       uint32 = 1
	UpdateDrivesFlagNoScan       uint32 = 1
	UpdateDrivesFlagNoSingle     uint32 = 2

	UiItemStateEnabled  uint32 = 1
	UiItemStateExpanded uint32 = 2
	UiItemStateSynced   uint32 = 0x80

	SetUiInfoModeEmpty  uint32 = 0
	SetUiInfoModeSet    uint32 = 1
	SetUiInfoModeRevert uint32 = 2

	UpdateHintItem              uint32 = 1
	UpdateHintTree              uint32 = 2
	UpdateHintItemAndChildren   uint32 = 3
	UpdateHintItemAndTitleFlags uint32 = 4

	DialogDvdManualTitle   uint32 = 6220
	DialogSingleDriveTitle uint32 = 6226
)

// AP_CMD command identifiers (52 commands).
const (
	CmdNop                            uint8 = 0
	CmdReturn                         uint8 = 1
	CmdClientDone                     uint8 = 2
	CmdCallSignalExit                 uint8 = 3
	CmdCallOnIdle                     uint8 = 4
	CmdCallCancelAllJobs              uint8 = 5
	CmdCallSetOutputFolder            uint8 = 16
	CmdCallUpdateAvailableDrives      uint8 = 17
	CmdCallOpenFile                   uint8 = 18
	CmdCallOpenCdDisk                 uint8 = 19
	CmdCallOpenTitleCollection        uint8 = 20
	CmdCallCloseDisk                  uint8 = 21
	CmdCallEjectDisk                  uint8 = 22
	CmdCallSaveAllSelectedTitlesToMkv uint8 = 23
	CmdCallGetUiItemState             uint8 = 24
	CmdCallSetUiItemState             uint8 = 25
	CmdCallGetUiItemInfo              uint8 = 26
	CmdCallGetSettingInt              uint8 = 27
	CmdCallGetSettingString           uint8 = 28
	CmdCallSetSettingInt              uint8 = 29
	CmdCallSetSettingString           uint8 = 30
	CmdCallSaveSettings               uint8 = 31
	CmdCallAppGetString               uint8 = 32
	CmdCallBackupDisc                 uint8 = 33
	CmdCallGetInterfaceLanguageData   uint8 = 34
	CmdCallSetUiItemInfo              uint8 = 35
	CmdCallSetProfile                 uint8 = 36
	CmdCallInitMMBD                   uint8 = 37
	CmdCallOpenMMBD                   uint8 = 38
	CmdCallDiscInfoMMBD               uint8 = 39
	CmdCallDecryptUnitMMBD            uint8 = 40
	CmdCallSetExternAppFlags          uint8 = 41
	CmdCallManageState                uint8 = 42
	CmdCallAppSetString               uint8 = 43
	CmdBackEnterJobMode               uint8 = 192
	CmdBackLeaveJobMode               uint8 = 193
	CmdBackUpdateDrive                uint8 = 194
	CmdBackUpdateCurrentBar           uint8 = 195
	CmdBackUpdateTotalBar             uint8 = 196
	CmdBackUpdateLayout               uint8 = 197
	CmdBackSetTotalName               uint8 = 198
	CmdBackUpdateCurrentInfo          uint8 = 199
	CmdBackReportUiMessage            uint8 = 200
	CmdBackExit                       uint8 = 201
	CmdBackSetTitleCollInfo           uint8 = 202
	CmdBackSetTitleInfo               uint8 = 203
	CmdBackSetTrackInfo               uint8 = 204
	CmdBackSetChapterInfo             uint8 = 205
	CmdBackReportUiDialog             uint8 = 206
	CmdBackFatalCommError             uint8 = 224
	CmdBackOutOfMem                   uint8 = 225
	CmdUnknown                        uint8 = 239
)

// AP_ItemAttributeId UI item attribute identifiers (52 constants, 0..51).
const (
	AttrUnknown                      uint32 = 0
	AttrType                         uint32 = 1
	AttrName                         uint32 = 2
	AttrLangCode                     uint32 = 3
	AttrLangName                     uint32 = 4
	AttrCodecId                      uint32 = 5
	AttrCodecShort                   uint32 = 6
	AttrCodecLong                    uint32 = 7
	AttrChapterCount                 uint32 = 8
	AttrDuration                     uint32 = 9
	AttrDiskSize                     uint32 = 10
	AttrDiskSizeBytes                uint32 = 11
	AttrStreamTypeExtension          uint32 = 12
	AttrBitrate                      uint32 = 13
	AttrAudioChannelsCount           uint32 = 14
	AttrAngleInfo                    uint32 = 15
	AttrSourceFileName               uint32 = 16
	AttrAudioSampleRate              uint32 = 17
	AttrAudioSampleSize              uint32 = 18
	AttrVideoSize                    uint32 = 19
	AttrVideoAspectRatio             uint32 = 20
	AttrVideoFrameRate               uint32 = 21
	AttrStreamFlags                  uint32 = 22
	AttrDateTime                     uint32 = 23
	AttrOriginalTitleId              uint32 = 24
	AttrSegmentsCount                uint32 = 25
	AttrSegmentsMap                  uint32 = 26
	AttrOutputFileName               uint32 = 27
	AttrMetadataLanguageCode         uint32 = 28
	AttrMetadataLanguageName         uint32 = 29
	AttrTreeInfo                     uint32 = 30
	AttrPanelTitle                   uint32 = 31
	AttrVolumeName                   uint32 = 32
	AttrOrderWeight                  uint32 = 33
	AttrOutputFormat                 uint32 = 34
	AttrOutputFormatDescription      uint32 = 35
	AttrSeamlessInfo                 uint32 = 36
	AttrPanelText                    uint32 = 37
	AttrMkvFlags                     uint32 = 38
	AttrMkvFlagsText                 uint32 = 39
	AttrAudioChannelLayoutName       uint32 = 40
	AttrOutputCodecShort             uint32 = 41
	AttrOutputConversionType         uint32 = 42
	AttrOutputAudioSampleRate        uint32 = 43
	AttrOutputAudioSampleSize        uint32 = 44
	AttrOutputAudioChannelsCount     uint32 = 45
	AttrOutputAudioChannelLayoutName uint32 = 46
	AttrOutputAudioChannelLayout     uint32 = 47
	AttrOutputAudioMixDescription    uint32 = 48
	AttrComment                      uint32 = 49
	AttrOffsetSequenceId             uint32 = 50
	AttrMaxValue                     uint32 = 51
)

// AP_AVStreamFlag_* bitmask constants (10 flags).
const (
	StreamFlagDirectorsComments          uint64 = 1
	StreamFlagAlternateDirectorsComments uint64 = 2
	StreamFlagForVisuallyImpaired        uint64 = 4
	StreamFlagCoreAudio                  uint64 = 256
	StreamFlagSecondaryAudio             uint64 = 512
	StreamFlagHasCoreAudio               uint64 = 1024
	StreamFlagDerivedStream              uint64 = 2048
	StreamFlagForcedSubtitles            uint64 = 4096
	StreamFlagProfileSecondaryStream     uint64 = 16384
	StreamFlagOffsetSequenceIdPresent    uint64 = 32768
	StreamFlagDolbyVision                uint64 = 65536
)

// ApSettingId setting slot identifiers (44 constants, 0..43).
const (
	SettingUnknown                   uint32 = 0
	SettingDvdMinimumTitleLength     uint32 = 1
	SettingDvdTestMTL                uint32 = 2
	SettingDvdSPRemoveMethod         uint32 = 3
	SettingAppDataDir                uint32 = 4
	SettingAppKey                    uint32 = 5
	SettingAppKeyHash                uint32 = 6
	SettingIoErrorRetryCount         uint32 = 7
	SettingIoIgnoreReadErrors        uint32 = 8
	SettingIoRBufSizeMB              uint32 = 9
	SettingIoTIPSServer              uint32 = 10
	SettingAppExpertMode             uint32 = 11
	SettingIoDarwinK2Workaround      uint32 = 12
	SettingFsForceIsoForUDF102       uint32 = 13
	SettingAppDestinationType        uint32 = 14
	SettingAppDestinationDir         uint32 = 15
	SettingAppShowDebug              uint32 = 16
	SettingAppDebugKey               uint32 = 17
	SettingAppPreferredLanguage      uint32 = 18
	SettingAppBackupDecrypted        uint32 = 19
	SettingAppInterfaceLanguage      uint32 = 20
	SettingAppUpdateEnable           uint32 = 21
	SettingAppUpdateLastCheck        uint32 = 22
	SettingIoSingleDrive             uint32 = 23
	SettingAppShowAVSyncMessages     uint32 = 24
	SettingBdplusDumpAlways          uint32 = 25
	SettingAppAutoSubmitEnabled      uint32 = 26
	SettingDeprecatedBindIp          uint32 = 27
	SettingDeprecatedBindPort        uint32 = 28
	SettingScreenGeometry            uint32 = 29
	SettingScreenState               uint32 = 30
	SettingAppDefaultProfileName     uint32 = 31
	SettingAppDefaultSelectionString uint32 = 32
	SettingAppJava                   uint32 = 33
	SettingAppCcextractor            uint32 = 34
	SettingAppSiteInfoString         uint32 = 35
	SettingPathOpenFile              uint32 = 36
	SettingPathDestDir               uint32 = 37
	SettingPathBackupDirMRU          uint32 = 38
	SettingPathDestDirMRU            uint32 = 39
	SettingAppDefaultOutputFileName  uint32 = 40
	SettingSdfStop                   uint32 = 41
	SettingAppProxy                  uint32 = 42
	SettingMaxValue                  uint32 = 43
)

// AP_vastr_* runtime string identifiers (27 constants, 0..26).
const (
	VastrName                   uint32 = 0
	VastrVersion                uint32 = 1
	VastrPlatform               uint32 = 2
	VastrBuild                  uint32 = 3
	VastrKeyType                uint32 = 4
	VastrKeyFeatures            uint32 = 5
	VastrKeyExpiration          uint32 = 6
	VastrEvalState              uint32 = 7
	VastrProgExpiration         uint32 = 8
	VastrLatestVersion          uint32 = 9
	VastrRestartRequired        uint32 = 10
	VastrExpertMode             uint32 = 11
	VastrProfileCount           uint32 = 12
	VastrProgExpired            uint32 = 13
	VastrOutputFolderName       uint32 = 14
	VastrOutputBaseName         uint32 = 15
	VastrCurrentProfile         uint32 = 16
	VastrOpenFileFilter         uint32 = 17
	VastrWebSiteURL             uint32 = 18
	VastrOpenDVDFileFilter      uint32 = 19
	VastrDefaultSelectionString uint32 = 20
	VastrDefaultOutputFileName  uint32 = 21
	VastrExternalAppItem        uint32 = 22
	VastrInterfaceLanguage      uint32 = 23
	VastrProfileString          uint32 = 24
	VastrKeyString              uint32 = 25
	VastrDlgMsgStr              uint32 = 26
)

// AP_UIMSG_* UI message flags, responses, and lookup base (14 constants).
const (
	UIMsgBoxMask     uint32 = 3854
	UIMsgBoxOK       uint32 = 260
	UIMsgBoxError    uint32 = 516
	UIMsgBoxWarning  uint32 = 1028
	UIMsgBoxYesNo    uint32 = 776
	UIMsgBoxYesNoErr uint32 = 1288
	UIMsgBoxYesNoReg uint32 = 1544
	UIMsgYes         uint32 = 0
	UIMsgNo          uint32 = 1
	UIMsgDebug       uint32 = 32
	UIMsgHidden      uint32 = 64
	UIMsgEvent       uint32 = 128
	UIMsgHaveURL     uint32 = 131072
	UIMsgVItemBase   uint32 = 5200
)

// AP_DriveState and AP_DiskFsFlags constants.
const (
	DriveStateEmptyClosed uint32 = 0
	DriveStateEmptyOpen   uint32 = 1
	DriveStateInserted    uint32 = 2
	DriveStateLoading     uint32 = 3
	DriveStateNoDrive     uint32 = 256
	DriveStateUnmounting  uint32 = 257

	DiskFsFlagDvdFilesPresent    uint32 = 1
	DiskFsFlagHdvdFilesPresent   uint32 = 2
	DiskFsFlagBlurayFilesPresent uint32 = 4
	DiskFsFlagAacsFilesPresent   uint32 = 8
	DiskFsFlagBdsvmFilesPresent  uint32 = 16
)

// DialogEntry represents one decoded entry from an apBackReportUiDialog payload.
type DialogEntry struct {
	Code uint32
	Text string
}

// PackCmdHeader packs cmd, argCount, and dataSize into a MakeMKV 32-bit command header.
func PackCmdHeader(cmd uint8, argCount uint8, dataSize uint16) uint32 {
	return (uint32(cmd) << 24) | (uint32(argCount) << 16) | uint32(dataSize)
}

// UnpackCmdHeader extracts cmd, argCount, and dataSize from a MakeMKV 32-bit command header.
func UnpackCmdHeader(hdr uint32) (cmd uint8, argCount uint8, dataSize uint16) {
	return uint8(hdr >> 24), uint8(hdr >> 16), uint16(hdr & 0xffff)
}

// EncodeHandle splits a 64-bit UI item handle into little-endian (low, high) uint32 words.
func EncodeHandle(handle uint64) (lo, hi uint32) {
	return uint32(handle & 0xffffffff), uint32(handle >> 32)
}

// DecodeHandle reconstructs a 64-bit UI item handle from (low, high) uint32 words.
func DecodeHandle(lo, hi uint32) uint64 {
	return uint64(lo) | (uint64(hi) << 32)
}

// EncodeCStr encodes a Go string as UTF-8 bytes terminated by a single NUL byte.
func EncodeCStr(s string) []byte {
	buf := make([]byte, len(s)+1)
	copy(buf, s)
	return buf
}

// DecodeCStr decodes a NUL-terminated UTF-8 byte slice into a Go string.
func DecodeCStr(data []byte) string {
	if idx := bytes.IndexByte(data, 0); idx >= 0 {
		return string(data[:idx])
	}
	return string(data)
}

// SendCmd writes a single MakeMKV CPipeTransport frame to w.
// When args and data are both empty and cmd < 16, it emits the 1-byte compressed frame (0xf0 | cmd).
func SendCmd(w io.Writer, cmd uint8, args []uint32, data []byte) error {
	if len(args) > MaxArgs {
		return fmt.Errorf("too many args: %d > %d", len(args), MaxArgs)
	}
	if len(data) > MaxStrBufSize {
		return fmt.Errorf("payload too large: %d > %d", len(data), MaxStrBufSize)
	}

	if len(args) == 0 && len(data) == 0 && cmd < 16 {
		return writeFull(w, []byte{0xf0 | cmd})
	}

	hdrBytes := (1 + len(args)) * 4
	buf := make([]byte, hdrBytes+len(data))
	hdr := PackCmdHeader(cmd, uint8(len(args)), uint16(len(data)))
	binary.LittleEndian.PutUint32(buf[0:4], hdr)
	for i, arg := range args {
		binary.LittleEndian.PutUint32(buf[4+i*4:8+i*4], arg)
	}
	if len(data) > 0 {
		copy(buf[hdrBytes:], data)
	}
	return writeFull(w, buf)
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// RecvCmd reads one MakeMKV CPipeTransport frame from r into scratch.
// Callers must pass a scratch buffer of at least MinScratchSize bytes (DefaultScratchSize recommended).
func RecvCmd(r io.Reader, scratch []byte) (cmd uint8, args []uint32, data []byte, err error) {
	if len(scratch) < MinScratchSize {
		return 0, nil, nil, fmt.Errorf("scratch buffer too small: %d < %d", len(scratch), MinScratchSize)
	}

	have := 0
	zeroReads := 0
	for have < 4 {
		n, rerr := r.Read(scratch[have:])
		if n > 0 {
			zeroReads = 0
			have += n
			// Compressed 1-byte frame (0xf0..0xff): must return immediately without reading more bytes.
			if have == 1 && scratch[0] >= 0xf0 {
				return scratch[0] - 0xf0, nil, nil, nil
			}
		} else if rerr == nil {
			zeroReads++
			if zeroReads >= 100 {
				return 0, nil, nil, io.ErrNoProgress
			}
		}
		if rerr != nil {
			if have >= 4 && errors.Is(rerr, io.EOF) {
				break
			}
			return 0, nil, nil, rerr
		}
	}

	hdr := binary.LittleEndian.Uint32(scratch[0:4])
	cmd, argCount, dataSize := UnpackCmdHeader(hdr)
	if int(argCount) > MaxArgs || int(dataSize) > MaxStrBufSize {
		return 0, nil, nil, fmt.Errorf("invalid frame header: cmd=%d args=%d size=%d", cmd, argCount, dataSize)
	}

	hdrBytes := (1 + int(argCount)) * 4
	allSize := hdrBytes + int(dataSize)
	if allSize > len(scratch) {
		return 0, nil, nil, fmt.Errorf("frame exceeds scratch buffer: %d > %d", allSize, len(scratch))
	}

	for have < allSize {
		n, rerr := r.Read(scratch[have:allSize])
		if n > 0 {
			zeroReads = 0
			have += n
		} else if rerr == nil {
			zeroReads++
			if zeroReads >= 100 {
				return 0, nil, nil, io.ErrNoProgress
			}
		}
		if rerr != nil {
			if have >= allSize && errors.Is(rerr, io.EOF) {
				break
			}
			return 0, nil, nil, rerr
		}
	}

	if have != allSize {
		return 0, nil, nil, fmt.Errorf("unexpected frame length: got %d expected %d", have, allSize)
	}

	if argCount > 0 {
		args = make([]uint32, argCount)
		for i := 0; i < int(argCount); i++ {
			args[i] = binary.LittleEndian.Uint32(scratch[4+i*4 : 8+i*4])
		}
	}
	if dataSize > 0 {
		data = make([]byte, dataSize)
		copy(data, scratch[hdrBytes:allSize])
	}
	return cmd, args, data, nil
}

// ParseReportUiDialog parses count big-endian length-prefixed entries from an apBackReportUiDialog payload.
func ParseReportUiDialog(count uint32, data []byte) ([]DialogEntry, error) {
	if count > MaxArgs {
		return nil, fmt.Errorf("dialog entry count %d exceeds MaxArgs (%d)", count, MaxArgs)
	}
	entries := make([]DialogEntry, 0, count)
	pos := 0
	for i := uint32(0); i < count; i++ {
		if pos+2 > len(data) {
			return nil, fmt.Errorf("dialog entry %d header truncated at offset %d", i, pos)
		}
		u16 := binary.BigEndian.Uint16(data[pos : pos+2])
		pos += 2
		if u16&0x8000 == 0 {
			length := int(u16)
			if pos+length > len(data) {
				return nil, fmt.Errorf("dialog entry %d text truncated: need %d bytes at %d, have %d", i, length, pos, len(data))
			}
			entries = append(entries, DialogEntry{
				Text: DecodeCStr(data[pos : pos+length]),
			})
			pos += length
		} else {
			if pos+2 > len(data) {
				return nil, fmt.Errorf("dialog entry %d code truncated at offset %d", i, pos)
			}
			low := binary.BigEndian.Uint16(data[pos : pos+2])
			pos += 2
			code := ((uint32(u16) & 0x7fff) << 16) | uint32(low)
			entries = append(entries, DialogEntry{
				Code: code,
			})
		}
	}
	return entries, nil
}

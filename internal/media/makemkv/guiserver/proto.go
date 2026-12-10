// Package guiserver drives `makemkvcon guiserver A0001+std` the same way the
// official MakeMKV GUI does: a long-lived child process talking a half-duplex
// binary RPC over stdin/stdout. Protocol constants mirror the public-domain
// headers makemkvgui/inc/lgpl/aproxy.h and apdefs.h (makemkv-oss).
// See docs/makemkv-guiserver-protocol.md for the full specification.
package guiserver

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// ABIVersion is AP_ABI_VER; the server prints it before the transport info.
const ABIVersion = "A0001"

// Command codes (AP_CMD).
const (
	cmdNop          = 0
	cmdReturn       = 1
	cmdClientDone   = 2
	cmdSignalExit   = 3
	cmdOnIdle       = 4
	cmdCancelAllJob = 5

	cmdSetOutputFolder            = 16
	cmdOpenFile                   = 18
	cmdSaveAllSelectedTitlesToMkv = 23
	cmdGetUiItemState             = 24
	cmdSetUiItemState             = 25
	cmdGetUiItemInfo              = 26
	cmdSetSettingInt              = 29
	cmdAppGetString               = 32
	cmdGetInterfaceLanguageData   = 34
	cmdSetUiItemInfo              = 35
	cmdSetProfile                 = 36

	backEnterJobMode     = 192
	backLeaveJobMode     = 193
	backUpdateDrive      = 194
	backUpdateCurrentBar = 195
	backUpdateTotalBar   = 196
	backUpdateLayout     = 197
	backSetTotalName     = 198
	backUpdateCurrentInf = 199
	backReportUiMessage  = 200
	backExit             = 201
	backSetTitleCollInfo = 202
	backSetTitleInfo     = 203
	backSetTrackInfo     = 204
	backSetChapterInfo   = 205
	backReportUiDialog   = 206
	backFatalCommError   = 224
	backOutOfMem         = 225
)

// Item attribute ids (AP_ItemAttributeId). The robot output of `makemkvcon info`
// uses the same numbering for TINFO/SINFO.
const (
	AttrType               = 1
	AttrName               = 2
	AttrLangCode           = 3
	AttrLangName           = 4
	AttrCodecID            = 5
	AttrCodecShort         = 6
	AttrCodecLong          = 7
	AttrAudioChannelsCount = 14
	AttrSourceFileName     = 16
	AttrStreamFlags        = 22
	AttrOutputFileName     = 27
	AttrTreeInfo           = 30
	AttrOrderWeight        = 33
	AttrMkvFlags           = 38
	AttrMkvFlagsText       = 39
	AttrAudioChannelLayout = 40
)

// String codes returned for AttrType.
const (
	TypeCodeVideo     = 6201
	TypeCodeAudio     = 6202
	TypeCodeSubtitles = 6203
)

// Setting ids (ApSettingId) and app string ids (AP_vastr_*).
const (
	SettingExpertMode = 11

	AppStrVersion           = 1
	AppStrKeyType           = 4
	AppStrKeyExpiration     = 6
	AppStrProgExpiration    = 8
	AppStrRestartRequired   = 10
	AppStrExpertMode        = 11
	AppStrProfileCount      = 12
	AppStrProgExpired       = 13
	AppStrCurrentProfile    = 16
	AppStrInterfaceLanguage = 23
	AppStrProfileString     = 24
)

// UI message flags (AP_UIMSG_*).
const (
	uiMsgBoxMask    = 3854
	uiMsgBoxOK      = 260
	uiMsgBoxError   = 516
	uiMsgBoxWarning = 1028
	uiMsgYes        = 0
	uiMsgNo         = 1
	uiMsgHidden     = 64
)

// ProgressMax is AP_Progress_MaxValue.
const ProgressMax = 65536

const (
	maxArgs       = 32
	maxStrBufSize = 65008
	// recvBufSize holds the largest legal frame: header + 32 args + strbuf.
	recvBufSize = (1+maxArgs)*4 + maxStrBufSize
)

type frame struct {
	cmd  uint8
	args []uint32
	data []byte
}

func packHeader(cmd uint8, argCount int, dataSize int) uint32 {
	return uint32(cmd)<<24 | uint32(argCount)<<16 | uint32(dataSize)&0xffff
}

// writeFrame encodes one frame exactly like CPipeTransport::SendCmd: commands
// below 16 without args and payload collapse into the single byte 0xf0|cmd.
func writeFrame(w io.Writer, f frame) error {
	if len(f.args) > maxArgs {
		return fmt.Errorf("guiserver: too many args: %d", len(f.args))
	}
	if len(f.data) > maxStrBufSize {
		return fmt.Errorf("guiserver: payload too large: %d", len(f.data))
	}
	if len(f.args) == 0 && len(f.data) == 0 && f.cmd < 16 {
		_, err := w.Write([]byte{0xf0 | f.cmd})
		return err
	}
	buf := make([]byte, (1+len(f.args))*4+len(f.data))
	binary.LittleEndian.PutUint32(buf, packHeader(f.cmd, len(f.args), len(f.data)))
	for i, v := range f.args {
		binary.LittleEndian.PutUint32(buf[4+i*4:], v)
	}
	copy(buf[(1+len(f.args))*4:], f.data)
	_, err := w.Write(buf)
	return err
}

// readFrame decodes one frame like CPipeTransport::RecvCmd. It must not use
// io.ReadFull for the header: a compressed frame is a single byte and the
// server sends nothing else until we answer.
func readFrame(r io.Reader, buf []byte) (frame, error) {
	have := 0
	for have < 4 {
		n, err := r.Read(buf[have:])
		have += n
		if have == 1 && buf[0] >= 0xf0 {
			return frame{cmd: buf[0] - 0xf0}, nil
		}
		if have >= 4 {
			break
		}
		if err != nil {
			return frame{}, unexpectedEOF(err)
		}
	}

	hdr := binary.LittleEndian.Uint32(buf)
	f := frame{cmd: uint8(hdr >> 24)}
	argCount := int(hdr>>16) & 0xff
	dataSize := int(hdr & 0xffff)
	if argCount > maxArgs || dataSize > maxStrBufSize {
		return frame{}, fmt.Errorf("guiserver: invalid frame header cmd=%d args=%d size=%d", f.cmd, argCount, dataSize)
	}
	hdrSize := (1 + argCount) * 4
	total := hdrSize + dataSize
	for have < total {
		n, err := r.Read(buf[have:total])
		have += n
		if have >= total {
			break
		}
		if err != nil {
			return frame{}, unexpectedEOF(err)
		}
	}
	if have != total {
		return frame{}, fmt.Errorf("guiserver: frame size mismatch: have %d want %d", have, total)
	}

	if argCount > 0 {
		f.args = make([]uint32, argCount)
		for i := range f.args {
			f.args[i] = binary.LittleEndian.Uint32(buf[4+i*4:])
		}
	}
	if dataSize > 0 {
		f.data = append([]byte(nil), buf[hdrSize:total]...)
	}
	return f, nil
}

func unexpectedEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

func splitHandle(h uint64) (uint32, uint32) {
	return uint32(h), uint32(h >> 32)
}

func joinHandle(lo, hi uint32) uint64 {
	return uint64(lo) | uint64(hi)<<32
}

// cString encodes a UTF-8 string with the trailing NUL the server expects.
func cString(s string) []byte {
	return append([]byte(s), 0)
}

// fromCString drops everything from the first NUL on.
func fromCString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

func arg(args []uint32, i int) uint32 {
	if i < len(args) {
		return args[i]
	}
	return 0
}

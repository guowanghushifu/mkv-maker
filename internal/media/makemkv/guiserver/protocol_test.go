package guiserver

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func TestProtocolConstantsAndPackUnpack(t *testing.T) {
	if ABIVersion != "A0001" {
		t.Fatalf("ABIVersion = %q, want A0001", ABIVersion)
	}
	if MaxArgs != 32 || MaxStrBufSize != 65008 || MaxWriteStr != 65000 {
		t.Fatalf("unexpected limits: MaxArgs=%d MaxStrBufSize=%d MaxWriteStr=%d", MaxArgs, MaxStrBufSize, MaxWriteStr)
	}
	if SemTimeout != 29*time.Second || DefaultIdleInterval != 90*time.Millisecond {
		t.Fatalf("unexpected timeouts: SemTimeout=%s DefaultIdleInterval=%s", SemTimeout, DefaultIdleInterval)
	}
	if DefaultScratchSize < 66*1024 {
		t.Fatalf("DefaultScratchSize=%d must be >= 66KB", DefaultScratchSize)
	}

	hdr := PackCmdHeader(CmdBackReportUiMessage, 4, 1234)
	cmd, argCount, dataSize := UnpackCmdHeader(hdr)
	if cmd != CmdBackReportUiMessage || argCount != 4 || dataSize != 1234 {
		t.Fatalf("UnpackCmdHeader got (%d,%d,%d), want (%d,4,1234)", cmd, argCount, dataSize, CmdBackReportUiMessage)
	}

	const wantHandle uint64 = 0x0123456789abcdef
	lo, hi := EncodeHandle(wantHandle)
	if lo != 0x89abcdef || hi != 0x01234567 {
		t.Fatalf("EncodeHandle got (%#x,%#x)", lo, hi)
	}
	if got := DecodeHandle(lo, hi); got != wantHandle {
		t.Fatalf("DecodeHandle got %#x, want %#x", got, wantHandle)
	}
}

func TestEncodeDecodeCStr(t *testing.T) {
	encoded := EncodeCStr("简体中文UTF-8")
	if len(encoded) == 0 || encoded[len(encoded)-1] != 0 {
		t.Fatalf("expected NUL-terminated bytes, got %v", encoded)
	}
	if got := DecodeCStr(encoded); got != "简体中文UTF-8" {
		t.Fatalf("DecodeCStr got %q", got)
	}
	if got := DecodeCStr([]byte("abc\x00ignored")); got != "abc" {
		t.Fatalf("DecodeCStr embedded NUL got %q", got)
	}
	if got := DecodeCStr(EncodeCStr("")); got != "" {
		t.Fatalf("DecodeCStr empty got %q", got)
	}
}

func TestSendRecvCompressedOneByteFrames(t *testing.T) {
	compressedCmds := []uint8{
		CmdNop,
		CmdReturn,
		CmdClientDone,
		CmdCallSignalExit,
		CmdCallOnIdle,
		CmdCallCancelAllJobs,
	}

	for _, cmd := range compressedCmds {
		var buf bytes.Buffer
		if err := SendCmd(&buf, cmd, nil, nil); err != nil {
			t.Fatalf("SendCmd(%d) error: %v", cmd, err)
		}
		if buf.Len() != 1 || buf.Bytes()[0] != (0xf0|cmd) {
			t.Fatalf("SendCmd(%d) wire = %x, want %x", cmd, buf.Bytes(), 0xf0|cmd)
		}

		// Use io.Pipe so RecvCmd would deadlock if it ever attempted io.ReadFull(..., 4).
		pr, pw := io.Pipe()
		go func(c uint8) {
			defer pw.Close()
			_ = SendCmd(pw, c, nil, nil)
		}(cmd)

		scratch := make([]byte, DefaultScratchSize)
		gotCmd, gotArgs, gotData, err := RecvCmd(pr, scratch)
		if err != nil {
			t.Fatalf("RecvCmd(%d) error: %v", cmd, err)
		}
		if gotCmd != cmd || len(gotArgs) != 0 || len(gotData) != 0 {
			t.Fatalf("RecvCmd(%d) = (%d, %v, %v)", cmd, gotCmd, gotArgs, gotData)
		}
	}
}

func TestSendRecvStandardAndChunkedFrames(t *testing.T) {
	// Commands >= 16 with 0 args and 0 data must NOT use 1-byte compression.
	var wire bytes.Buffer
	if err := SendCmd(&wire, CmdCallSaveAllSelectedTitlesToMkv, nil, nil); err != nil {
		t.Fatalf("SendCmd(SaveAll) error: %v", err)
	}
	if wire.Len() != 4 {
		t.Fatalf("expected 4-byte frame for cmd>=16, got %d bytes", wire.Len())
	}

	// Standard frame with args and payload read via a chunked reader.
	wire.Reset()
	wantArgs := []uint32{0x11223344, 0x55667788, 38}
	wantData := EncodeCStr("测试轨道名称")
	if err := SendCmd(&wire, CmdCallSetUiItemInfo, wantArgs, wantData); err != nil {
		t.Fatalf("SendCmd error: %v", err)
	}

	chunked := &chunkedReader{data: wire.Bytes(), chunkSizes: []int{2, 2, 5, 100}}
	scratch := make([]byte, DefaultScratchSize)
	gotCmd, gotArgs, gotData, err := RecvCmd(chunked, scratch)
	if err != nil {
		t.Fatalf("RecvCmd chunked error: %v", err)
	}
	if gotCmd != CmdCallSetUiItemInfo {
		t.Fatalf("gotCmd=%d want=%d", gotCmd, CmdCallSetUiItemInfo)
	}
	if len(gotArgs) != len(wantArgs) {
		t.Fatalf("gotArgs=%v want=%v", gotArgs, wantArgs)
	}
	for i := range wantArgs {
		if gotArgs[i] != wantArgs[i] {
			t.Fatalf("arg[%d]=%#x want=%#x", i, gotArgs[i], wantArgs[i])
		}
	}
	if !bytes.Equal(gotData, wantData) {
		t.Fatalf("gotData=%x want=%x", gotData, wantData)
	}
}

func TestSendRecvValidationErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := SendCmd(&buf, CmdCallOpenFile, make([]uint32, MaxArgs+1), nil); err == nil {
		t.Fatal("expected error for too many args")
	}
	if err := SendCmd(&buf, CmdCallOpenFile, nil, make([]byte, MaxStrBufSize+1)); err == nil {
		t.Fatal("expected error for oversized payload")
	}
	if _, _, _, err := RecvCmd(&buf, make([]byte, 1024)); err == nil {
		t.Fatal("expected error for undersized scratch buffer")
	}

	// Corrupt header with argCount > MaxArgs.
	bad := make([]byte, 4)
	binary.LittleEndian.PutUint32(bad, PackCmdHeader(CmdCallOpenFile, MaxArgs+1, 0))
	if _, _, _, err := RecvCmd(bytes.NewReader(bad), make([]byte, DefaultScratchSize)); err == nil {
		t.Fatal("expected error for invalid arg count in header")
	}
}

func TestParseReportUiDialogBigEndianEntries(t *testing.T) {
	var payload bytes.Buffer

	// Entry 0: text "Select Drive" + NUL
	textBytes := EncodeCStr("Select Drive")
	_ = binary.Write(&payload, binary.BigEndian, uint16(len(textBytes)))
	payload.Write(textBytes)

	// Entry 1: code 6226 (high bit set: 0x80000000 | 6226)
	_ = binary.Write(&payload, binary.BigEndian, uint16(0x8000))
	_ = binary.Write(&payload, binary.BigEndian, uint16(6226))

	// Entry 2: 20-bit code 0x00123456 (0x8012, 0x3456)
	_ = binary.Write(&payload, binary.BigEndian, uint16(0x8012))
	_ = binary.Write(&payload, binary.BigEndian, uint16(0x3456))

	entries, err := ParseReportUiDialog(3, payload.Bytes())
	if err != nil {
		t.Fatalf("ParseReportUiDialog error: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].Code != 0 || entries[0].Text != "Select Drive" {
		t.Fatalf("entry[0] = %+v", entries[0])
	}
	if entries[1].Code != 6226 || entries[1].Text != "" {
		t.Fatalf("entry[1] = %+v", entries[1])
	}
	if entries[2].Code != 0x00123456 || entries[2].Text != "" {
		t.Fatalf("entry[2] = %+v", entries[2])
	}

	if _, err := ParseReportUiDialog(4, payload.Bytes()); err == nil {
		t.Fatal("expected error on truncated dialog payload")
	}
	if _, err := ParseReportUiDialog(MaxArgs+1, payload.Bytes()); err == nil {
		t.Fatal("expected error when count > MaxArgs")
	}
}

type chunkedReader struct {
	data       []byte
	offset     int
	chunkSizes []int
	step       int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	limit := len(p)
	if r.step < len(r.chunkSizes) {
		if r.chunkSizes[r.step] < limit {
			limit = r.chunkSizes[r.step]
		}
		r.step++
	}
	rem := len(r.data) - r.offset
	if rem < limit {
		limit = rem
	}
	copy(p[:limit], r.data[r.offset:r.offset+limit])
	r.offset += limit
	return limit, nil
}

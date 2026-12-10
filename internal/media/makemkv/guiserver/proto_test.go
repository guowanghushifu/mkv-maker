package guiserver

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"
)

// chunkReader returns the queued chunks one Read at a time, like a pipe that
// receives a frame in several writes.
type chunkReader struct{ chunks [][]byte }

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[0])
	c.chunks[0] = c.chunks[0][n:]
	if len(c.chunks[0]) == 0 {
		c.chunks = c.chunks[1:]
	}
	return n, nil
}

func TestWriteFrameCompressesSmallCommands(t *testing.T) {
	var buf bytes.Buffer
	for _, cmd := range []uint8{cmdNop, cmdReturn, cmdClientDone, cmdOnIdle, cmdCancelAllJob} {
		buf.Reset()
		if err := writeFrame(&buf, frame{cmd: cmd}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), []byte{0xf0 | cmd}) {
			t.Fatalf("cmd %d: got % x", cmd, buf.Bytes())
		}
	}
	// cmd >= 16 is never compressed, even without args.
	buf.Reset()
	if err := writeFrame(&buf, frame{cmd: cmdSaveAllSelectedTitlesToMkv}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), []byte{0, 0, 0, cmdSaveAllSelectedTitlesToMkv}) {
		t.Fatalf("got % x", buf.Bytes())
	}
}

func TestWriteFrameLayout(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFrame(&buf, frame{cmd: cmdOpenFile, args: []uint32{7}, data: cString("ab")}); err != nil {
		t.Fatal(err)
	}
	want := []byte{3, 0, 1, cmdOpenFile, 7, 0, 0, 0, 'a', 'b', 0}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("got % x want % x", buf.Bytes(), want)
	}
}

func TestReadFrameCompressedByteDoesNotWaitForMore(t *testing.T) {
	// A blocking reader after the first byte would deadlock io.ReadFull(4).
	r, w := io.Pipe()
	go func() { _, _ = w.Write([]byte{0xf1}) }()
	done := make(chan frame, 1)
	go func() {
		f, err := readFrame(r, make([]byte, recvBufSize))
		if err != nil {
			t.Error(err)
		}
		done <- f
	}()
	select {
	case f := <-done:
		if f.cmd != cmdReturn || f.args != nil || f.data != nil {
			t.Fatalf("got %+v", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("readFrame blocked on a compressed frame")
	}
}

func TestReadFrameReassemblesFragmentedFrame(t *testing.T) {
	var whole bytes.Buffer
	payload := bytes.Repeat([]byte("x"), 5000)
	if err := writeFrame(&whole, frame{cmd: backReportUiMessage, args: []uint32{1, 2, 3, 4}, data: payload}); err != nil {
		t.Fatal(err)
	}
	b := whole.Bytes()
	r := &chunkReader{chunks: [][]byte{b[:2], b[2:9], b[9:100], b[100:]}}
	f, err := readFrame(r, make([]byte, recvBufSize))
	if err != nil {
		t.Fatal(err)
	}
	if f.cmd != backReportUiMessage || len(f.args) != 4 || f.args[3] != 4 || !bytes.Equal(f.data, payload) {
		t.Fatalf("unexpected frame cmd=%d args=%v len=%d", f.cmd, f.args, len(f.data))
	}
}

func TestReadFrameReportsTruncation(t *testing.T) {
	var whole bytes.Buffer
	_ = writeFrame(&whole, frame{cmd: cmdOpenFile, args: []uint32{1, 2}})
	r := &chunkReader{chunks: [][]byte{whole.Bytes()[:6]}}
	if _, err := readFrame(r, make([]byte, recvBufSize)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
}

func TestHandleSplitJoin(t *testing.T) {
	h := uint64(0x1122334455667788)
	lo, hi := splitHandle(h)
	if lo != 0x55667788 || hi != 0x11223344 || joinHandle(lo, hi) != h {
		t.Fatalf("lo=%x hi=%x", lo, hi)
	}
}

func TestHandshakeSkipsToSyncByteAndAcks(t *testing.T) {
	in := bytes.NewReader([]byte("A0001:std$\x01\x02\xaa"))
	var out bytes.Buffer
	if err := handshake(in, &out, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), []byte{0xbb}) {
		t.Fatalf("ack % x", out.Bytes())
	}
}

func TestHandshakeRejectsOtherABI(t *testing.T) {
	in := bytes.NewReader([]byte("A0002:std$\xaa"))
	if err := handshake(in, io.Discard, nil, time.Second); err == nil {
		t.Fatal("expected ABI mismatch")
	}
}

func TestHandshakeTimesOut(t *testing.T) {
	r, _ := io.Pipe()
	err := handshake(r, io.Discard, func() { _ = r.CloseWithError(errors.New("killed")) }, 50*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected timeout, got %v", err)
	}
}

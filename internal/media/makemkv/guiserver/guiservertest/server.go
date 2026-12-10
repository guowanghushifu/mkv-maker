// Package guiservertest provides an in-memory fake of `makemkvcon guiserver`
// for tests. It speaks the real wire protocol over io.Pipe.
package guiservertest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

// Track is a fake track node. Attrs holds text attributes, Codes string-code
// attributes; Writable lists attributes accepted by SetUiItemInfo.
type Track struct {
	Attrs    map[uint32]string
	Codes    map[uint32]uint32
	Writable map[uint32]bool
	Enabled  bool
}

// Title is a fake title node.
type Title struct {
	Source  string // ap_iaSourceFileName, e.g. "00800.mpls"
	Enabled bool
	Tracks  []*Track
}

// Callback is a queued apBack* frame.
type Callback struct {
	Cmd  uint8
	Args []uint32
	Data []byte
}

// Server is the fake. Configure the exported fields before Connect; read
// them back after the session is closed.
type Server struct {
	Titles   []*Title
	Profiles []string
	Lang     map[uint32]string

	// OnSave runs when SaveAllSelectedTitlesToMkv starts; it returns the
	// callbacks to deliver while "saving" (before the final LeaveJobMode).
	OnSave func(s *Server, outputFolder string) []Callback
	// OpenFails makes OpenFile return 0.
	OpenFails bool
	// HoldSave keeps the save job running until CancelAllJobs.
	HoldSave bool

	mu            sync.Mutex
	Opened        string
	Profile       int
	OutputFolder  string
	Settings      map[uint32]int32
	SetInfoCalls  []SetInfoCall
	Replies       []uint32 // answers to ReportUiMessage callbacks
	Canceled      bool
	Exited        bool
	queue         []Callback
	saving        bool
	handleToTrack map[uint64]*Track
	handleToTitle map[uint64]*Title
}

// SetInfoCall records one apCallSetUiItemInfo.
type SetInfoCall struct {
	Track *Track
	Title *Title
	Attr  uint32
	Value string
}

var collHandle uint64 = 0x10000000001

func titleHandle(i int) uint64 { return 0x20000000000 + uint64(i)<<16 }

func trackHandle(i, j int) uint64 { return titleHandle(i) + uint64(j) + 1 }

// Connect starts the fake and returns a session connected to it.
func (s *Server) Connect() (*guiserver.Session, error) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.serve(serverR, serverW)
		_ = serverW.CloseWithError(io.EOF)
		done <- err
	}()
	abort := func() { _ = clientR.CloseWithError(errors.New("aborted")) }
	client, err := guiserver.Connect(clientR, clientW, abort)
	if err != nil {
		return nil, err
	}
	shutdown := func(wait time.Duration) error {
		_ = clientW.Close()
		select {
		case err := <-done:
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
				return nil
			}
			return err
		case <-time.After(wait):
			return errors.New("fake guiserver did not exit")
		}
	}
	return guiserver.NewSession(client, shutdown), nil
}

// TrackEnabled reports the enabled state of title i, track j.
func (s *Server) TrackEnabled(i, j int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Titles[i].Tracks[j].Enabled
}

// Queue appends callbacks delivered on the next OnIdle.
func (s *Server) Queue(cbs ...Callback) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, cbs...)
}

// Message builds a ReportUiMessage callback.
func Message(code, flags uint32, text string) Callback {
	return Callback{Cmd: 200, Args: []uint32{code, flags, 0, 0}, Data: append([]byte(text), 0)}
}

// TotalBar builds an UpdateTotalBar callback.
func TotalBar(v uint32) Callback { return Callback{Cmd: 196, Args: []uint32{v}} }

func (s *Server) serve(r io.Reader, w io.Writer) error {
	if _, err := w.Write([]byte("A0001:std$\x00\xaa")); err != nil {
		return err
	}
	ack := make([]byte, 1)
	if _, err := io.ReadFull(r, ack); err != nil {
		return err
	}
	if ack[0] != 0xbb {
		return fmt.Errorf("bad handshake ack %x", ack[0])
	}
	s.mu.Lock()
	s.handleToTrack = map[uint64]*Track{}
	s.handleToTitle = map[uint64]*Title{}
	for i, t := range s.Titles {
		s.handleToTitle[titleHandle(i)] = t
		for j, tr := range t.Tracks {
			s.handleToTrack[trackHandle(i, j)] = tr
		}
	}
	if s.Settings == nil {
		s.Settings = map[uint32]int32{}
	}
	s.mu.Unlock()

	for {
		cmd, args, data, err := readFrame(r)
		if err != nil {
			return err
		}
		retArgs, retData, callbacks, exit := s.handle(cmd, args, data)
		for _, cb := range callbacks {
			reply, err := s.deliver(r, w, cb)
			if err != nil {
				return err
			}
			if cb.Cmd == 200 {
				s.mu.Lock()
				s.Replies = append(s.Replies, reply)
				s.mu.Unlock()
			}
		}
		if err := writeFrame(w, 1, retArgs, retData); err != nil {
			return err
		}
		if exit {
			return io.EOF
		}
	}
}

func (s *Server) deliver(r io.Reader, w io.Writer, cb Callback) (uint32, error) {
	if err := writeFrame(w, cb.Cmd, cb.Args, cb.Data); err != nil {
		return 0, err
	}
	cmd, args, _, err := readFrame(r)
	if err != nil {
		return 0, err
	}
	if cmd != 2 {
		return 0, fmt.Errorf("expected apClientDone, got %d", cmd)
	}
	if len(args) > 0 {
		return args[0], nil
	}
	return 0, nil
}

func (s *Server) handle(cmd uint8, args []uint32, data []byte) ([]uint32, []byte, []Callback, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := func(i int) uint32 {
		if i < len(args) {
			return args[i]
		}
		return 0
	}
	handle := uint64(a(0)) | uint64(a(1))<<32
	str := cstr(data)

	switch cmd {
	case 3: // SignalExit
		s.Exited = true
		return nil, nil, nil, true
	case 4: // OnIdle
		cbs := s.queue
		s.queue = nil
		return nil, nil, cbs, false
	case 5: // CancelAllJobs
		s.Canceled = true
		if s.saving {
			s.saving = false
			return nil, nil, []Callback{{Cmd: 193}}, false
		}
		return nil, nil, nil, false
	case 16:
		s.OutputFolder = str
		return nil, nil, nil, false
	case 18: // OpenFile
		if s.OpenFails {
			return []uint32{0}, nil, nil, false
		}
		s.Opened = str
		s.queue = append(s.queue, Callback{Cmd: 192, Args: []uint32{0}})
		s.queue = append(s.queue, Callback{Cmd: 202, Args: []uint32{uint32(collHandle), uint32(collHandle >> 32), uint32(len(s.Titles))}})
		for i, t := range s.Titles {
			h := titleHandle(i)
			s.queue = append(s.queue, Callback{Cmd: 203, Args: []uint32{uint32(i), uint32(h), uint32(h >> 32), uint32(len(t.Tracks)), 0, 0, 0}})
			for j := range t.Tracks {
				th := trackHandle(i, j)
				s.queue = append(s.queue, Callback{Cmd: 204, Args: []uint32{uint32(i), uint32(j), uint32(th), uint32(th >> 32)}})
			}
		}
		s.queue = append(s.queue, Callback{Cmd: 193})
		return []uint32{1}, nil, nil, false
	case 23: // SaveAllSelectedTitlesToMkv
		s.saving = true
		var cbs []Callback
		if s.OnSave != nil {
			s.mu.Unlock()
			cbs = s.OnSave(s, s.OutputFolder)
			s.mu.Lock()
		}
		s.queue = append(s.queue, Callback{Cmd: 192, Args: []uint32{0}})
		s.queue = append(s.queue, cbs...)
		if !s.HoldSave {
			s.queue = append(s.queue, Callback{Cmd: 193})
			s.saving = false
		}
		return []uint32{1}, nil, nil, false
	case 24: // GetUiItemState
		if t, ok := s.handleToTrack[handle]; ok {
			return []uint32{boolFlag(t.Enabled)}, nil, nil, false
		}
		if t, ok := s.handleToTitle[handle]; ok {
			return []uint32{boolFlag(t.Enabled)}, nil, nil, false
		}
		return []uint32{0}, nil, nil, false
	case 25: // SetUiItemState
		on := a(2)&1 != 0
		if t, ok := s.handleToTrack[handle]; ok {
			t.Enabled = on
		}
		if t, ok := s.handleToTitle[handle]; ok {
			t.Enabled = on
		}
		return nil, nil, nil, false
	case 26: // GetUiItemInfo
		attr := a(2)
		if t, ok := s.handleToTitle[handle]; ok {
			if attr == guiserver.AttrSourceFileName {
				return []uint32{0, 1, 0}, append([]byte(t.Source), 0), nil, false
			}
			return []uint32{0, 0, 0}, nil, nil, false
		}
		t, ok := s.handleToTrack[handle]
		if !ok {
			return []uint32{0, 0, 0}, nil, nil, false
		}
		writable := boolFlag(t.Writable[attr])
		if code, ok := t.Codes[attr]; ok {
			return []uint32{code, 0, writable}, nil, nil, false
		}
		if v, ok := t.Attrs[attr]; ok {
			return []uint32{0, 1, writable}, append([]byte(v), 0), nil, false
		}
		return []uint32{0, 0, writable}, nil, nil, false
	case 29: // SetSettingInt
		s.Settings[a(0)] = int32(a(1))
		return nil, nil, nil, false
	case 32: // AppGetString
		switch a(0) {
		case guiserver.AppStrProfileCount:
			return []uint32{1}, append([]byte(strconv.Itoa(len(s.Profiles))), 0), nil, false
		case guiserver.AppStrProfileString:
			if int(a(1)) < len(s.Profiles) {
				return []uint32{1}, append([]byte(s.Profiles[a(1)]), 0), nil, false
			}
		case guiserver.AppStrVersion:
			return []uint32{1}, []byte("v1.18.4 fake\x00"), nil, false
		}
		return []uint32{0}, nil, nil, false
	case 34: // GetInterfaceLanguageData
		blob := langBlob(s.Lang)
		return []uint32{1, uint32(len(blob))}, blob, nil, false
	case 35: // SetUiItemInfo
		attr := a(2)
		value := ""
		if a(3) == 1 {
			value = str
		}
		call := SetInfoCall{Attr: attr, Value: value}
		if t, ok := s.handleToTrack[handle]; ok {
			call.Track = t
			if !t.Writable[attr] {
				return []uint32{0}, nil, nil, false
			}
			if t.Attrs == nil {
				t.Attrs = map[uint32]string{}
			}
			t.Attrs[attr] = value
		}
		if t, ok := s.handleToTitle[handle]; ok {
			call.Title = t
		}
		s.SetInfoCalls = append(s.SetInfoCalls, call)
		return []uint32{1}, nil, nil, false
	case 36: // SetProfile
		s.Profile = int(a(0))
		return []uint32{a(0)}, nil, nil, false
	}
	return nil, nil, nil, false
}

func boolFlag(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

func writeFrame(w io.Writer, cmd uint8, args []uint32, data []byte) error {
	if len(args) == 0 && len(data) == 0 && cmd < 16 {
		_, err := w.Write([]byte{0xf0 | cmd})
		return err
	}
	buf := make([]byte, (1+len(args))*4+len(data))
	binary.LittleEndian.PutUint32(buf, uint32(cmd)<<24|uint32(len(args))<<16|uint32(len(data)))
	for i, v := range args {
		binary.LittleEndian.PutUint32(buf[4+4*i:], v)
	}
	copy(buf[(1+len(args))*4:], data)
	_, err := w.Write(buf)
	return err
}

// readFrame mirrors CPipeTransport::RecvCmd: one large read, a lone byte
// >= 0xf0 is a compressed frame.
func readFrame(r io.Reader) (uint8, []uint32, []byte, error) {
	buf := make([]byte, 70000)
	have := 0
	for have < 4 {
		n, err := r.Read(buf[have:])
		have += n
		if have == 1 && buf[0] >= 0xf0 {
			return buf[0] - 0xf0, nil, nil, nil
		}
		if have >= 4 {
			break
		}
		if err != nil {
			return 0, nil, nil, err
		}
	}
	hdr := binary.LittleEndian.Uint32(buf)
	argCount := int(hdr>>16) & 0xff
	total := (1+argCount)*4 + int(hdr&0xffff)
	for have < total {
		n, err := r.Read(buf[have:total])
		have += n
		if err != nil && have < total {
			return 0, nil, nil, err
		}
	}
	args := make([]uint32, argCount)
	for i := range args {
		args[i] = binary.LittleEndian.Uint32(buf[4+4*i:])
	}
	return uint8(hdr >> 24), args, append([]byte(nil), buf[(1+argCount)*4:total]...), nil
}

// langBlob builds the zlib payload of apCallGetInterfaceLanguageData.
func langBlob(table map[uint32]string) []byte {
	codes := make([]uint32, 0, len(table))
	for code := range table {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	words := []uint32{uint32(len(codes))}
	words = append(words, codes...)
	offsets := len(words)
	words = append(words, make([]uint32, len(codes))...)
	for i, code := range codes {
		words[offsets+i] = uint32(len(words))
		units := utf16.Encode([]rune(table[code]))
		units = append(units, 0)
		if len(units)%2 == 1 {
			units = append(units, 0)
		}
		for k := 0; k < len(units); k += 2 {
			words = append(words, uint32(units[k])|uint32(units[k+1])<<16)
		}
	}
	raw := make([]byte, 4*len(words))
	for i, v := range words {
		binary.LittleEndian.PutUint32(raw[4*i:], v)
	}
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return out.Bytes()
}

package guiserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultTimeout is AP_SEM_TIMEOUT: the official GUI gives up on a frame after 29s.
const DefaultTimeout = 29 * time.Second

// IdleInterval matches the GUI's OnIdle cadence (30ms timer, every third tick).
const IdleInterval = 90 * time.Millisecond

var (
	ErrTimeout     = errors.New("guiserver: no response from makemkvcon within timeout")
	ErrServerExit  = errors.New("guiserver: makemkvcon requested exit")
	ErrFatalComm   = errors.New("guiserver: fatal communication error")
	ErrOutOfMemory = errors.New("guiserver: makemkvcon out of memory")
	ErrDialog      = errors.New("guiserver: makemkvcon requested an interactive dialog")
)

// Message is one apBackReportUiMessage callback.
type Message struct {
	Code  uint32
	Flags uint32
	Text  string
}

func (m Message) box() uint32 { return m.Flags & uiMsgBoxMask }

// IsError reports an error message box (AP_UIMSG_BOXERROR).
func (m Message) IsError() bool { return m.box() == uiMsgBoxError }

// IsQuestion reports a blocking yes/no box.
func (m Message) IsQuestion() bool {
	switch m.box() {
	case 0, uiMsgBoxOK, uiMsgBoxError, uiMsgBoxWarning:
		return false
	}
	return true
}

// Title is one node of the title tree sent by apBackSetTitleInfo/SetTrackInfo.
type Title struct {
	Handle uint64
	Tracks []uint64
}

// Value is the result of apCallGetUiItemInfo.
type Value struct {
	Present  bool
	Code     uint32 // non-zero when the server answered with a string code
	Text     string // UTF-8 text, or the resolved string for Code
	Writable bool
}

// Client is a synchronous guiserver RPC session. It is not safe for
// concurrent use; callers drive it from a single goroutine.
type Client struct {
	r       io.Reader
	w       io.Writer
	abort   func()
	timeout time.Duration
	buf     []byte

	jobStartTimeout time.Duration

	// OnMessage receives every non-hidden UI message.
	OnMessage func(Message)
	// OnProgress receives total-bar updates (0..ProgressMax).
	OnProgress func(total uint32)

	timedOut   atomic.Bool
	broken     error
	jobMode    bool
	enterCount int
	leaveCount int
	titles     []Title
	dialogErr  error
	errorBoxes []Message
	lang       map[uint32]string
}

// NewClient wraps an already handshaken transport. abort must unblock a pending
// Read on r (close the pipe or kill the process); it is used for timeouts.
func NewClient(r io.Reader, w io.Writer, abort func()) *Client {
	return &Client{r: r, w: w, abort: abort, timeout: DefaultTimeout, jobStartTimeout: time.Minute, buf: make([]byte, recvBufSize)}
}

// SetTimeout overrides the per-frame timeout.
func (c *Client) SetTimeout(d time.Duration) { c.timeout = d }

// Titles returns the current title tree.
func (c *Client) Titles() []Title { return c.titles }

// exec performs one ExecCmdPacked round trip, servicing callbacks until apReturn.
func (c *Client) exec(cmd uint8, args []uint32, data []byte) (frame, error) {
	if c.broken != nil {
		return frame{}, c.broken
	}
	out := frame{cmd: cmd, args: args, data: data}
	for {
		if err := writeFrame(c.w, out); err != nil {
			return frame{}, c.fail(err)
		}
		in, err := c.recv()
		if err != nil {
			return frame{}, c.fail(err)
		}
		switch in.cmd {
		case cmdReturn:
			return in, nil
		case backExit:
			return frame{}, c.fail(ErrServerExit)
		case backFatalCommError:
			return frame{}, c.fail(ErrFatalComm)
		case backOutOfMem:
			return frame{}, c.fail(ErrOutOfMemory)
		}
		out = c.callback(in)
	}
}

func (c *Client) fail(err error) error {
	if c.broken == nil {
		c.broken = err
	}
	return err
}

func (c *Client) recv() (frame, error) {
	var timer *time.Timer
	if c.timeout > 0 && c.abort != nil {
		timer = time.AfterFunc(c.timeout, func() {
			c.timedOut.Store(true)
			c.abort()
		})
	}
	f, err := readFrame(c.r, c.buf)
	if timer != nil {
		timer.Stop()
	}
	if err != nil && c.timedOut.Load() {
		return frame{}, ErrTimeout
	}
	return f, err
}

// callback handles one apBack* request and returns the apClientDone answer.
// It only records state; nested calls would break the half-duplex protocol.
func (c *Client) callback(in frame) frame {
	done := frame{cmd: cmdClientDone}
	a := in.args
	switch in.cmd {
	case cmdNop, backUpdateDrive, backUpdateCurrentBar, backUpdateLayout, backSetTotalName, backUpdateCurrentInf, backSetChapterInfo:
	case backEnterJobMode:
		c.jobMode = true
		c.enterCount++
	case backLeaveJobMode:
		c.jobMode = false
		c.leaveCount++
	case backUpdateTotalBar:
		if c.OnProgress != nil {
			c.OnProgress(arg(a, 0))
		}
	case backReportUiMessage:
		msg := Message{Code: arg(a, 0), Flags: arg(a, 1), Text: strings.TrimRight(fromCString(in.data), "\r\n")}
		done.args = []uint32{c.answer(msg)}
	case backReportUiDialog:
		if c.dialogErr == nil {
			c.dialogErr = fmt.Errorf("%w (code %d)", ErrDialog, arg(a, 0))
		}
		done.args = []uint32{^uint32(0)} // -1: cancel
		done.data = []byte{0}
	case backSetTitleCollInfo:
		c.titles = make([]Title, arg(a, 2))
	case backSetTitleInfo:
		if id := int(arg(a, 0)); id < len(c.titles) {
			c.titles[id] = Title{Handle: joinHandle(arg(a, 1), arg(a, 2)), Tracks: make([]uint64, arg(a, 3))}
		}
	case backSetTrackInfo:
		id, trk := int(arg(a, 0)), int(arg(a, 1))
		if id < len(c.titles) && trk < len(c.titles[id].Tracks) {
			c.titles[id].Tracks[trk] = joinHandle(arg(a, 2), arg(a, 3))
		}
	default:
		done.args = []uint32{0}
	}
	return done
}

// answer replies to a UI message. Information boxes are acknowledged; any
// question is answered NO because nobody is watching a headless job, and the
// caller works in an empty, task-exclusive output folder.
func (c *Client) answer(msg Message) uint32 {
	if msg.Flags&uiMsgHidden != 0 {
		return uiMsgYes
	}
	if msg.IsError() {
		c.errorBoxes = append(c.errorBoxes, msg)
	}
	reply := uint32(uiMsgYes)
	if msg.IsQuestion() {
		reply = uiMsgNo
		msg.Text += " [auto-answered NO]"
	}
	if c.OnMessage != nil {
		c.OnMessage(msg)
	}
	return reply
}

// OnIdle pumps background work and pending callbacks.
func (c *Client) OnIdle() error {
	_, err := c.exec(cmdOnIdle, nil, nil)
	return err
}

// AppGetString reads an AP_vastr_* value. ok is false for NULL.
func (c *Client) AppGetString(id, index1, index2 uint32) (string, bool, error) {
	ret, err := c.exec(cmdAppGetString, []uint32{id, index1, index2}, nil)
	if err != nil {
		return "", false, err
	}
	if arg(ret.args, 0) == 0 {
		return "", false, nil
	}
	return fromCString(ret.data), true, nil
}

// SetSettingInt changes an in-memory setting (not persisted).
func (c *Client) SetSettingInt(id uint32, value int32) error {
	_, err := c.exec(cmdSetSettingInt, []uint32{id, uint32(value)}, nil)
	return err
}

// LoadLanguageTable fetches the interface string table used to resolve codes.
func (c *Client) LoadLanguageTable() error {
	if _, _, err := c.AppGetString(AppStrInterfaceLanguage, 7000, 0); err != nil {
		return err
	}
	ret, err := c.exec(cmdGetInterfaceLanguageData, []uint32{7000}, nil)
	if err != nil {
		return err
	}
	size2 := int(arg(ret.args, 1))
	if arg(ret.args, 0) == 0 || size2 > len(ret.data) {
		return errors.New("guiserver: interface language data unavailable")
	}
	table, err := parseLangTable(ret.data[:size2])
	if err != nil {
		return err
	}
	c.lang = table
	return nil
}

// Profiles lists the conversion profiles by display name.
func (c *Client) Profiles() ([]string, error) {
	countText, _, err := c.AppGetString(AppStrProfileCount, 0, 0)
	if err != nil {
		return nil, err
	}
	count, _ := strconv.Atoi(strings.TrimSpace(countText))
	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		name, _, err := c.AppGetString(AppStrProfileString, uint32(i), 0)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// SetProfile selects a profile and returns the index that became active.
// Call it before OpenFile: switching rebuilds the title tree.
func (c *Client) SetProfile(index int) (int, error) {
	ret, err := c.exec(cmdSetProfile, []uint32{uint32(index)}, nil)
	if err != nil {
		return 0, err
	}
	return int(int32(arg(ret.args, 0))), nil
}

// OpenFile starts scanning a source (index.bdmv, .iso, ...). The scan runs in
// the background; use WaitJob to finish it.
func (c *Client) OpenFile(path string) error {
	ret, err := c.exec(cmdOpenFile, []uint32{0}, cString(path))
	if err != nil {
		return err
	}
	if arg(ret.args, 0) == 0 {
		return fmt.Errorf("guiserver: makemkvcon refused to open %s", path)
	}
	return nil
}

// SetOutputFolder sets the MKV destination directory.
func (c *Client) SetOutputFolder(dir string) error {
	_, err := c.exec(cmdSetOutputFolder, nil, cString(dir))
	return err
}

// SaveAllSelectedTitlesToMkv starts the export of every enabled title.
func (c *Client) SaveAllSelectedTitlesToMkv() error {
	ret, err := c.exec(cmdSaveAllSelectedTitlesToMkv, nil, nil)
	if err != nil {
		return err
	}
	if arg(ret.args, 0) == 0 {
		return errors.New("guiserver: makemkvcon did not start saving")
	}
	return nil
}

// CancelAllJobs asks the server to abort the running job.
func (c *Client) CancelAllJobs() error {
	_, err := c.exec(cmdCancelAllJob, nil, nil)
	return err
}

// SignalExit tells the server to shut down.
func (c *Client) SignalExit() error {
	_, err := c.exec(cmdSignalExit, nil, nil)
	return err
}

// Enabled reports bit 0 of the item state.
func (c *Client) Enabled(handle uint64) (bool, error) {
	flags, err := c.itemState(handle)
	return flags&1 != 0, err
}

func (c *Client) itemState(handle uint64) (uint32, error) {
	lo, hi := splitHandle(handle)
	ret, err := c.exec(cmdGetUiItemState, []uint32{lo, hi}, nil)
	if err != nil {
		return 0, err
	}
	return arg(ret.args, 0), nil
}

// SetEnabled checks or unchecks an item the way AP_UiItem::set_Flag does.
func (c *Client) SetEnabled(handle uint64, enabled bool) error {
	flags, err := c.itemState(handle)
	if err != nil {
		return err
	}
	next := flags &^ 1
	if enabled {
		next |= 1
	}
	if next == flags {
		return nil
	}
	lo, hi := splitHandle(handle)
	// The GUI keeps bit 7 as its "synced" marker and sends it along.
	_, err = c.exec(cmdSetUiItemState, []uint32{lo, hi, next | 0x80}, nil)
	return err
}

// Info reads one attribute of a title/track node.
func (c *Client) Info(handle uint64, attr uint32) (Value, error) {
	lo, hi := splitHandle(handle)
	ret, err := c.exec(cmdGetUiItemInfo, []uint32{lo, hi, attr}, nil)
	if err != nil {
		return Value{}, err
	}
	v := Value{Writable: arg(ret.args, 2) != 0}
	switch {
	case arg(ret.args, 0) != 0:
		v.Present = true
		v.Code = arg(ret.args, 0)
		v.Text = c.lang[v.Code]
	case arg(ret.args, 1) != 0:
		v.Present = true
		v.Text = fromCString(ret.data)
	}
	return v, nil
}

// SetInfo writes an attribute (empty value clears it, like the GUI) and
// returns the server's refresh hint.
func (c *Client) SetInfo(handle uint64, attr uint32, value string) (uint32, error) {
	lo, hi := splitHandle(handle)
	args := []uint32{lo, hi, attr, 0}
	var data []byte
	if value != "" {
		args[3] = 1
		data = cString(value)
	}
	ret, err := c.exec(cmdSetUiItemInfo, args, data)
	if err != nil {
		return 0, err
	}
	return arg(ret.args, 0), nil
}

// JobMark snapshots the job counters before starting a job.
type JobMark struct{ enter, leave int }

// Mark returns the current job counters; pass it to WaitJob after starting a job.
func (c *Client) Mark() JobMark { return JobMark{enter: c.enterCount, leave: c.leaveCount} }

// WaitJob pumps OnIdle until the server leaves job mode for a job started
// after mark. Cancelling ctx returns ctx.Err() without cancelling the job.
func (c *Client) WaitJob(ctx context.Context, mark JobMark) error {
	start := time.Now()
	return c.pump(ctx, func() (bool, error) {
		if c.leaveCount > mark.leave && !c.jobMode {
			return true, nil
		}
		if c.enterCount == mark.enter && c.leaveCount == mark.leave && time.Since(start) > c.jobStartTimeout {
			return false, errors.New("guiserver: makemkvcon did not start the job")
		}
		return false, nil
	})
}

// InJob reports whether the server is in job mode.
func (c *Client) InJob() bool { return c.jobMode }

// TakeErrorBoxes returns and clears the error message boxes seen so far.
func (c *Client) TakeErrorBoxes() []Message {
	boxes := c.errorBoxes
	c.errorBoxes = nil
	return boxes
}

// CancelJob cancels the running job and waits up to wait for the server to
// leave job mode.
func (c *Client) CancelJob(wait time.Duration) error {
	if !c.jobMode {
		return nil
	}
	if err := c.CancelAllJobs(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return c.pump(ctx, func() (bool, error) { return !c.jobMode, nil })
}

func (c *Client) pump(ctx context.Context, done func() (bool, error)) error {
	ticker := time.NewTicker(IdleInterval)
	defer ticker.Stop()
	for {
		if err := c.OnIdle(); err != nil {
			return err
		}
		if c.dialogErr != nil {
			return c.dialogErr
		}
		if ok, err := done(); ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

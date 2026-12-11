package guiserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
)

const defaultBinaryPath = "/opt/makemkv/bin/makemkvcon"

var (
	// ErrBackendExited indicates the backend sent apBackExit.
	ErrBackendExited = errors.New("guiserver backend exited")
	// ErrFatalComm indicates the backend reported apBackFatalCommError.
	ErrFatalComm = errors.New("guiserver fatal communication error")
	// ErrOutOfMemory indicates the backend reported apBackOutOfMem.
	ErrOutOfMemory = errors.New("guiserver out of memory")
	// ErrClientClosed indicates the client has been closed or shut down.
	ErrClientClosed = errors.New("guiserver client closed")
)

// Config configures a MakeMKV guiserver A0001+std client session.
type Config struct {
	Binary         string
	HomeDir        string
	DateOverride   makemkv.CommandDateOverride
	IdleInterval   time.Duration
	StartupTimeout time.Duration
	OnLog          func(string)
	OnProgress     func(current, total int)
	OnConfirm      func(code, flags uint32, text string) uint32
	OnTrace        func(string)
}

// DriveInfo holds the latest drive slot status reported via apBackUpdateDrive.
type DriveInfo struct {
	Index      uint32
	DriveName  string
	DiskName   string
	DeviceName string
	State      uint32
	DiskFlags  uint32
	DiskData   []byte
}

// UiItemInfo represents the result of apCallGetUiItemInfo.
type UiItemInfo struct {
	Value    string
	Exists   bool
	Writable bool
	Code     uint32
}

// RawTrack holds the handle assigned by apBackSetTrackInfo.
type RawTrack struct {
	Index  int
	Handle uint64
}

// RawTitle holds handles assigned by apBackSetTitleInfo, apBackSetTrackInfo, and apBackSetChapterInfo.
type RawTitle struct {
	Index          int
	Handle         uint64
	ChaptersHandle uint64
	Tracks         []RawTrack
	Chapters       []uint64
}

// RawTitleCollection holds the handle tree delivered by apBackSetTitleCollInfo callbacks.
type RawTitleCollection struct {
	Handle uint64
	Titles []RawTitle
}

// Client manages a synchronous half-duplex RPC connection to `makemkvcon guiserver A0001+std`.
type Client struct {
	cfg Config

	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	waitDone  chan struct{}
	waitErr   error
	stderrBuf *cappedBuffer

	scratch []byte
	rpcMu   sync.Mutex

	stateMu         sync.Mutex
	closed          bool
	shutdown        bool
	langTable       map[uint32]string
	inJobMode       bool
	leaveJobSeen    bool
	jobModeFlags    uint32
	currentBar      uint32
	totalBar        uint32
	totalNameCode   uint32
	currentNameCode uint32
	nameSubindex    uint32
	sourceName      string
	layoutNames     []uint32
	layoutValues    map[uint32]string
	drives          map[uint32]DriveInfo
	rawColl           RawTitleCollection
	treeUpdated       bool
	uiErrors          []string
	saveSummaryFailed bool

	releaseDate func()
	closeOnce   sync.Once
}

// Open launches `<Binary> guiserver A0001+std`, activates DateOverride across startup,
// performs the 3-step A0001+std handshake, and loads the interface language table.
func Open(ctx context.Context, cfg Config) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cfg = normalizeConfig(cfg)

	releaseDate, err := beginDateOverride(ctx, cfg.DateOverride)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(cfg.Binary, "guiserver", ABIVersion+"+std")
	if cfg.HomeDir != "" {
		cmd.Env = withEnvVar(os.Environ(), "HOME", cfg.HomeDir)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		releaseDate()
		return nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		releaseDate()
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		releaseDate()
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		releaseDate()
		return nil, fmt.Errorf("start %s guiserver: %w", cfg.Binary, err)
	}

	stderrBuf := newCappedBuffer(16 * 1024)
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		_, _ = io.Copy(stderrBuf, stderrPipe)
	}()

	waitDone := make(chan struct{})
	client := newClient(cfg, cmd, stdin, stdout, waitDone, stderrBuf, releaseDate)
	go func() {
		<-stderrDone
		client.waitErr = cmd.Wait()
		close(waitDone)
	}()

	if err := client.initSession(ctx); err != nil {
		_ = client.forceClose()
		return nil, client.decorateRuntimeError(err)
	}
	return client, nil
}

// OpenStreams attaches a Client to an existing bidirectional stream pair (such as io.Pipe),
// performs the 3-step A0001+std handshake, and loads the interface language table.
func OpenStreams(ctx context.Context, stdout io.ReadCloser, stdin io.WriteCloser, cfg Config) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stdout == nil || stdin == nil {
		return nil, errors.New("stdout and stdin streams are required")
	}

	cfg = normalizeConfig(cfg)
	releaseDate, err := beginDateOverride(ctx, cfg.DateOverride)
	if err != nil {
		return nil, err
	}

	client := newClient(cfg, nil, stdin, stdout, nil, nil, releaseDate)
	if err := client.initSession(ctx); err != nil {
		_ = client.forceClose()
		return nil, err
	}
	return client, nil
}

func normalizeConfig(cfg Config) Config {
	cfg.Binary = strings.TrimSpace(cfg.Binary)
	if cfg.Binary == "" {
		cfg.Binary = defaultBinaryPath
	}
	cfg.HomeDir = strings.TrimSpace(cfg.HomeDir)
	if cfg.IdleInterval <= 0 {
		cfg.IdleInterval = DefaultIdleInterval
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = SemTimeout
	}
	return cfg
}

func newClient(
	cfg Config,
	cmd *exec.Cmd,
	stdin io.WriteCloser,
	stdout io.ReadCloser,
	waitDone chan struct{},
	stderrBuf *cappedBuffer,
	releaseDate func(),
) *Client {
	return &Client{
		cfg:          cfg,
		cmd:          cmd,
		stdin:        stdin,
		stdout:       stdout,
		waitDone:     waitDone,
		stderrBuf:    stderrBuf,
		scratch:      make([]byte, DefaultScratchSize),
		langTable:    make(map[uint32]string),
		layoutValues: make(map[uint32]string),
		drives:       make(map[uint32]DriveInfo),
		releaseDate:  releaseDate,
	}
}

func beginDateOverride(ctx context.Context, override makemkv.CommandDateOverride) (func(), error) {
	if override.ExpireDate() == nil {
		return func() {}, nil
	}
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = makemkv.RunWithCommandDateOverride(override, ctx, func(context.Context) (struct{}, error) {
			close(started)
			<-release
			return struct{}{}, nil
		})
	}()
	<-started

	var once sync.Once
	return func() {
		once.Do(func() {
			close(release)
			<-done
		})
	}, nil
}

func (c *Client) initSession(ctx context.Context) error {
	initCtx, cancel := context.WithTimeout(ctx, c.cfg.StartupTimeout)
	defer cancel()

	if err := c.handshake(initCtx); err != nil {
		return err
	}
	if err := c.loadInterfaceLanguage(initCtx); err != nil {
		return err
	}
	return nil
}

func (c *Client) handshake(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- performHandshake(c.stdout, c.stdin)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		c.abortTransport()
		<-errCh
		return fmt.Errorf("guiserver handshake canceled/timed out: %w", ctx.Err())
	}
}

func performHandshake(stdout io.Reader, stdin io.Writer) error {
	var banner [512]byte
	var buf [1]byte
	bannerLen := 0
	foundDollar := false

	for bannerLen < 511 {
		n, err := stdout.Read(buf[:])
		if n > 0 {
			if buf[0] == '$' {
				foundDollar = true
				break
			}
			banner[bannerLen] = buf[0]
			bannerLen++
		}
		if err != nil {
			return fmt.Errorf("read handshake banner: %w", err)
		}
	}
	if !foundDollar {
		return errors.New("handshake banner exceeded 511 bytes without '$'")
	}

	line := string(banner[:bannerLen])
	abi, _, ok := strings.Cut(line, ":")
	if !ok {
		return fmt.Errorf("malformed handshake banner %q", line)
	}
	if abi != ABIVersion {
		return fmt.Errorf("unexpected ABI version %q (want %q)", abi, ABIVersion)
	}

	for {
		n, err := stdout.Read(buf[:])
		if n > 0 && buf[0] == 0xaa {
			break
		}
		if err != nil {
			return fmt.Errorf("wait for 0xaa ready byte: %w", err)
		}
	}

	if err := writeFull(stdin, []byte{0xbb}); err != nil {
		return fmt.Errorf("write 0xbb ack byte: %w", err)
	}
	return nil
}

func (c *Client) loadInterfaceLanguage(ctx context.Context) error {
	_, ok, err := c.AppGetString(ctx, VastrInterfaceLanguage, AppLocMax, 0)
	if err != nil {
		return fmt.Errorf("prepare interface language data: %w", err)
	}
	if !ok {
		return nil
	}

	compressed, decompressedSize, err := c.GetInterfaceLanguageData(ctx, AppLocMax)
	if err != nil {
		return fmt.Errorf("fetch interface language data: %w", err)
	}
	if decompressedSize == 0 || len(compressed) == 0 {
		return nil
	}

	table, err := ParseLangTable(compressed)
	if err != nil {
		return fmt.Errorf("parse interface language table: %w", err)
	}

	c.stateMu.Lock()
	c.langTable = table
	c.stateMu.Unlock()
	return nil
}

func (c *Client) decorateRuntimeError(err error) error {
	if err == nil {
		return nil
	}
	var details []string
	if c.waitDone != nil {
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-c.waitDone:
			timer.Stop()
			if c.waitErr != nil {
				details = append(details, fmt.Sprintf("exit=%v", c.waitErr))
			} else {
				details = append(details, "exit=0")
			}
		case <-timer.C:
		}
	}
	if c.stderrBuf != nil {
		if stderrText := strings.TrimSpace(c.stderrBuf.String()); stderrText != "" {
			details = append(details, "stderr="+stderrText)
		}
	}
	if len(details) == 0 {
		return err
	}
	return fmt.Errorf("%w (%s)", err, strings.Join(details, ", "))
}

// ExecCmd executes one strict half-duplex RPC transaction, dispatching any apBack* callbacks
// until apReturn (1) or a terminal backend command is received.
func (c *Client) ExecCmd(ctx context.Context, cmd uint8, args []uint32, data []byte) ([]uint32, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	c.rpcMu.Lock()
	defer c.rpcMu.Unlock()

	if c.isShutdown() {
		return nil, nil, ErrClientClosed
	}

	outCmd, outArgs, outData := cmd, args, data
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if c.cfg.OnTrace != nil {
			c.cfg.OnTrace(fmt.Sprintf("TX cmd=%d args=%v dataLen=%d", outCmd, outArgs, len(outData)))
		}
		if err := SendCmd(c.stdin, outCmd, outArgs, outData); err != nil {
			c.markShutdown()
			return nil, nil, c.decorateRuntimeError(err)
		}

		inCmd, inArgs, inData, err := c.recvCmdContext(ctx)
		if err != nil {
			c.markShutdown()
			return nil, nil, c.decorateRuntimeError(err)
		}
		if c.cfg.OnTrace != nil {
			c.cfg.OnTrace(fmt.Sprintf("RX cmd=%d args=%v dataLen=%d", inCmd, inArgs, len(inData)))
		}

		switch inCmd {
		case CmdReturn:
			return inArgs, inData, nil
		case CmdBackExit:
			c.markShutdown()
			return nil, nil, ErrBackendExited
		case CmdBackFatalCommError:
			c.markShutdown()
			return nil, nil, ErrFatalComm
		case CmdBackOutOfMem:
			c.markShutdown()
			return nil, nil, ErrOutOfMemory
		}

		replyArgs, replyData := c.handleCallback(inCmd, inArgs, inData)
		outCmd, outArgs, outData = CmdClientDone, replyArgs, replyData
	}
}

type recvResult struct {
	cmd  uint8
	args []uint32
	data []byte
	err  error
}

func (c *Client) recvCmdContext(ctx context.Context) (uint8, []uint32, []byte, error) {
	if ctx.Done() == nil {
		return RecvCmd(c.stdout, c.scratch)
	}

	ch := make(chan recvResult, 1)
	go func() {
		cmd, args, data, err := RecvCmd(c.stdout, c.scratch)
		ch <- recvResult{cmd: cmd, args: args, data: data, err: err}
	}()

	select {
	case res := <-ch:
		return res.cmd, res.args, res.data, res.err
	case <-ctx.Done():
		c.abortTransport()
		<-ch
		return 0, nil, nil, ctx.Err()
	}
}

func (c *Client) handleCallback(cmd uint8, args []uint32, data []byte) ([]uint32, []byte) {
	switch cmd {
	case CmdNop:
		return nil, nil
	case CmdBackEnterJobMode:
		flags := argAt(args, 0)
		c.stateMu.Lock()
		c.inJobMode = true
		c.jobModeFlags = flags
		c.stateMu.Unlock()
		return nil, nil
	case CmdBackLeaveJobMode:
		c.stateMu.Lock()
		c.inJobMode = false
		c.leaveJobSeen = true
		c.stateMu.Unlock()
		return nil, nil
	case CmdBackUpdateDrive:
		c.recordDriveUpdate(args, data)
		return nil, nil
	case CmdBackUpdateCurrentBar:
		c.stateMu.Lock()
		c.currentBar = argAt(args, 0)
		c.stateMu.Unlock()
		return nil, nil
	case CmdBackUpdateTotalBar:
		val := argAt(args, 0)
		c.stateMu.Lock()
		c.totalBar = val
		c.stateMu.Unlock()
		if c.cfg.OnProgress != nil {
			c.cfg.OnProgress(int(val), ProgressMaxValue)
		}
		return nil, nil
	case CmdBackUpdateLayout:
		c.recordLayout(args)
		return nil, nil
	case CmdBackSetTotalName:
		c.stateMu.Lock()
		c.totalNameCode = argAt(args, 0)
		c.stateMu.Unlock()
		return nil, nil
	case CmdBackUpdateCurrentInfo:
		idx := argAt(args, 0)
		val := DecodeCStr(data)
		c.stateMu.Lock()
		if idx >= ProgressCurrentSourceName {
			c.sourceName = val
		} else {
			c.layoutValues[idx] = val
		}
		c.stateMu.Unlock()
		return nil, nil
	case CmdBackReportUiMessage:
		return c.handleUiMessage(args, data)
	case CmdBackReportUiDialog:
		return c.handleUiDialog(args, data)
	case CmdBackSetTitleCollInfo:
		if len(args) >= 3 {
			handle := DecodeHandle(args[0], args[1])
			count := int(args[2])
			c.stateMu.Lock()
			c.rawColl = RawTitleCollection{
				Handle: handle,
				Titles: make([]RawTitle, count),
			}
			for i := 0; i < count; i++ {
				c.rawColl.Titles[i].Index = i
			}
			c.treeUpdated = true
			c.stateMu.Unlock()
		}
		return nil, nil
	case CmdBackSetTitleInfo:
		if len(args) >= 7 {
			id := int(args[0])
			titleHandle := DecodeHandle(args[1], args[2])
			trackCount := int(args[3])
			chapCount := int(args[4])
			chapHandle := DecodeHandle(args[5], args[6])
			c.stateMu.Lock()
			if id >= 0 && id < len(c.rawColl.Titles) {
				tracks := make([]RawTrack, trackCount)
				for j := 0; j < trackCount; j++ {
					tracks[j].Index = j
				}
				c.rawColl.Titles[id] = RawTitle{
					Index:          id,
					Handle:         titleHandle,
					ChaptersHandle: chapHandle,
					Tracks:         tracks,
					Chapters:       make([]uint64, chapCount),
				}
			}
			c.treeUpdated = true
			c.stateMu.Unlock()
		}
		return nil, nil
	case CmdBackSetTrackInfo:
		if len(args) >= 4 {
			titleID := int(args[0])
			trackID := int(args[1])
			trackHandle := DecodeHandle(args[2], args[3])
			c.stateMu.Lock()
			if titleID >= 0 && titleID < len(c.rawColl.Titles) {
				tracks := c.rawColl.Titles[titleID].Tracks
				if trackID >= 0 && trackID < len(tracks) {
					tracks[trackID].Handle = trackHandle
				}
			}
			c.treeUpdated = true
			c.stateMu.Unlock()
		}
		return nil, nil
	case CmdBackSetChapterInfo:
		if len(args) >= 4 {
			titleID := int(args[0])
			chapID := int(args[1])
			chapHandle := DecodeHandle(args[2], args[3])
			c.stateMu.Lock()
			if titleID >= 0 && titleID < len(c.rawColl.Titles) {
				chaps := c.rawColl.Titles[titleID].Chapters
				if chapID >= 0 && chapID < len(chaps) {
					chaps[chapID] = chapHandle
				}
			}
			c.stateMu.Unlock()
		}
		return nil, nil
	default:
		return []uint32{0}, nil
	}
}

func (c *Client) recordDriveUpdate(args []uint32, data []byte) {
	idx := argAt(args, 0)
	mask := argAt(args, 1)
	state := argAt(args, 2)
	diskFlags := argAt(args, 3)
	diskDataSize := int(argAt(args, 4))

	pos := 0
	var driveName, diskName, deviceName string
	if mask&1 != 0 {
		driveName, pos = nextCStr(data, pos)
	}
	if mask&2 != 0 {
		diskName, pos = nextCStr(data, pos)
	}
	if mask&4 != 0 {
		deviceName, pos = nextCStr(data, pos)
	}

	var diskData []byte
	if diskDataSize > 0 && pos < len(data) {
		end := pos + diskDataSize
		if end > len(data) {
			end = len(data)
		}
		diskData = append([]byte(nil), data[pos:end]...)
	}

	c.stateMu.Lock()
	c.drives[idx] = DriveInfo{
		Index:      idx,
		DriveName:  driveName,
		DiskName:   diskName,
		DeviceName: deviceName,
		State:      state,
		DiskFlags:  diskFlags,
		DiskData:   diskData,
	}
	c.stateMu.Unlock()
}

func (c *Client) recordLayout(args []uint32) {
	currentCode := argAt(args, 0)
	subindex := argAt(args, 1)
	count := int(argAt(args, 3))
	if count > ProgressMaxLayoutItems {
		count = ProgressMaxLayoutItems
	}
	if len(args) < 4+count {
		count = max(0, len(args)-4)
	}
	names := make([]uint32, count)
	copy(names, args[4:4+count])

	c.stateMu.Lock()
	c.currentNameCode = currentCode
	c.nameSubindex = subindex
	c.layoutNames = names
	c.stateMu.Unlock()
}

func (c *Client) handleUiMessage(args []uint32, data []byte) ([]uint32, []byte) {
	code := argAt(args, 0)
	flags := argAt(args, 1)
	if flags&UIMsgHidden != 0 {
		return []uint32{UIMsgYes}, nil
	}

	text := DecodeCStr(data)
	if text == "" && code != 0 {
		if resolved, ok := c.LookupString(code); ok {
			text = resolved
		}
	}
	if text == "" {
		text = fmt.Sprintf("ui message code=%d", code)
	}

	if c.cfg.OnLog != nil {
		c.cfg.OnLog(text)
	}

	boxType := flags & UIMsgBoxMask
	if boxType == UIMsgBoxError || boxType == UIMsgBoxYesNoErr || isFatalMakeMKVMessage(text) {
		c.recordJobError(text, isFatalSaveSummary(text))
	}

	switch boxType {
	case UIMsgBoxOK, UIMsgBoxError, UIMsgBoxWarning:
		return []uint32{UIMsgYes}, nil
	case UIMsgBoxYesNo, UIMsgBoxYesNoErr, UIMsgBoxYesNoReg:
		reply := UIMsgNo
		if c.cfg.OnConfirm != nil {
			reply = c.cfg.OnConfirm(code, flags, text)
		}
		return []uint32{reply}, nil
	default:
		return []uint32{UIMsgYes}, nil
	}
}

func (c *Client) handleUiDialog(args []uint32, data []byte) ([]uint32, []byte) {
	code := argAt(args, 0)
	flags := argAt(args, 1)
	count := argAt(args, 2)

	entries, err := ParseReportUiDialog(count, data)
	if c.cfg.OnLog != nil {
		if err != nil {
			c.cfg.OnLog(fmt.Sprintf("ui dialog code=%d flags=%d parse error: %v", code, flags, err))
		} else {
			parts := make([]string, 0, len(entries))
			for _, entry := range entries {
				if entry.Code != 0 {
					if resolved, ok := c.LookupString(entry.Code); ok && resolved != "" {
						parts = append(parts, resolved)
					} else {
						parts = append(parts, fmt.Sprintf("#%d", entry.Code))
					}
				} else if entry.Text != "" {
					parts = append(parts, entry.Text)
				}
			}
			if len(parts) > 0 {
				c.cfg.OnLog(fmt.Sprintf("ui dialog code=%d: %s", code, strings.Join(parts, " | ")))
			} else {
				c.cfg.OnLog(fmt.Sprintf("ui dialog code=%d flags=%d", code, flags))
			}
		}
	}

	return []uint32{UIMsgNo}, []byte{0}
}

// LookupString resolves a MakeMKV string code against the loaded language table or defaults.
func (c *Client) LookupString(code uint32) (string, bool) {
	c.stateMu.Lock()
	table := c.langTable
	c.stateMu.Unlock()
	return LookupString(table, code)
}

// RawTitleCollection returns a snapshot of the title/track handles received from apBackSetTitle* callbacks.
func (c *Client) RawTitleCollection() RawTitleCollection {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	out := RawTitleCollection{
		Handle: c.rawColl.Handle,
		Titles: make([]RawTitle, len(c.rawColl.Titles)),
	}
	for i, title := range c.rawColl.Titles {
		out.Titles[i] = RawTitle{
			Index:          title.Index,
			Handle:         title.Handle,
			ChaptersHandle: title.ChaptersHandle,
			Tracks:         append([]RawTrack(nil), title.Tracks...),
			Chapters:       append([]uint64(nil), title.Chapters...),
		}
	}
	return out
}

// Drives returns a snapshot of the known drive slots reported by apBackUpdateDrive.
func (c *Client) Drives() map[uint32]DriveInfo {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	out := make(map[uint32]DriveInfo, len(c.drives))
	for k, v := range c.drives {
		v.DiskData = append([]byte(nil), v.DiskData...)
		out[k] = v
	}
	return out
}

// GetSettingInt reads an integer setting via apCallGetSettingInt (27).
func (c *Client) GetSettingInt(ctx context.Context, id uint32) (int32, error) {
	retArgs, _, err := c.ExecCmd(ctx, CmdCallGetSettingInt, []uint32{id}, nil)
	if err != nil {
		return 0, err
	}
	return int32(argAt(retArgs, 0)), nil
}

// GetSettingString reads a string setting via apCallGetSettingString (28).
func (c *Client) GetSettingString(ctx context.Context, id uint32) (string, bool, error) {
	retArgs, retData, err := c.ExecCmd(ctx, CmdCallGetSettingString, []uint32{id}, nil)
	if err != nil {
		return "", false, err
	}
	if argAt(retArgs, 0) == 0 {
		return "", false, nil
	}
	return DecodeCStr(retData), true, nil
}

// SetSettingInt updates an integer setting in memory via apCallSetSettingInt (29).
func (c *Client) SetSettingInt(ctx context.Context, id uint32, value int32) error {
	_, _, err := c.ExecCmd(ctx, CmdCallSetSettingInt, []uint32{id, uint32(value)}, nil)
	return err
}

// SetSettingString updates or clears a string setting in memory via apCallSetSettingString (30).
// Passing nil clears the setting with dataSize=0 (NULL semantics).
func (c *Client) SetSettingString(ctx context.Context, id uint32, value *string) error {
	if value == nil {
		_, _, err := c.ExecCmd(ctx, CmdCallSetSettingString, []uint32{id, 0}, nil)
		return err
	}
	data := EncodeCStr(*value)
	if len(data) > MaxWriteStr {
		return fmt.Errorf("setting string too long: %d > %d", len(data), MaxWriteStr)
	}
	_, _, err := c.ExecCmd(ctx, CmdCallSetSettingString, []uint32{id, 1}, data)
	return err
}

// SaveSettings persists in-memory settings to disk via apCallSaveSettings (31).
func (c *Client) SaveSettings(ctx context.Context) (bool, error) {
	retArgs, _, err := c.ExecCmd(ctx, CmdCallSaveSettings, nil, nil)
	if err != nil {
		return false, err
	}
	return argAt(retArgs, 0) != 0, nil
}

// AppGetString fetches a runtime application string via apCallAppGetString (32).
func (c *Client) AppGetString(ctx context.Context, id, index1, index2 uint32) (string, bool, error) {
	retArgs, retData, err := c.ExecCmd(ctx, CmdCallAppGetString, []uint32{id, index1, index2}, nil)
	if err != nil {
		return "", false, err
	}
	if argAt(retArgs, 0) == 0 {
		return "", false, nil
	}
	return DecodeCStr(retData), true, nil
}

// GetInterfaceLanguageData retrieves the zlib-compressed language table via apCallGetInterfaceLanguageData (34).
func (c *Client) GetInterfaceLanguageData(ctx context.Context, id uint32) ([]byte, uint32, error) {
	retArgs, retData, err := c.ExecCmd(ctx, CmdCallGetInterfaceLanguageData, []uint32{id}, nil)
	if err != nil {
		return nil, 0, err
	}
	decompressedSize := argAt(retArgs, 0)
	if decompressedSize == 0 {
		return nil, 0, nil
	}
	compressedSize := int(argAt(retArgs, 1))
	if compressedSize > len(retData) {
		return nil, 0, fmt.Errorf("compressed language payload truncated: header=%d actual=%d", compressedSize, len(retData))
	}
	if compressedSize > 0 {
		return append([]byte(nil), retData[:compressedSize]...), decompressedSize, nil
	}
	return append([]byte(nil), retData...), decompressedSize, nil
}

// ListProfiles queries available MakeMKV conversion profiles and the active profile index.
func (c *Client) ListProfiles(ctx context.Context) ([]string, int, error) {
	countStr, ok, err := c.AppGetString(ctx, VastrProfileCount, 0, 0)
	if err != nil {
		return nil, -1, err
	}
	if !ok || strings.TrimSpace(countStr) == "" {
		return nil, -1, nil
	}
	count, err := strconv.Atoi(strings.TrimSpace(countStr))
	if err != nil || count < 0 {
		return nil, -1, fmt.Errorf("invalid profile count %q", countStr)
	}

	profiles := make([]string, 0, count)
	for i := 0; i < count; i++ {
		name, hasName, err := c.AppGetString(ctx, VastrProfileString, uint32(i), 0)
		if err != nil {
			return nil, -1, err
		}
		if !hasName {
			name = ""
		}
		profiles = append(profiles, name)
	}

	current := -1
	if currStr, hasCurr, err := c.AppGetString(ctx, VastrCurrentProfile, 0, 0); err != nil {
		return nil, -1, err
	} else if hasCurr && strings.TrimSpace(currStr) != "" {
		if parsed, convErr := strconv.Atoi(strings.TrimSpace(currStr)); convErr == nil {
			current = parsed
		}
	}
	return profiles, current, nil
}

// SetProfile switches the active profile by index via apCallSetProfile (36).
// It must only be called after OpenFile opens a title collection (calling SetProfile
// before any collection is open causes makemkvcon 2.1.0 to dereference NULL and SIGSEGV).
// It reports whether the backend emitted tree-update callbacks during the switch.
func (c *Client) SetProfile(ctx context.Context, index int) (effectiveIndex int, treeUpdated bool, err error) {
	c.clearTreeUpdated()
	retArgs, _, err := c.ExecCmd(ctx, CmdCallSetProfile, []uint32{uint32(index)}, nil)
	if err != nil {
		return -1, false, err
	}
	return int(int32(argAt(retArgs, 0))), c.consumeTreeUpdated(), nil
}

// SelectProfileByName finds a profile by name (case-insensitive) and activates it with SetProfile.
func (c *Client) SelectProfileByName(ctx context.Context, name string) (effectiveIndex int, treeUpdated bool, err error) {
	target := strings.TrimSpace(name)
	if target == "" {
		return -1, false, errors.New("profile name is required")
	}

	profiles, _, err := c.ListProfiles(ctx)
	if err != nil {
		return -1, false, err
	}

	matched := -1
	for i, p := range profiles {
		if strings.TrimSpace(p) == target {
			matched = i
			break
		}
	}
	if matched < 0 {
		for i, p := range profiles {
			if strings.EqualFold(strings.TrimSpace(p), target) {
				matched = i
				break
			}
		}
	}
	if matched < 0 {
		return -1, false, fmt.Errorf("profile %q not found", target)
	}
	return c.SetProfile(ctx, matched)
}

// UpdateAvailableDrives refreshes drive slots via apCallUpdateAvailableDrives (17)
// and pumps OnIdle if the backend enters job mode.
func (c *Client) UpdateAvailableDrives(ctx context.Context, flags uint32) error {
	if ctx == nil {
		ctx = context.Background()
	}

	c.resetJobState()
	retArgs, _, err := c.ExecCmd(ctx, CmdCallUpdateAvailableDrives, []uint32{flags}, nil)
	if err != nil {
		return err
	}
	if argAt(retArgs, 0) == 0 {
		return fmt.Errorf("apCallUpdateAvailableDrives(flags=%d) failed", flags)
	}
	if !c.hasLeftJobMode() {
		if _, _, err := c.ExecCmd(ctx, CmdCallOnIdle, nil, nil); err != nil {
			return err
		}
	}
	if c.isInJobMode() && !c.hasLeftJobMode() {
		return c.pumpUntilLeaveJobMode(ctx)
	}
	return nil
}

// OpenFile opens a raw disc/image entry path via apCallOpenFile (18) and pumps OnIdle
// until apBackLeaveJobMode is received.
func (c *Client) OpenFile(ctx context.Context, path string, flags uint32) error {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("open file path is required")
	}
	encoded := EncodeCStr(trimmed)
	if len(encoded) > MaxWriteStr {
		return fmt.Errorf("open file path too long: %d > %d", len(encoded), MaxWriteStr)
	}

	c.resetJobState()
	retArgs, _, err := c.ExecCmd(ctx, CmdCallOpenFile, []uint32{flags}, encoded)
	if err != nil {
		return err
	}
	if argAt(retArgs, 0) == 0 {
		return fmt.Errorf("apCallOpenFile rejected %q", trimmed)
	}
	if err := c.pumpUntilLeaveJobMode(ctx); err != nil {
		return err
	}
	if len(c.RawTitleCollection().Titles) == 0 {
		if errs := c.JobErrors(); len(errs) > 0 {
			return fmt.Errorf("makemkv failed to open %q: %s", trimmed, strings.Join(errs, "; "))
		}
	}
	return nil
}

// GetUiItemState retrieves the bitmask state for handle via apCallGetUiItemState (24).
func (c *Client) GetUiItemState(ctx context.Context, handle uint64) (uint32, error) {
	lo, hi := EncodeHandle(handle)
	retArgs, _, err := c.ExecCmd(ctx, CmdCallGetUiItemState, []uint32{lo, hi}, nil)
	if err != nil {
		return 0, err
	}
	return argAt(retArgs, 0), nil
}

// SetUiItemState sets bit 0 (enabled) along with the synced bit 0x80 via apCallSetUiItemState (25).
func (c *Client) SetUiItemState(ctx context.Context, handle uint64, enabled bool) error {
	flags := UiItemStateSynced
	if enabled {
		flags |= UiItemStateEnabled
	}
	lo, hi := EncodeHandle(handle)
	_, _, err := c.ExecCmd(ctx, CmdCallSetUiItemState, []uint32{lo, hi, flags}, nil)
	return err
}

// GetUiItemInfo retrieves one attribute on handle via apCallGetUiItemInfo (26),
// resolving string-code results through the interface language table.
func (c *Client) GetUiItemInfo(ctx context.Context, handle uint64, attrID uint32) (UiItemInfo, error) {
	lo, hi := EncodeHandle(handle)
	retArgs, retData, err := c.ExecCmd(ctx, CmdCallGetUiItemInfo, []uint32{lo, hi, attrID}, nil)
	if err != nil {
		return UiItemInfo{}, err
	}

	writable := argAt(retArgs, 2) != 0
	if code := argAt(retArgs, 0); code != 0 {
		val, _ := c.LookupString(code)
		return UiItemInfo{
			Value:    val,
			Exists:   true,
			Writable: writable,
			Code:     code,
		}, nil
	}
	if argAt(retArgs, 1) != 0 {
		return UiItemInfo{
			Value:    DecodeCStr(retData),
			Exists:   true,
			Writable: writable,
		}, nil
	}
	return UiItemInfo{
		Exists:   false,
		Writable: writable,
	}, nil
}

// SetUiItemInfo sets or clears a writable UI item attribute via apCallSetUiItemInfo (35).
// Per MakeMKV 2.1.0, setting an empty string uses Mode=0 with dataSize=0 (NOT Mode=1 with "\x00").
func (c *Client) SetUiItemInfo(ctx context.Context, handle uint64, attrID uint32, value string) (uint32, error) {
	lo, hi := EncodeHandle(handle)
	if value == "" {
		retArgs, _, err := c.ExecCmd(ctx, CmdCallSetUiItemInfo, []uint32{lo, hi, attrID, SetUiInfoModeEmpty}, nil)
		if err != nil {
			return 0, err
		}
		return argAt(retArgs, 0), nil
	}

	data := EncodeCStr(value)
	if len(data) > MaxWriteStr {
		return 0, fmt.Errorf("ui item info value too long: %d > %d", len(data), MaxWriteStr)
	}
	retArgs, _, err := c.ExecCmd(ctx, CmdCallSetUiItemInfo, []uint32{lo, hi, attrID, SetUiInfoModeSet}, data)
	if err != nil {
		return 0, err
	}
	return argAt(retArgs, 0), nil
}

// RevertUiItemInfo restores a modified UI item attribute to default via apCallSetUiItemInfo (Mode=2).
func (c *Client) RevertUiItemInfo(ctx context.Context, handle uint64, attrID uint32) (uint32, error) {
	lo, hi := EncodeHandle(handle)
	retArgs, _, err := c.ExecCmd(ctx, CmdCallSetUiItemInfo, []uint32{lo, hi, attrID, SetUiInfoModeRevert}, nil)
	if err != nil {
		return 0, err
	}
	return argAt(retArgs, 0), nil
}

// SetOutputFolder sets the MKV destination folder via apCallSetOutputFolder (16).
func (c *Client) SetOutputFolder(ctx context.Context, dir string) error {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return errors.New("output folder is required")
	}
	data := EncodeCStr(trimmed)
	if len(data) > MaxWriteStr {
		return fmt.Errorf("output folder path too long: %d > %d", len(data), MaxWriteStr)
	}
	_, _, err := c.ExecCmd(ctx, CmdCallSetOutputFolder, nil, data)
	return err
}

// SaveAllSelectedTitlesToMkv starts MKV export via apCallSaveAllSelectedTitlesToMkv (23)
// and pumps OnIdle until apBackLeaveJobMode. If ctx cancels, it sends apCallCancelAllJobs.
func (c *Client) SaveAllSelectedTitlesToMkv(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.resetJobState()
	retArgs, _, err := c.ExecCmd(ctx, CmdCallSaveAllSelectedTitlesToMkv, nil, nil)
	if err != nil {
		return err
	}
	if argAt(retArgs, 0) == 0 {
		return errors.New("apCallSaveAllSelectedTitlesToMkv rejected request")
	}
	if err := c.pumpUntilLeaveJobMode(ctx); err != nil {
		return err
	}
	if errs := c.JobErrors(); len(errs) > 0 {
		return fmt.Errorf("makemkv export reported errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// CancelAllJobs requests cancellation of active backend tasks via apCallCancelAllJobs (5).
func (c *Client) CancelAllJobs(ctx context.Context) error {
	_, _, err := c.ExecCmd(ctx, CmdCallCancelAllJobs, nil, nil)
	return err
}

// Close gracefully signals the backend to exit via apCallSignalExit, closes stdin,
// waits or kills the subprocess, and restores any active DateOverride.
func (c *Client) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		closeErr = c.closeInternal(true)
	})
	return closeErr
}

func (c *Client) forceClose() error {
	var closeErr error
	c.closeOnce.Do(func() {
		closeErr = c.closeInternal(false)
	})
	return closeErr
}

func (c *Client) closeInternal(graceful bool) error {
	var firstErr error
	if graceful && !c.isShutdown() && c.stdin != nil && c.stdout != nil {
		exitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _, err := c.ExecCmd(exitCtx, CmdCallSignalExit, nil, nil)
		cancel()
		if err != nil && !errors.Is(err, ErrBackendExited) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
			firstErr = err
		}
	}

	c.markShutdown()

	if c.stdin != nil {
		_ = c.stdin.Close()
	}

	if c.cmd != nil && c.waitDone != nil {
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-c.waitDone:
			timer.Stop()
			if firstErr == nil && c.waitErr != nil && !graceful {
				firstErr = c.waitErr
			}
		case <-timer.C:
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			<-c.waitDone
		}
	}

	if c.stdout != nil {
		_ = c.stdout.Close()
	}
	if c.releaseDate != nil {
		c.releaseDate()
	}
	return firstErr
}

func (c *Client) pumpUntilLeaveJobMode(ctx context.Context) error {
	if c.hasLeftJobMode() {
		return nil
	}

	cancelAndDrain := func() error {
		cancelCtx, cancelTimeout := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.CancelAllJobs(cancelCtx)
		cancelTimeout()

		drainDeadline := time.Now().Add(5 * time.Second)
		for !c.hasLeftJobMode() && time.Now().Before(drainDeadline) {
			drainCtx, drainCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _, drainErr := c.ExecCmd(drainCtx, CmdCallOnIdle, nil, nil)
			drainCancel()
			if drainErr != nil || c.hasLeftJobMode() {
				break
			}
			time.Sleep(minDuration(c.cfg.IdleInterval, 20*time.Millisecond))
		}
		return ctx.Err()
	}

	ticker := time.NewTicker(c.cfg.IdleInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return cancelAndDrain()
		}

		idleCtx, cancel := context.WithTimeout(context.Background(), SemTimeout)
		_, _, err := c.ExecCmd(idleCtx, CmdCallOnIdle, nil, nil)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if c.hasLeftJobMode() {
			return nil
		}

		select {
		case <-ctx.Done():
			return cancelAndDrain()
		case <-ticker.C:
		}
	}
}

func (c *Client) resetJobState() {
	c.stateMu.Lock()
	c.inJobMode = false
	c.leaveJobSeen = false
	c.uiErrors = nil
	c.saveSummaryFailed = false
	c.stateMu.Unlock()
}

// JobErrors returns MakeMKV UI error messages captured during the most recent job.
func (c *Client) JobErrors() []string {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return slices.Clone(c.uiErrors)
}

func (c *Client) recordJobError(text string, saveFailed bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if saveFailed {
		c.saveSummaryFailed = true
	}
	if !slices.Contains(c.uiErrors, trimmed) {
		c.uiErrors = append(c.uiErrors, trimmed)
	}
}

var failedSummaryPattern = regexp.MustCompile(`saved,\s*[1-9]\d*\s+failed`)

func isFatalSaveSummary(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	return strings.Contains(lower, "0 titles saved") ||
		strings.Contains(lower, "failed to save title") ||
		failedSummaryPattern.MatchString(lower)
}

func isFatalMakeMKVMessage(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	if strings.Contains(lower, "failed to open disc") ||
		strings.Contains(lower, "application version is too old") ||
		strings.Contains(lower, "evaluation period has expired") {
		return true
	}
	return isFatalSaveSummary(lower)
}

func (c *Client) hasLeftJobMode() bool {
	c.stateMu.Lock()
	left := c.leaveJobSeen
	c.stateMu.Unlock()
	return left
}

func (c *Client) isInJobMode() bool {
	c.stateMu.Lock()
	inJob := c.inJobMode
	c.stateMu.Unlock()
	return inJob
}

func (c *Client) clearTreeUpdated() {
	c.stateMu.Lock()
	c.treeUpdated = false
	c.stateMu.Unlock()
}

func (c *Client) consumeTreeUpdated() bool {
	c.stateMu.Lock()
	updated := c.treeUpdated
	c.treeUpdated = false
	c.stateMu.Unlock()
	return updated
}

func (c *Client) isShutdown() bool {
	c.stateMu.Lock()
	down := c.shutdown || c.closed
	c.stateMu.Unlock()
	return down
}

func (c *Client) markShutdown() {
	c.stateMu.Lock()
	c.shutdown = true
	c.closed = true
	c.stateMu.Unlock()
}

func (c *Client) abortTransport() {
	c.markShutdown()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.stdout != nil {
		_ = c.stdout.Close()
	}
}

func withEnvVar(environ []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+value)
}

func argAt(args []uint32, idx int) uint32 {
	if idx < 0 || idx >= len(args) {
		return 0
	}
	return args[idx]
}

func nextCStr(data []byte, pos int) (string, int) {
	if pos >= len(data) {
		return "", len(data)
	}
	idx := bytes.IndexByte(data[pos:], 0)
	if idx < 0 {
		return string(data[pos:]), len(data)
	}
	return string(data[pos : pos+idx]), pos + idx + 1
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

type cappedBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func newCappedBuffer(max int) *cappedBuffer {
	return &cappedBuffer{max: max}
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= b.max {
		b.buf = append(b.buf[:0], p[len(p)-b.max:]...)
		return len(p), nil
	}
	if len(b.buf)+len(p) > b.max {
		drop := len(b.buf) + len(p) - b.max
		b.buf = append(b.buf[:0], b.buf[drop:]...)
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

package remux

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
)

var maxTaskLogBytes = 2 << 20

var ErrTaskAlreadyRunning = errors.New("task already running")
var ErrResolveInProgress = errors.New("source resolve already in progress")
var ErrTaskNotFound = errors.New("task not found")
var ErrManagerClosed = errors.New("manager is closed")

type Task struct {
	ID              string `json:"id"`
	SourceName      string `json:"sourceName"`
	OutputName      string `json:"outputName"`
	OutputPath      string `json:"outputPath"`
	PlaylistName    string `json:"playlistName"`
	CommandPreview  string `json:"commandPreview,omitempty"`
	ProgressPercent int    `json:"progressPercent"`
	CreatedAt       string `json:"createdAt"`
	Status          string `json:"status"`
	Message         string `json:"message,omitempty"`
}

type StartRequest struct {
	SourceID     string
	SourceType   string
	SourceName   string
	OutputName   string
	OutputPath   string
	PlaylistName string
	Draft        *Draft
}

type CurrentSnapshot struct {
	Job           *Task  `json:"job"`
	LogChunk      string `json:"logChunk"`
	NextLogOffset int    `json:"nextLogOffset"`
	LogReset      bool   `json:"logReset"`
}

type taskState struct {
	task          Task
	log           bytes.Buffer
	logBaseOffset int
	logTotalBytes int
	cancel        context.CancelFunc
	stopRequested bool
}

type Manager struct {
	mu                    sync.RWMutex
	current               *taskState
	latest                *taskState
	resolving             bool
	executor              *JobRunner
	ctx                   context.Context
	cancel                context.CancelFunc
	wg                    sync.WaitGroup
	closed                bool
	onTaskFinished        func(StartRequest, Task)
	beforeSuccessFinalize func()
}

func NewManager() *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	executor := NewJobRunner()
	manager := &Manager{
		executor: executor,
		ctx:      ctx,
		cancel:   cancel,
	}
	executor.onCommandPreview = manager.updateCommandPreview
	executor.onProgress = manager.updateDirectProgress
	return manager
}

func (m *Manager) SetOnTaskFinished(fn func(StartRequest, Task)) {
	if m == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTaskFinished = fn
}

func (m *Manager) SetMakeMKVExpireDate(expireDate *time.Time) {
	if m == nil || m.executor == nil {
		return
	}
	m.executor.makeMKVDateOverride = makemkv.NewCommandDateOverride(expireDate)
}

// MakeMKVExpireDate returns the effective expiration date configured on the job executor.
func (m *Manager) MakeMKVExpireDate() *time.Time {
	if m == nil || m.executor == nil {
		return nil
	}
	return m.executor.makeMKVDateOverride.ExpireDate()
}

// BeginResolve acquires the exclusive MakeMKV operation slot for source resolution.
// It rejects concurrent resolves or resolves started while a remux task is running.
func (m *Manager) BeginResolve() (func(), error) {
	if m == nil {
		return func() {}, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return nil, ErrManagerClosed
	}
	if m.current != nil {
		return nil, ErrTaskAlreadyRunning
	}
	if m.resolving {
		return nil, ErrResolveInProgress
	}

	m.resolving = true
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			m.resolving = false
			m.mu.Unlock()
		})
	}, nil
}

func (m *Manager) Start(req StartRequest) (Task, error) {
	if m == nil {
		return Task{}, ErrTaskNotFound
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Task{}, ErrManagerClosed
	}
	if m.current != nil {
		m.mu.Unlock()
		return Task{}, ErrTaskAlreadyRunning
	}
	if m.resolving {
		m.mu.Unlock()
		return Task{}, ErrResolveInProgress
	}

	id, err := generateTaskID()
	if err != nil {
		m.mu.Unlock()
		return Task{}, err
	}
	commandPreview, err := m.executor.CommandPreview(req)
	if err != nil {
		m.mu.Unlock()
		return Task{}, err
	}

	task := Task{
		ID:              id,
		SourceName:      strings.TrimSpace(req.SourceName),
		OutputName:      strings.TrimSpace(req.OutputName),
		OutputPath:      strings.TrimSpace(req.OutputPath),
		PlaylistName:    strings.TrimSpace(req.PlaylistName),
		CommandPreview:  commandPreview,
		ProgressPercent: 0,
		CreatedAt:       time.Now().UTC().Format(time.RFC3339),
		Status:          "running",
	}
	taskCtx, taskCancel := context.WithCancel(m.ctx)
	state := &taskState{
		task:   task,
		cancel: taskCancel,
	}
	appendTaskLogLocked(state, logLine("remux started"))
	m.current = state
	m.latest = state
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		defer taskCancel()
		m.execute(taskCtx, state, req)
	}()

	return task, nil
}

func (m *Manager) StopCurrent() error {
	if m == nil {
		return ErrTaskNotFound
	}

	m.mu.Lock()
	state := m.current
	if state == nil || state.cancel == nil {
		m.mu.Unlock()
		return ErrTaskNotFound
	}

	state.stopRequested = true
	cancel := state.cancel
	state.cancel = nil
	m.mu.Unlock()
	cancel()
	return nil
}

func (m *Manager) Current() (Task, error) {
	if m == nil {
		return Task{}, ErrTaskNotFound
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.current != nil {
		return m.current.task, nil
	}
	if m.latest != nil {
		return m.latest.task, nil
	}
	return Task{}, ErrTaskNotFound
}

func (m *Manager) CurrentLog() (string, error) {
	if m == nil {
		return "", ErrTaskNotFound
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.current != nil {
		return m.current.log.String(), nil
	}
	if m.latest != nil {
		return m.latest.log.String(), nil
	}
	return "", ErrTaskNotFound
}

func (m *Manager) CurrentSnapshot(logJobID string, logOffset int) (CurrentSnapshot, error) {
	if m == nil {
		return CurrentSnapshot{}, ErrTaskNotFound
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	state := m.current
	if state == nil {
		state = m.latest
	}
	if state == nil {
		return CurrentSnapshot{
			Job:           nil,
			LogChunk:      "",
			NextLogOffset: 0,
			LogReset:      true,
		}, nil
	}

	taskCopy := state.task
	buf := state.log.Bytes()
	baseOffset := state.logBaseOffset
	totalBytes := state.logTotalBytes

	if logOffset <= 0 || (logJobID != "" && logJobID != taskCopy.ID) || logOffset < baseOffset || logOffset > totalBytes {
		return CurrentSnapshot{
			Job:           &taskCopy,
			LogChunk:      string(buf),
			NextLogOffset: totalBytes,
			LogReset:      true,
		}, nil
	}

	startIdx := logOffset - baseOffset
	for startIdx > 0 && startIdx < len(buf) && !utf8.RuneStart(buf[startIdx]) {
		startIdx--
	}

	return CurrentSnapshot{
		Job:           &taskCopy,
		LogChunk:      string(buf[startIdx:]),
		NextLogOffset: totalBytes,
		LogReset:      false,
	}, nil
}

func (m *Manager) execute(ctx context.Context, state *taskState, req StartRequest) {
	if m == nil || state == nil || m.executor == nil {
		return
	}

	m.appendLog(state, logLine("running"))
	handleOutput := func(chunk string) {
		m.appendLog(state, normalizeLogChunk(chunk))
	}
	output, streamed, err := m.executor.Execute(ctx, req, handleOutput)
	if !streamed && output != "" {
		handleOutput(output)
	}

	if err == nil && m.beforeSuccessFinalize != nil {
		m.beforeSuccessFinalize()
	}

	m.finishExecution(state, req, ctx, err)
}

func (m *Manager) finishExecution(state *taskState, req StartRequest, ctx context.Context, err error) {
	if m == nil || state == nil {
		return
	}

	var message string
	var status string
	if err != nil {
		message = normalizeRunnerError(err)
		status = "failed"
	}

	m.mu.Lock()
	canceled := state.stopRequested || (ctx != nil && ctx.Err() != nil)
	switch {
	case canceled:
		message = "remux canceled"
		status = "failed"
		appendTaskLogLocked(state, logLine(message))
	case err != nil:
		appendTaskLogLocked(state, logLine(message))
	default:
		status = "succeeded"
		state.task.ProgressPercent = 100
		appendTaskLogLocked(state, logLine("completed"))
	}
	state.task.Status = status
	state.task.Message = strings.TrimSpace(message)
	m.latest = state
	if m.current == state {
		m.current = nil
	}
	hook := m.onTaskFinished
	task := state.task
	m.mu.Unlock()

	if hook != nil {
		hook(req, task)
	}
}

func (m *Manager) Close() {
	if m == nil {
		return
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.wg.Wait()
		return
	}
	m.closed = true
	cancel := m.cancel
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
}

func (m *Manager) appendLog(state *taskState, content string) {
	if strings.TrimSpace(content) == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	appendTaskLogLocked(state, content)
}

func appendTaskLogLocked(state *taskState, content string) {
	if state == nil || content == "" {
		return
	}
	state.log.WriteString(content)
	state.logTotalBytes += len(content)
	trimTaskLogLocked(state)
}

func trimTaskLogLocked(state *taskState) {
	limit := maxTaskLogBytes
	if limit <= 0 || state.log.Len() <= limit {
		return
	}
	data := state.log.Bytes()
	excess := len(data) - limit
	cut := excess
	if nl := bytes.IndexByte(data[cut:], '\n'); nl >= 0 && cut+nl+1 < len(data) {
		cut += nl + 1
	} else {
		for cut < len(data) && !utf8.RuneStart(data[cut]) {
			cut++
		}
	}
	if cut > len(data) {
		cut = len(data)
	}
	remaining := append([]byte(nil), data[cut:]...)
	state.log.Reset()
	state.log.Write(remaining)
	state.logBaseOffset += cut
}

func (m *Manager) updateCommandPreview(preview string) {
	if m == nil || strings.TrimSpace(preview) == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil {
		m.current.task.CommandPreview = preview
	}
	if m.latest != nil {
		m.latest.task.CommandPreview = preview
	}
}

func (m *Manager) updateDirectProgress(percent int) {
	if m == nil {
		return
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil || m.current.task.Status != "running" {
		return
	}
	if percent > m.current.task.ProgressPercent {
		m.current.task.ProgressPercent = percent
	}
}

func generateTaskID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "task-" + hex.EncodeToString(buf), nil
}

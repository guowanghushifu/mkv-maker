package remux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

type directRunFunc func(ctx context.Context, draft Draft, workDir string, onOutput func(string), onProgress func(int)) (guiserver.ApplyResult, error)

func newDirectTestManager(directFn directRunFunc) *Manager {
	manager := NewManager()
	manager.executor.runMakeMKVDirect = directFn
	manager.executor.runPropEdit = func(context.Context, string, PropEditSpec, func(string)) error {
		return nil
	}
	return manager
}

func writeSuccessfulDirectMKV(workDir string, draft Draft) error {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}
	name := filepath.Base(strings.TrimSpace(draft.OutputPath))
	if name == "" || name == "." {
		name = "out.mkv"
	}
	return os.WriteFile(filepath.Join(workDir, name), []byte("muxed"), 0o644)
}

func TestManagerStartRejectsWhenJobAlreadyRunning(t *testing.T) {
	firstOut := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	secondOut := filepath.Join(t.TempDir(), "Second.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   firstOut,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", firstOut),
	})
	if err != nil {
		t.Fatalf("first Start returned error: %v", err)
	}
	<-started

	_, err = manager.Start(StartRequest{
		SourceName:   "Second Disc",
		OutputName:   "Second.mkv",
		OutputPath:   secondOut,
		PlaylistName: "00002.MPLS",
		PayloadJSON:  validPayloadJSON("Second Disc", "/bd_input/Second", "00002.MPLS", secondOut),
	})
	if !errors.Is(err, ErrTaskAlreadyRunning) {
		t.Fatalf("expected ErrTaskAlreadyRunning, got %v", err)
	}

	close(release)
	waitForTerminalTask(t, manager)
}

func TestManagerCurrentReturnsRunningAndLatestLog(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, onOutput func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		if onOutput != nil {
			onOutput("guiserver progress\n")
		}
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if task.Status != "running" {
		t.Fatalf("expected running status, got %q", task.Status)
	}
	<-started

	current, err := manager.Current()
	if err != nil {
		t.Fatalf("Current returned error: %v", err)
	}
	if current.ID != task.ID {
		t.Fatalf("expected current id %q, got %q", task.ID, current.ID)
	}
	if current.Status != "running" {
		t.Fatalf("expected current status running, got %q", current.Status)
	}

	close(release)
	done := waitForTerminalTask(t, manager)
	if done.Status != "succeeded" {
		t.Fatalf("expected succeeded status, got %q (%s)", done.Status, done.Message)
	}
}

func TestManagerSuccessTransitionKeepsLatestAndCompletionLog(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := newDirectTestManager(func(_ context.Context, draft Draft, workDir string, onOutput func(string), _ func(int)) (guiserver.ApplyResult, error) {
		if onOutput != nil {
			onOutput("guiserver progress\n")
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.ID != task.ID {
		t.Fatalf("expected latest task id %q, got %q", task.ID, done.ID)
	}
	if done.Status != "succeeded" {
		t.Fatalf("expected succeeded status, got %q", done.Status)
	}
	if done.Message != "" {
		t.Fatalf("expected empty message on success, got %q", done.Message)
	}

	logText, err := manager.CurrentLog()
	if err != nil {
		t.Fatalf("CurrentLog returned error: %v", err)
	}
	if !strings.Contains(logText, "guiserver progress") {
		t.Fatalf("expected command output in log, got %q", logText)
	}
	if !strings.Contains(logText, "completed") {
		t.Fatalf("expected completion line in log, got %q", logText)
	}
}

func TestManagerFailureTransitionKeepsLatestAndFailureLog(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := newDirectTestManager(func(_ context.Context, _ Draft, _ string, onOutput func(string), _ func(int)) (guiserver.ApplyResult, error) {
		if onOutput != nil {
			onOutput("stderr output\n")
		}
		return guiserver.ApplyResult{}, errors.New("runner exploded")
	})
	defer manager.Close()

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.ID != task.ID {
		t.Fatalf("expected latest task id %q, got %q", task.ID, done.ID)
	}
	if done.Status != "failed" {
		t.Fatalf("expected failed status, got %q", done.Status)
	}
	if !strings.Contains(done.Message, "runner exploded") {
		t.Fatalf("expected failure message to include runner error, got %q", done.Message)
	}

	logText, err := manager.CurrentLog()
	if err != nil {
		t.Fatalf("CurrentLog returned error: %v", err)
	}
	if !strings.Contains(logText, "stderr output") {
		t.Fatalf("expected command output in log, got %q", logText)
	}
	if !strings.Contains(logText, "runner exploded") {
		t.Fatalf("expected failure line in log, got %q", logText)
	}
}

func TestManagerCallsOnTaskFinishedHook(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := newDirectTestManager(func(_ context.Context, draft Draft, workDir string, onOutput func(string), _ func(int)) (guiserver.ApplyResult, error) {
		if onOutput != nil {
			onOutput("ok\n")
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	done := make(chan StartRequest, 1)
	manager.SetOnTaskFinished(func(req StartRequest, task Task) {
		if task.Status == "succeeded" {
			done <- req
		}
	})
	_, err := manager.Start(StartRequest{
		SourceID:     "movies-nightcrawler-iso",
		SourceType:   "iso",
		SourceName:   "Nightcrawler",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler", "/bd_input/Nightcrawler.iso", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	select {
	case req := <-done:
		if req.SourceID != "movies-nightcrawler-iso" {
			t.Fatalf("unexpected hook request %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("expected terminal hook to run")
	}
}

func TestManagerCloseCancelsInFlightTask(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	closeDone := make(chan struct{})
	go func() {
		manager.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status after cancel, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message after Close, got %q", done.Message)
	}
}

func TestManagerCloseTreatsSignalKilledAsCanceled(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, _ Draft, _ string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		<-ctx.Done()
		return guiserver.ApplyResult{}, errors.New("signal: killed")
	})

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	manager.Close()

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status after cancel, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message after Close, got %q", done.Message)
	}
}

func TestManagerStopCurrentReturnsNotFoundWithoutRunningTask(t *testing.T) {
	manager := NewManager()
	defer manager.Close()

	if err := manager.StopCurrent(); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
}

func TestManagerStopCurrentCancelsRunningTask(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	if err := manager.StopCurrent(); err != nil {
		t.Fatalf("StopCurrent returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message, got %q", done.Message)
	}

	logText, err := manager.CurrentLog()
	if err != nil {
		t.Fatalf("CurrentLog returned error: %v", err)
	}
	if !strings.Contains(strings.ToLower(logText), "canceled") {
		t.Fatalf("expected canceled log line, got %q", logText)
	}
}

func TestManagerStopCurrentRemovesTemporaryOutputAndKeepsFinalOutputPath(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Nightcrawler.mkv")
	started := make(chan struct{})
	var capturedWorkDir string

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		capturedWorkDir = workDir
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		close(started)
		<-ctx.Done()
		return guiserver.ApplyResult{}, ctx.Err()
	})
	defer manager.Close()

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", finalPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	if task.OutputPath != finalPath {
		t.Fatalf("expected task output path %q, got %q", finalPath, task.OutputPath)
	}
	if err := manager.StopCurrent(); err != nil {
		t.Fatalf("StopCurrent returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.OutputPath != finalPath {
		t.Fatalf("expected terminal task output path %q, got %q", finalPath, done.OutputPath)
	}
	if _, err := os.Stat(capturedWorkDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary work dir %q to be removed, got %v", capturedWorkDir, err)
	}
	if _, err := os.Stat(finalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected final output path %q not to exist, got %v", finalPath, err)
	}
}

func TestManagerCloseRemovesTemporaryOutputAndKeepsFinalOutputPath(t *testing.T) {
	outputRoot := t.TempDir()
	finalPath := filepath.Join(outputRoot, "Nightcrawler.mkv")
	started := make(chan struct{})
	var capturedWorkDir string

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		capturedWorkDir = workDir
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		close(started)
		<-ctx.Done()
		return guiserver.ApplyResult{}, ctx.Err()
	})

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   finalPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", finalPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	if task.OutputPath != finalPath {
		t.Fatalf("expected task output path %q, got %q", finalPath, task.OutputPath)
	}
	manager.Close()

	done := waitForTerminalTask(t, manager)
	if done.OutputPath != finalPath {
		t.Fatalf("expected terminal task output path %q, got %q", finalPath, done.OutputPath)
	}
	if _, err := os.Stat(capturedWorkDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary work dir %q to be removed, got %v", capturedWorkDir, err)
	}
	if _, err := os.Stat(finalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected final output path %q not to exist, got %v", finalPath, err)
	}
}

func TestManagerStopCurrentTreatsSignalKilledAsCanceled(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, _ Draft, _ string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		<-ctx.Done()
		return guiserver.ApplyResult{}, errors.New("signal: killed")
	})
	defer manager.Close()

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	if err := manager.StopCurrent(); err != nil {
		t.Fatalf("StopCurrent returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message, got %q", done.Message)
	}
}

func TestManagerStopCurrentMarksTaskCanceledWhenStopWinsBeforeSuccessfulCompletion(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	manager.mu.Lock()
	originalCancel := manager.current.cancel
	manager.current.cancel = func() {
		close(release)
		time.Sleep(20 * time.Millisecond)
		originalCancel()
	}
	manager.mu.Unlock()

	if err := manager.StopCurrent(); err != nil {
		t.Fatalf("StopCurrent returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status after stop request, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message after stop request, got %q", done.Message)
	}
}

func TestManagerStopCurrentMarksTaskCanceledWhenStopArrivesDuringSuccessFinalization(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	started := make(chan struct{})
	release := make(chan struct{})

	manager := newDirectTestManager(func(ctx context.Context, draft Draft, workDir string, _ func(string), _ func(int)) (guiserver.ApplyResult, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	beforeFinishEntered := make(chan struct{})
	releaseFinish := make(chan struct{})
	manager.beforeSuccessFinalize = func() {
		close(beforeFinishEntered)
		<-releaseFinish
	}

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	<-started

	close(release)
	<-beforeFinishEntered

	stopDone := make(chan error, 1)
	go func() {
		stopDone <- manager.StopCurrent()
	}()

	time.Sleep(20 * time.Millisecond)
	close(releaseFinish)

	if err := <-stopDone; err != nil {
		t.Fatalf("StopCurrent returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status after stop request, got %q", done.Status)
	}
	if !strings.Contains(strings.ToLower(done.Message), "canceled") {
		t.Fatalf("expected canceled message after stop request, got %q", done.Message)
	}
}

func TestManagerSuccessTransitionSetsCommandPreviewAndHundredPercent(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := newDirectTestManager(func(_ context.Context, draft Draft, workDir string, _ func(string), onProgress func(int)) (guiserver.ApplyResult, error) {
		onProgress(ScaleDirectProgress(27526, guiserver.ProgressMaxValue))
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	})
	defer manager.Close()

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00003.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler.iso", "00003.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.ID != task.ID {
		t.Fatalf("expected same task id, got %q", done.ID)
	}
	if done.ProgressPercent != 100 {
		t.Fatalf("expected 100 percent, got %d", done.ProgressPercent)
	}
	if !strings.HasPrefix(done.CommandPreview, "makemkvcon guiserver A0001+std\n") {
		t.Fatalf("expected command preview, got %q", done.CommandPreview)
	}
}

func TestManagerDirectProgressUpdatesTaskProgressPercentClampedAndMonotonic(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := NewManager()
	defer manager.Close()

	step1 := make(chan struct{})
	step2 := make(chan struct{})
	release := make(chan struct{})
	manager.executor.runMakeMKVDirect = func(ctx context.Context, draft Draft, workDir string, _ func(string), onProgress func(int)) (guiserver.ApplyResult, error) {
		onProgress(ScaleDirectProgress(16384, guiserver.ProgressMaxValue)) // 25%
		close(step1)
		<-step2
		onProgress(ScaleDirectProgress(9830, guiserver.ProgressMaxValue))  // ~15% (must not regress!)
		onProgress(ScaleDirectProgress(90000, guiserver.ProgressMaxValue)) // clamped 100%
		onProgress(-10)                                                    // clamped 0 (must not regress!)
		select {
		case <-release:
		case <-ctx.Done():
			return guiserver.ApplyResult{}, ctx.Err()
		}
		if err := writeSuccessfulDirectMKV(workDir, draft); err != nil {
			return guiserver.ApplyResult{}, err
		}
		return guiserver.ApplyResult{}, nil
	}
	manager.executor.runPropEdit = func(context.Context, string, PropEditSpec, func(string)) error {
		return nil
	}

	task, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler.iso", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if !strings.HasPrefix(task.CommandPreview, "makemkvcon guiserver A0001+std\n") {
		t.Fatalf("expected direct guiserver command preview, got %q", task.CommandPreview)
	}

	<-step1
	current, err := manager.Current()
	if err != nil {
		t.Fatalf("Current returned error: %v", err)
	}
	if current.ProgressPercent != 25 {
		t.Fatalf("expected direct progress 25, got %d", current.ProgressPercent)
	}

	close(step2)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		current, err = manager.Current()
		if err == nil && current.ProgressPercent == 100 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if current.ProgressPercent != 100 {
		t.Fatalf("expected clamped monotonic progress 100 while running, got %d", current.ProgressPercent)
	}

	close(release)
	done := waitForTerminalTask(t, manager)
	if done.Status != "succeeded" || done.ProgressPercent != 100 {
		t.Fatalf("expected terminal succeeded/100, got %+v", done)
	}
}

func TestManagerDirectProgressRetainsLastPercentOnFailureAndIgnoresLateUpdates(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "Nightcrawler.mkv")
	manager := NewManager()
	defer manager.Close()

	manager.executor.runMakeMKVDirect = func(_ context.Context, _ Draft, _ string, _ func(string), onProgress func(int)) (guiserver.ApplyResult, error) {
		onProgress(ScaleDirectProgress(27526, guiserver.ProgressMaxValue)) // 42%
		return guiserver.ApplyResult{}, errors.New("guiserver save failed")
	}

	_, err := manager.Start(StartRequest{
		SourceName:   "Nightcrawler Disc",
		OutputName:   "Nightcrawler.mkv",
		OutputPath:   outputPath,
		PlaylistName: "00800.MPLS",
		PayloadJSON:  validPayloadJSON("Nightcrawler Disc", "/bd_input/Nightcrawler.iso", "00800.MPLS", outputPath),
	})
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	done := waitForTerminalTask(t, manager)
	if done.Status != "failed" {
		t.Fatalf("expected failed status, got %q", done.Status)
	}
	if done.ProgressPercent != 42 {
		t.Fatalf("expected last direct progress 42 on failure, got %d", done.ProgressPercent)
	}

	// Calling updateDirectProgress after completion must not mutate finished state.
	manager.updateDirectProgress(99)
	after, err := manager.Current()
	if err != nil {
		t.Fatalf("Current returned error: %v", err)
	}
	if after.ProgressPercent != 42 {
		t.Fatalf("expected terminal progress to stay 42, got %d", after.ProgressPercent)
	}
}

func waitForTerminalTask(t *testing.T, manager *Manager) Task {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		task, err := manager.Current()
		if err == nil && task.Status != "running" {
			return task
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for terminal task state")
	return Task{}
}

func validPayloadJSON(sourceName, sourcePath, playlistName, outputPath string) string {
	sourceType := "bdmv"
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(sourcePath)), ".iso") {
		sourceType = "iso"
	}
	payload := map[string]any{
		"source": map[string]any{
			"name": sourceName,
			"path": sourcePath,
			"type": sourceType,
		},
		"bdinfo": map[string]any{
			"playlistName": playlistName,
		},
		"draft": map[string]any{
			"playlistName": playlistName,
			"video": map[string]any{
				"name":       "Main Video",
				"codec":      "HEVC",
				"resolution": "2160p",
			},
			"audio":     []any{},
			"subtitles": []any{},
			"makemkv": map[string]any{
				"playlistName": playlistName,
				"titleId":      4,
				"audio":        []any{},
				"subtitles":    []any{},
			},
		},
		"outputPath": outputPath,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

package remux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

const missingMakeMKVTitleID = -1

type CommandRunner interface {
	Run(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, error)
}

type JobRunner struct {
	runner                CommandRunner
	renameOutput          func(tempPath, finalPath string) error
	tempDir               func() string
	createWorkDir         func(outputPath string) (string, error)
	cleanWorkDir          func(workDir string) error
	locateIntermediateMKV func(workDir string) (string, error)
	runMakeMKVDirect      func(ctx context.Context, draft Draft, workDir string, onOutput func(string), onProgress func(int)) (guiserver.ApplyResult, error)
	runPropEdit           func(ctx context.Context, mkvPath string, spec PropEditSpec, onOutput func(string)) error
	onCommandPreview      func(string)
	onProgress            func(int)
	buildMKVMergeArgs     func(ctx context.Context, draft Draft) ([]string, error)
	makeMKVDateOverride   makemkv.CommandDateOverride
	makeMKVHomeDir        string
}

var makemkvconBinaryPath = "/opt/makemkv/bin/makemkvcon"

func NewJobRunner(runner CommandRunner) *JobRunner {
	if runner == nil {
		runner = MKVMergeRunner{}
	}
	jr := &JobRunner{
		runner:                runner,
		renameOutput:          os.Rename,
		createWorkDir:         defaultCreateWorkDir,
		cleanWorkDir:          defaultCleanWorkDir,
		locateIntermediateMKV: defaultLocateIntermediateMKV,
		runPropEdit:           defaultRunPropEdit,
		makeMKVDateOverride:   makemkv.NewCommandDateOverride(nil),
		makeMKVHomeDir:        "/config",
	}
	jr.runMakeMKVDirect = jr.defaultRunMakeMKVDirect
	jr.buildMKVMergeArgs = jr.defaultBuildMKVMergeArgs
	return jr
}

func (r *JobRunner) Execute(ctx context.Context, req StartRequest, onOutput func(string)) (string, bool, error) {
	if r == nil {
		return "", false, errors.New("runner is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	draft, err := r.BuildExecutionDraft(req)
	if err != nil {
		return "", false, err
	}

	if strings.EqualFold(filepath.Ext(strings.TrimSpace(draft.SourcePath)), ".mkv") {
		return r.executeMKVMerge(ctx, draft, onOutput)
	}
	return r.executeDirect(ctx, draft, onOutput)
}

func (r *JobRunner) executeMKVMerge(ctx context.Context, draft Draft, onOutput func(string)) (string, bool, error) {
	if r.runner == nil {
		return "", false, errors.New("runner is not configured")
	}
	emitDiagnostic := func(format string, args ...any) {
		if onOutput == nil {
			return
		}
		onOutput(fmt.Sprintf(format, args...) + "\n")
	}

	executionDraft := withTemporaryOutputPath(draft)
	tempPath := executionDraft.OutputPath
	if err := removeTemporaryOutput(tempPath); err != nil {
		emitDiagnostic("cleanup stale temporary output failed path=%s err=%v", tempPath, err)
		return "", false, err
	}

	buildArgs := r.buildMKVMergeArgs
	if buildArgs == nil {
		buildArgs = r.defaultBuildMKVMergeArgs
	}
	executionArgs, err := buildArgs(ctx, executionDraft)
	if err != nil {
		return "", false, err
	}

	emitDiagnostic(
		"mkvmerge stage start sourcePath=%s tempOutput=%s finalOutput=%s args=%d",
		executionDraft.SourcePath,
		tempPath,
		draft.OutputPath,
		len(executionArgs),
	)
	output, streamed, runErr := r.runCommand(ctx, executionDraft, executionArgs, onOutput)
	if runErr != nil {
		emitDiagnostic(
			"mkvmerge stage failed tempOutput=%s state=%s err=%v",
			tempPath,
			describeFileState(tempPath),
			runErr,
		)
		removeTemporaryOutputWithDiagnostics(tempPath, "mkvmerge error", emitDiagnostic)
		return output, streamed, runErr
	}
	emitDiagnostic(
		"mkvmerge stage completed tempOutput=%s state=%s streamed=%t",
		tempPath,
		describeFileState(tempPath),
		streamed,
	)
	emitDiagnostic(
		"finalize output start tempOutput=%s finalOutput=%s tempState=%s finalState=%s",
		tempPath,
		draft.OutputPath,
		describeFileState(tempPath),
		describeFileState(draft.OutputPath),
	)
	if err := r.finalizeOutput(tempPath, draft.OutputPath); err != nil {
		emitDiagnostic(
			"finalize output failed tempOutput=%s finalOutput=%s tempState=%s finalState=%s err=%v",
			tempPath,
			draft.OutputPath,
			describeFileState(tempPath),
			describeFileState(draft.OutputPath),
			err,
		)
		removeTemporaryOutputWithDiagnostics(tempPath, "finalize error", emitDiagnostic)
		return output, streamed, err
	}
	emitDiagnostic(
		"finalize output completed tempOutput=%s finalOutput=%s tempState=%s finalState=%s",
		tempPath,
		draft.OutputPath,
		describeFileState(tempPath),
		describeFileState(draft.OutputPath),
	)
	return output, streamed, nil
}

func (r *JobRunner) executeDirect(ctx context.Context, draft Draft, onOutput func(string)) (string, bool, error) {
	if r.createWorkDir == nil {
		return "", false, errors.New("work dir creator is not configured")
	}
	if r.runMakeMKVDirect == nil {
		return "", false, errors.New("makemkv direct runner is not configured")
	}
	if r.locateIntermediateMKV == nil {
		return "", false, errors.New("intermediate mkv locator is not configured")
	}
	if r.runPropEdit == nil {
		return "", false, errors.New("mkvpropedit runner is not configured")
	}

	var outputMu sync.Mutex
	var capturedOutput strings.Builder
	var streamed atomic.Bool

	forwardOutput := func(chunk string) {
		if chunk == "" {
			return
		}
		outputMu.Lock()
		capturedOutput.WriteString(chunk)
		outputMu.Unlock()
		if onOutput != nil {
			if strings.TrimSpace(chunk) != "" {
				streamed.Store(true)
			}
			onOutput(chunk)
		}
	}
	emitDiagnostic := func(format string, args ...any) {
		forwardOutput(fmt.Sprintf(format, args...) + "\n")
	}

	r.emitCommandPreview(r.buildDirectCommandPreview(draft))

	workDir, err := r.createWorkDir(draft.OutputPath)
	if err != nil {
		emitDiagnostic("create work dir failed finalOutput=%s err=%v", draft.OutputPath, err)
		return capturedOutput.String(), streamed.Load(), err
	}
	if strings.TrimSpace(workDir) == "" {
		return capturedOutput.String(), streamed.Load(), errors.New("created work dir path is empty")
	}

	cleanupReason := "error"
	defer func() {
		label := "after error"
		if cleanupReason == "success" {
			label = "after success"
		}
		emitDiagnostic(
			"cleanup intermediate artifacts %s workDir=%s entriesBefore=%s",
			label,
			workDir,
			describeDirEntries(workDir),
		)
		if r.cleanWorkDir != nil {
			if cleanErr := r.cleanWorkDir(workDir); cleanErr != nil {
				emitDiagnostic("cleanup intermediate artifacts failed workDir=%s err=%v", workDir, cleanErr)
				return
			}
		}
		emitDiagnostic(
			"cleanup intermediate artifacts finished workDir=%s stateAfter=%s",
			workDir,
			describeFileState(workDir),
		)
	}()

	emitDiagnostic(
		"makemkv guiserver stage start sourcePath=%s playlist=%s workDir=%s finalOutput=%s",
		makeMKVSourcePath(draft),
		draft.Playlist,
		workDir,
		draft.OutputPath,
	)
	applyResult, err := r.runMakeMKVDirect(ctx, draft, workDir, forwardOutput, r.emitProgress)
	if err != nil {
		emitDiagnostic(
			"makemkv guiserver stage failed workDir=%s entries=%s err=%v",
			workDir,
			describeDirEntries(workDir),
			err,
		)
		return capturedOutput.String(), streamed.Load(), err
	}
	emitDiagnostic(
		"makemkv guiserver stage completed workDir=%s entries=%s",
		workDir,
		describeDirEntries(workDir),
	)

	producedMKV, err := r.locateIntermediateMKV(workDir)
	if err != nil {
		emitDiagnostic(
			"intermediate mkv locate failed workDir=%s entries=%s err=%v",
			workDir,
			describeDirEntries(workDir),
			err,
		)
		return capturedOutput.String(), streamed.Load(), err
	}

	propEditSpec := buildPropEditSpec(applyResult)
	if len(BuildMKVPropEditArgs(producedMKV, propEditSpec)) > 0 {
		emitDiagnostic("mkvpropedit stage start path=%s", producedMKV)
	}
	if err := r.runPropEdit(ctx, producedMKV, propEditSpec, forwardOutput); err != nil {
		emitDiagnostic("mkvpropedit stage failed path=%s err=%v", producedMKV, err)
		return capturedOutput.String(), streamed.Load(), err
	}

	finalParent := filepath.Dir(strings.TrimSpace(draft.OutputPath))
	if finalParent != "" {
		if err := os.MkdirAll(finalParent, 0o755); err != nil {
			emitDiagnostic("create output parent dir failed dir=%s err=%v", finalParent, err)
			return capturedOutput.String(), streamed.Load(), err
		}
	}

	emitDiagnostic(
		"finalize output start tempOutput=%s finalOutput=%s tempState=%s finalState=%s",
		producedMKV,
		draft.OutputPath,
		describeFileState(producedMKV),
		describeFileState(draft.OutputPath),
	)
	if err := r.finalizeOutput(producedMKV, draft.OutputPath); err != nil {
		emitDiagnostic(
			"finalize output failed tempOutput=%s finalOutput=%s tempState=%s finalState=%s err=%v",
			producedMKV,
			draft.OutputPath,
			describeFileState(producedMKV),
			describeFileState(draft.OutputPath),
			err,
		)
		return capturedOutput.String(), streamed.Load(), err
	}
	emitDiagnostic(
		"finalize output completed tempOutput=%s finalOutput=%s tempState=%s finalState=%s",
		producedMKV,
		draft.OutputPath,
		describeFileState(producedMKV),
		describeFileState(draft.OutputPath),
	)

	cleanupReason = "success"
	return capturedOutput.String(), streamed.Load(), nil
}

func (r *JobRunner) runCommand(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, bool, error) {
	var streamed atomic.Bool
	wrappedOutput := func(chunk string) {
		if strings.TrimSpace(chunk) == "" {
			return
		}
		streamed.Store(true)
		if onOutput != nil {
			onOutput(chunk)
		}
	}

	preview := FormatCommandPreview("mkvmerge", args)
	r.emitCommandPreview(preview)
	output, runErr := r.runner.Run(ctx, draft, args, wrappedOutput)
	return output, streamed.Load(), runErr
}

func (r *JobRunner) defaultRunMakeMKVDirect(
	ctx context.Context,
	draft Draft,
	workDir string,
	onOutput func(string),
	onProgress func(int),
) (guiserver.ApplyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	openPath, err := guiserver.ResolveOpenFilePath(makeMKVSourcePath(draft))
	if err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("resolve makemkv open path: %w", err)
	}

	homeDir := strings.TrimSpace(r.makeMKVHomeDir)
	if homeDir == "" {
		homeDir = "/config"
	}

	var savingPhase atomic.Bool
	emitLogLine := func(line string) {
		if onOutput == nil {
			return
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return
		}
		onOutput(normalizeLogChunk(trimmed))
	}

	client, err := guiserver.Open(ctx, guiserver.Config{
		Binary:       makemkvconBinaryPath,
		HomeDir:      homeDir,
		DateOverride: r.makeMKVDateOverride,
		OnLog:        emitLogLine,
		OnProgress: func(current, total int) {
			if total <= 0 || !savingPhase.Load() {
				return
			}
			if onProgress != nil {
				onProgress(ScaleDirectProgress(current, total))
			}
		},
	})
	if err != nil {
		return guiserver.ApplyResult{}, err
	}
	defer func() {
		_ = client.Close()
	}()

	if err := client.UpdateAvailableDrives(ctx, 0); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("initialize makemkv drives: %w", err)
	}

	if err := client.SetSettingInt(ctx, guiserver.SettingAppExpertMode, 1); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("enable makemkv expert mode: %w", err)
	}

	if err := client.OpenFile(ctx, openPath, 0); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("open source %q: %w", openPath, err)
	}

	selectDirectProfile(ctx, client, emitLogLine)
	if err := ctx.Err(); err != nil {
		return guiserver.ApplyResult{}, err
	}

	coll, err := guiserver.HydrateCollection(ctx, client)
	if err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("hydrate makemkv title collection: %w", err)
	}

	targetTitle, targetIdx, err := resolveDirectTargetTitle(coll, draft)
	if err != nil {
		return guiserver.ApplyResult{}, err
	}

	spec, err := buildDirectExportSpec(draft, targetTitle, targetIdx)
	if err != nil {
		return guiserver.ApplyResult{}, err
	}

	applyResult, err := guiserver.ApplyExportSelection(ctx, client, coll, spec)
	if err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("apply makemkv export selection: %w", err)
	}

	if err := client.SetOutputFolder(ctx, workDir); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("set makemkv output folder: %w", err)
	}

	savingPhase.Store(true)
	if err := client.SaveAllSelectedTitlesToMkv(ctx); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("save mkv via makemkv guiserver: %w", err)
	}

	if err := client.Close(); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("close makemkv guiserver session: %w", err)
	}
	return applyResult, nil
}

func selectDirectProfile(ctx context.Context, client *guiserver.Client, emitLog func(string)) {
	profiles, current, err := client.ListProfiles(ctx)
	if err != nil {
		if emitLog != nil {
			emitLog(fmt.Sprintf("warning: could not list MakeMKV profiles: %v; using active profile", err))
		}
		return
	}
	for _, target := range []string{"MKV Maker Direct", "Keep All But No Core"} {
		for idx, name := range profiles {
			if strings.EqualFold(strings.TrimSpace(name), target) {
				if idx == current {
					return
				}
				if _, _, err := client.SetProfile(ctx, idx); err != nil && emitLog != nil {
					emitLog(fmt.Sprintf("warning: could not select MakeMKV profile %q: %v; using active profile", target, err))
				}
				return
			}
		}
	}
	if emitLog != nil {
		emitLog(fmt.Sprintf("warning: could not select MakeMKV profile \"MKV Maker Direct\" or \"Keep All But No Core\" (available=%v); using active profile", profiles))
	}
}

func resolveDirectTargetTitle(coll guiserver.TitleCollection, draft Draft) (guiserver.Title, int, error) {
	if strings.TrimSpace(draft.Playlist) != "" {
		title, err := guiserver.FindTitleByPlaylist(coll, draft.Playlist)
		if err != nil {
			return guiserver.Title{}, -1, err
		}
		for i, candidate := range coll.Titles {
			if candidate.Handle == title.Handle {
				return title, i, nil
			}
		}
		return title, title.Index, nil
	}

	for i, candidate := range coll.Titles {
		if candidate.Index == draft.MakeMKV.TitleID {
			return candidate, i, nil
		}
	}
	if draft.MakeMKV.TitleID >= 0 && draft.MakeMKV.TitleID < len(coll.Titles) {
		return coll.Titles[draft.MakeMKV.TitleID], draft.MakeMKV.TitleID, nil
	}
	return guiserver.Title{}, -1, fmt.Errorf("target title not found (playlist=%q titleId=%d)", draft.Playlist, draft.MakeMKV.TitleID)
}

func buildDirectExportSpec(draft Draft, targetTitle guiserver.Title, targetIdx int) (guiserver.ExportSpec, error) {
	visibleAudio, visibleSubtitles := guiserver.CollectVisibleTracks(targetTitle)
	tracks := make([]guiserver.TrackExportSpec, 0, len(draft.Audio)+len(draft.Subtitles))

	for _, track := range draft.Audio {
		if !track.Selected {
			continue
		}
		if track.SourceIndex < 0 || track.SourceIndex >= len(visibleAudio) {
			return guiserver.ExportSpec{}, fmt.Errorf("audio sourceIndex %d is out of range (visible=%d)", track.SourceIndex, len(visibleAudio))
		}
		vt := visibleAudio[track.SourceIndex]
		trackIdx := vt.TrackIndex
		name := track.Name
		lang := track.Language
		tracks = append(tracks, guiserver.TrackExportSpec{
			Handle:     vt.Handle,
			TrackIndex: &trackIdx,
			Name:       &name,
			Language:   &lang,
			Default:    track.Default,
		})
	}

	for _, track := range draft.Subtitles {
		if !track.Selected {
			continue
		}
		if track.SourceIndex < 0 || track.SourceIndex >= len(visibleSubtitles) {
			return guiserver.ExportSpec{}, fmt.Errorf("subtitle sourceIndex %d is out of range (visible=%d)", track.SourceIndex, len(visibleSubtitles))
		}
		vt := visibleSubtitles[track.SourceIndex]
		trackIdx := vt.TrackIndex
		name := track.Name
		lang := track.Language
		tracks = append(tracks, guiserver.TrackExportSpec{
			Handle:     vt.Handle,
			TrackIndex: &trackIdx,
			Name:       &name,
			Language:   &lang,
			Default:    track.Default,
			Forced:     track.Forced,
		})
	}

	var videoNamePtr *string
	if strings.TrimSpace(draft.Video.Name) != "" {
		videoName := draft.Video.Name
		videoNamePtr = &videoName
	}

	return guiserver.ExportSpec{
		Playlist:       strings.TrimSpace(draft.Playlist),
		TitleIndex:     targetIdx,
		OutputFileName: filepath.Base(strings.TrimSpace(draft.OutputPath)),
		VideoName:      videoNamePtr,
		Tracks:         tracks,
	}, nil
}

func buildPropEditSpec(applyResult guiserver.ApplyResult) PropEditSpec {
	spec := PropEditSpec{
		VideoName: applyResult.VideoNameFallback,
	}
	if len(applyResult.Tracks) == 0 {
		return spec
	}

	spec.Tracks = make([]PropEditTrackPatch, 0, len(applyResult.Tracks))
	for _, tr := range applyResult.Tracks {
		var lang string
		if tr.NeedsPropEditChinese {
			lang = "zh-Hans"
		} else if tr.LangFallback != nil {
			lang = *tr.LangFallback
		}
		patch := PropEditTrackPatch{
			Selector: tr.Selector,
			Language: lang,
			Name:     tr.NameFallback,
			Default:  tr.DefaultFallback,
			Forced:   tr.ForcedFallback,
		}
		if patch.Language == "" && patch.Name == nil && patch.Default == nil && patch.Forced == nil {
			continue
		}
		spec.Tracks = append(spec.Tracks, patch)
	}
	return spec
}

func (r *JobRunner) BuildExecutionDraft(req StartRequest) (Draft, error) {
	return buildExecutionDraft(req)
}

func (r *JobRunner) defaultBuildMKVMergeArgs(ctx context.Context, draft Draft) ([]string, error) {
	_ = ctx
	return BuildMKVMergeArgs(draft), nil
}

func (r *JobRunner) emitCommandPreview(preview string) {
	if r == nil || r.onCommandPreview == nil {
		return
	}
	if strings.TrimSpace(preview) == "" {
		return
	}
	r.onCommandPreview(preview)
}

func (r *JobRunner) emitProgress(percent int) {
	if r == nil || r.onProgress == nil {
		return
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	r.onProgress(percent)
}

func (r *JobRunner) CommandPreview(req StartRequest) (string, error) {
	draft, err := r.BuildExecutionDraft(req)
	if err != nil {
		return "", err
	}

	if !strings.EqualFold(filepath.Ext(strings.TrimSpace(draft.SourcePath)), ".mkv") {
		return r.buildDirectCommandPreview(draft), nil
	}

	draft = withTemporaryOutputPath(draft)
	buildArgs := r.defaultBuildMKVMergeArgs
	if r != nil && r.buildMKVMergeArgs != nil {
		buildArgs = r.buildMKVMergeArgs
	}
	args, err := buildArgs(context.Background(), draft)
	if err != nil {
		return "", err
	}
	return FormatCommandPreview("mkvmerge", args), nil
}

func (r *JobRunner) buildDirectCommandPreview(draft Draft) string {
	_ = r
	openPath := previewOpenFilePath(makeMKVSourcePath(draft))
	args := []string{
		"--open", openPath,
	}
	if playlist := strings.TrimSpace(draft.Playlist); playlist != "" {
		args = append(args, "--playlist", playlist)
	}
	args = append(args, "--output", strings.TrimSpace(draft.OutputPath))
	if draftHasChineseTracks(draft) {
		args = append(args, "+ mkvpropedit zh-Hans")
	}
	return FormatCommandPreview("makemkvcon guiserver "+guiserver.ABIVersion+"+std", args)
}

func previewOpenFilePath(sourcePath string) string {
	if resolved, err := guiserver.ResolveOpenFilePath(sourcePath); err == nil {
		return resolved
	}
	cleaned := filepath.Clean(strings.TrimSpace(sourcePath))
	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".iso", ".mkv":
		return cleaned
	case ".mpls":
		dir := filepath.Dir(cleaned)
		if strings.EqualFold(filepath.Base(dir), "PLAYLIST") {
			return filepath.Join(filepath.Dir(dir), "index.bdmv")
		}
		return cleaned
	}
	if strings.EqualFold(filepath.Base(cleaned), "BDMV") {
		return filepath.Join(cleaned, "index.bdmv")
	}
	return filepath.Join(cleaned, "BDMV", "index.bdmv")
}

func draftHasChineseTracks(draft Draft) bool {
	for _, track := range draft.Audio {
		if track.Selected && NeedsChineseBCP47Patch(track.Language) {
			return true
		}
	}
	for _, track := range draft.Subtitles {
		if track.Selected && NeedsChineseBCP47Patch(track.Language) {
			return true
		}
	}
	return false
}

func withTemporaryOutputPath(draft Draft) Draft {
	draft.OutputPath = temporaryOutputPath(draft.OutputPath)
	return draft
}

func temporaryOutputPath(finalPath string) string {
	return strings.TrimSpace(finalPath) + ".tmp"
}

func (r *JobRunner) finalizeOutput(tempPath, finalPath string) error {
	if r != nil && r.renameOutput != nil {
		return r.renameOutput(tempPath, finalPath)
	}
	return os.Rename(tempPath, finalPath)
}

func removeTemporaryOutput(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	err := os.Remove(trimmed)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func defaultCreateWorkDir(outputPath string) (string, error) {
	trimmed := strings.TrimSpace(outputPath)
	if trimmed == "" {
		return "", errors.New("output path is required")
	}
	parentDir := filepath.Dir(trimmed)
	if parentDir == "" {
		return "", errors.New("output parent directory is required")
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(parentDir, ".makemkv-work-*")
}

func defaultCleanWorkDir(workDir string) error {
	trimmed := strings.TrimSpace(workDir)
	if trimmed == "" {
		return nil
	}
	return os.RemoveAll(trimmed)
}

func defaultRunPropEdit(ctx context.Context, mkvPath string, spec PropEditSpec, onOutput func(string)) error {
	return RunMKVPropEdit(ctx, "", mkvPath, spec, onOutput)
}

func defaultLocateIntermediateMKV(tempDir string) (string, error) {
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		return "", err
	}
	var mkvPaths []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".mkv") {
			continue
		}
		mkvPaths = append(mkvPaths, filepath.Join(tempDir, entry.Name()))
	}
	switch len(mkvPaths) {
	case 1:
		return mkvPaths[0], nil
	case 0:
		return "", errors.New("intermediate mkv not found")
	default:
		return "", errors.New("multiple intermediate mkv files found")
	}
}

func describeDirEntries(path string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Sprintf("read_error:%v", err)
	}
	if len(entries) == 0 {
		return "[]"
	}
	items := make([]string, 0, len(entries))
	for _, entry := range entries {
		suffix := ""
		if entry.IsDir() {
			suffix = "/"
		}
		items = append(items, entry.Name()+suffix)
	}
	return "[" + strings.Join(items, ", ") + "]"
}

func describeFileState(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "empty_path"
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "missing"
		}
		return fmt.Sprintf("stat_error:%v", err)
	}
	if info.IsDir() {
		return fmt.Sprintf("dir(size=%d)", info.Size())
	}
	return fmt.Sprintf("file(size=%d)", info.Size())
}

func removeTemporaryOutputWithDiagnostics(path, reason string, emitDiagnostic func(format string, args ...any)) {
	if emitDiagnostic != nil {
		emitDiagnostic(
			"cleanup temporary output after %s path=%s stateBefore=%s",
			reason,
			path,
			describeFileState(path),
		)
	}
	if err := removeTemporaryOutput(path); err != nil {
		if emitDiagnostic != nil {
			emitDiagnostic("cleanup temporary output failed path=%s err=%v", path, err)
		}
		return
	}
	if emitDiagnostic != nil {
		emitDiagnostic(
			"cleanup temporary output finished path=%s stateAfter=%s",
			path,
			describeFileState(path),
		)
	}
}

func makeMKVSourcePath(draft Draft) string {
	if strings.TrimSpace(draft.MakeMKVSourcePath) != "" {
		return strings.TrimSpace(draft.MakeMKVSourcePath)
	}
	return strings.TrimSpace(draft.SourcePath)
}

type MKVMergeRunner struct {
	Binary string
}

func (r MKVMergeRunner) Run(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
	return r.runWithOutput(ctx, draft, args, onOutput)
}

func (r MKVMergeRunner) runWithOutput(ctx context.Context, draft Draft, args []string, onOutput func(string)) (string, error) {
	_ = draft
	binary := resolveBinaryName(r.Binary)
	if len(args) == 0 {
		return "", errors.New("mkvmerge arguments are required")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}

	if err := cmd.Start(); err != nil {
		return "", err
	}

	var outputMu sync.Mutex
	var output strings.Builder
	appendChunk := func(chunk string) {
		if chunk == "" {
			return
		}
		outputMu.Lock()
		output.WriteString(chunk)
		outputMu.Unlock()
		if onOutput != nil {
			onOutput(chunk)
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		streamOutput(stdout, appendChunk)
	}()
	go func() {
		defer wg.Done()
		streamOutput(stderr, appendChunk)
	}()

	waitErr := cmd.Wait()
	wg.Wait()
	return output.String(), waitErr
}

func resolveBinaryName(binary string) string {
	trimmed := strings.TrimSpace(binary)
	if trimmed == "" {
		return "mkvmerge"
	}
	return trimmed
}

func streamOutput(reader io.Reader, emit func(string)) {
	buf := make([]byte, 4096)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			emit(string(buf[:n]))
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}

type executionPayload struct {
	Source struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"source"`
	BDInfo struct {
		PlaylistName string `json:"playlistName"`
	} `json:"bdinfo"`
	Draft struct {
		Title        string          `json:"title"`
		PlaylistName string          `json:"playlistName"`
		EnableDV     bool            `json:"dvMergeEnabled"`
		SegmentPaths []string        `json:"segmentPaths"`
		Video        VideoTrack      `json:"video"`
		Audio        []AudioTrack    `json:"audio"`
		Subtitles    []SubtitleTrack `json:"subtitles"`
		MakeMKV      json.RawMessage `json:"makemkv"`
	} `json:"draft"`
	OutputPath string `json:"outputPath"`
}

func decodeMakeMKVTitleCache(raw json.RawMessage) (MakeMKVTitleCache, error) {
	if len(raw) == 0 {
		return MakeMKVTitleCache{}, nil
	}

	var cache MakeMKVTitleCache
	if err := json.Unmarshal(raw, &cache); err != nil {
		return MakeMKVTitleCache{}, err
	}

	var presence struct {
		TitleID *json.RawMessage `json:"titleId"`
	}
	if err := json.Unmarshal(raw, &presence); err != nil {
		return MakeMKVTitleCache{}, err
	}
	if presence.TitleID == nil {
		cache.TitleID = missingMakeMKVTitleID
	}
	return cache, nil
}

func buildExecutionDraft(req StartRequest) (Draft, error) {
	payloadJSON := strings.TrimSpace(req.PayloadJSON)
	if payloadJSON == "" {
		return Draft{}, errors.New("job payload is empty")
	}

	var payload executionPayload
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return Draft{}, err
	}

	makeMKVCache, err := decodeMakeMKVTitleCache(payload.Draft.MakeMKV)
	if err != nil {
		return Draft{}, err
	}

	sourceType := strings.TrimSpace(payload.Source.Type)
	if sourceType != "" && !strings.EqualFold(sourceType, "bdmv") && !strings.EqualFold(sourceType, "iso") {
		return Draft{}, errors.New("only bdmv and iso source payloads are supported")
	}

	playlistName := strings.ToUpper(strings.TrimSpace(payload.BDInfo.PlaylistName))
	if playlistName == "" {
		playlistName = strings.ToUpper(strings.TrimSpace(payload.Draft.PlaylistName))
	}
	if playlistName == "" {
		playlistName = strings.ToUpper(strings.TrimSpace(req.PlaylistName))
	}
	if playlistName == "" {
		return Draft{}, errors.New("job payload is missing playlist name")
	}

	sourcePath := strings.TrimSpace(payload.Source.Path)
	if sourcePath == "" {
		return Draft{}, errors.New("job payload is missing source path")
	}
	makeMKVSourcePath := sourcePath
	if !strings.EqualFold(filepath.Ext(sourcePath), ".mkv") {
		if !strings.EqualFold(sourceType, "iso") && !strings.EqualFold(filepath.Ext(sourcePath), ".iso") {
			sourcePath = resolvePlaylistPath(sourcePath, playlistName)
		}
	} else {
		makeMKVSourcePath = ""
	}

	outputPath := strings.TrimSpace(payload.OutputPath)
	if outputPath == "" {
		outputPath = strings.TrimSpace(req.OutputPath)
	}
	if outputPath == "" {
		return Draft{}, errors.New("job payload is missing output path")
	}

	draft := Draft{
		Title:             strings.TrimSpace(payload.Draft.Title),
		Playlist:          playlistName,
		SourcePath:        sourcePath,
		MakeMKVSourcePath: makeMKVSourcePath,
		OutputPath:        outputPath,
		EnableDV:          payload.Draft.EnableDV,
		SegmentPaths:      payload.Draft.SegmentPaths,
		Video:             payload.Draft.Video,
		Audio:             payload.Draft.Audio,
		Subtitles:         payload.Draft.Subtitles,
		MakeMKV:           makeMKVCache,
	}
	if err := validateMakeMKVCache(draft, strings.TrimSpace(payload.Source.Type)); err != nil {
		return Draft{}, err
	}
	return draft, nil
}

func validateMakeMKVCache(draft Draft, sourceType string) error {
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(draft.SourcePath)), ".mkv") {
		return nil
	}
	if sourceType != "" && !strings.EqualFold(sourceType, "bdmv") && !strings.EqualFold(sourceType, "iso") {
		return nil
	}
	if strings.TrimSpace(draft.MakeMKV.PlaylistName) == "" && draft.MakeMKV.TitleID == 0 && len(draft.MakeMKV.Audio) == 0 && len(draft.MakeMKV.Subtitles) == 0 {
		return errors.New("makemkv cache is required for bdmv/iso remux")
	}
	if !strings.EqualFold(strings.TrimSpace(draft.MakeMKV.PlaylistName), strings.TrimSpace(draft.Playlist)) {
		return errors.New("makemkv cache playlist does not match draft playlist")
	}
	if draft.MakeMKV.TitleID < missingMakeMKVTitleID {
		return errors.New("makemkv cache titleId is invalid")
	}
	return nil
}

func resolvePlaylistPath(sourcePath, playlistName string) string {
	if strings.EqualFold(filepath.Ext(sourcePath), ".MPLS") {
		return sourcePath
	}

	playlistDir := filepath.Join(sourcePath, "BDMV", "PLAYLIST")
	if strings.EqualFold(filepath.Base(sourcePath), "BDMV") {
		playlistDir = filepath.Join(sourcePath, "PLAYLIST")
	}

	exactPath := filepath.Join(playlistDir, playlistName)
	entries, err := os.ReadDir(playlistDir)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if entry.Name() == playlistName {
				return filepath.Join(playlistDir, entry.Name())
			}
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if strings.EqualFold(entry.Name(), playlistName) {
				return filepath.Join(playlistDir, entry.Name())
			}
		}
	}

	if _, err := os.Stat(exactPath); err == nil {
		return exactPath
	}

	return exactPath
}

func normalizeRunnerError(err error) string {
	var execErr *exec.Error
	if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
		name := strings.TrimSpace(execErr.Name)
		if name == "" {
			name = "mkvmerge"
		}
		return name + " executable not found in PATH"
	}
	return strings.TrimSpace(err.Error())
}

func logLine(message string) string {
	return "[" + time.Now().UTC().Format(time.RFC3339) + "] " + strings.TrimSpace(message) + "\n"
}

func normalizeLogChunk(chunk string) string {
	if strings.HasSuffix(chunk, "\n") {
		return chunk
	}
	return chunk + "\n"
}

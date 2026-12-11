package remux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

var ErrInvalidDraft = errors.New("invalid remux draft")

type JobRunner struct {
	renameOutput          func(tempPath, finalPath string) error
	createWorkDir         func(outputPath string) (string, error)
	cleanWorkDir          func(workDir string) error
	locateIntermediateMKV func(workDir string) (string, error)
	runMakeMKVDirect      func(ctx context.Context, draft Draft, workDir string, onOutput func(string), onProgress func(int)) (guiserver.ApplyResult, error)
	runPropEdit           func(ctx context.Context, mkvPath string, spec PropEditSpec, onOutput func(string)) error
	onCommandPreview      func(string)
	onProgress            func(int)
	makeMKVDateOverride   makemkv.CommandDateOverride
	makeMKVHomeDir        string
}

var makemkvconBinaryPath = "/opt/makemkv/bin/makemkvcon"

func NewJobRunner() *JobRunner {
	jr := &JobRunner{
		renameOutput:          os.Rename,
		createWorkDir:         defaultCreateWorkDir,
		cleanWorkDir:          defaultCleanWorkDir,
		locateIntermediateMKV: defaultLocateIntermediateMKV,
		runPropEdit:           defaultRunPropEdit,
		makeMKVDateOverride:   makemkv.NewCommandDateOverride(nil),
		makeMKVHomeDir:        "/config",
	}
	jr.runMakeMKVDirect = jr.defaultRunMakeMKVDirect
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

	return r.executeDirect(ctx, draft, onOutput)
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
	for _, tr := range applyResult.Tracks {
		if tr.OrderWeightFallback != nil {
			emitDiagnostic(
				"warning: track %d (%s) order weight was not writable in MakeMKV; mkvpropedit selector=%s adjusted to source order",
				tr.TrackIndex,
				tr.Type,
				tr.Selector,
			)
		}
	}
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
	if err := client.SetSettingInt(ctx, guiserver.SettingDvdMinimumTitleLength, 0); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("set makemkv minimum title length: %w", err)
	}

	if err := client.OpenFile(ctx, openPath, 0); err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("open source %q: %w", openPath, err)
	}

	selectDirectProfile(ctx, client, emitLogLine)
	if err := ctx.Err(); err != nil {
		return guiserver.ApplyResult{}, err
	}

	playlistName := strings.TrimSpace(draft.Playlist)
	if playlistName == "" {
		return guiserver.ApplyResult{}, errors.New("playlist name is required")
	}
	coll, targetTitle, err := guiserver.HydrateCollectionForPlaylist(ctx, client, playlistName)
	if err != nil {
		return guiserver.ApplyResult{}, fmt.Errorf("hydrate makemkv title for playlist %q: %w", playlistName, err)
	}
	targetIdx := targetTitle.Index
	for i, candidate := range coll.Titles {
		if candidate.Handle == targetTitle.Handle {
			targetIdx = i
			break
		}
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

	var titleNamePtr *string
	if titleName := strings.TrimSpace(draft.Title); titleName != "" {
		titleNamePtr = &titleName
	}

	var videoNamePtr *string
	videoName := strings.TrimSpace(draft.Video.Name)
	if videoName != "" || (len(targetTitle.Tracks) > 0 && strings.TrimSpace(targetTitle.Tracks[0].Name) != "") {
		videoNamePtr = &videoName
	}

	return guiserver.ExportSpec{
		Playlist:       strings.TrimSpace(draft.Playlist),
		TitleIndex:     targetIdx,
		OutputFileName: filepath.Base(strings.TrimSpace(draft.OutputPath)),
		TitleName:      titleNamePtr,
		VideoName:      videoNamePtr,
		Tracks:         tracks,
	}, nil
}

func buildPropEditSpec(applyResult guiserver.ApplyResult) PropEditSpec {
	spec := PropEditSpec{
		SegmentTitle: applyResult.TitleNameFallback,
		VideoName:    applyResult.VideoNameFallback,
	}
	if len(applyResult.Tracks) == 0 {
		return spec
	}

	spec.Tracks = make([]PropEditTrackPatch, 0, len(applyResult.Tracks))
	for _, tr := range applyResult.Tracks {
		var lang string
		if tr.NeedsPropEditChinese {
			if tag, ok := ResolveChineseBCP47Tag(tr.OriginalLanguage); ok {
				lang = tag
			} else {
				lang = "zh-Hans"
			}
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

	return r.buildDirectCommandPreview(draft), nil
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
	if tags := draftChineseBCP47Tags(draft); len(tags) > 0 {
		args = append(args, "+ mkvpropedit "+strings.Join(tags, ","))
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
	case ".iso":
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

func draftChineseBCP47Tags(draft Draft) []string {
	var tags []string
	appendTag := func(language string) {
		tag, ok := ResolveChineseBCP47Tag(language)
		if ok && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	for _, track := range draft.Audio {
		if track.Selected {
			appendTag(track.Language)
		}
	}
	for _, track := range draft.Subtitles {
		if track.Selected {
			appendTag(track.Language)
		}
	}
	return tags
}

func (r *JobRunner) finalizeOutput(tempPath, finalPath string) error {
	if r != nil && r.renameOutput != nil {
		return r.renameOutput(tempPath, finalPath)
	}
	return os.Rename(tempPath, finalPath)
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

func makeMKVSourcePath(draft Draft) string {
	if strings.TrimSpace(draft.MakeMKVSourcePath) != "" {
		return strings.TrimSpace(draft.MakeMKVSourcePath)
	}
	return strings.TrimSpace(draft.SourcePath)
}

func buildExecutionDraft(req StartRequest) (Draft, error) {
	if req.Draft == nil {
		return Draft{}, fmt.Errorf("%w: job draft is required", ErrInvalidDraft)
	}

	draft := *req.Draft
	draft.Audio = slices.Clone(req.Draft.Audio)
	draft.Subtitles = slices.Clone(req.Draft.Subtitles)
	draft.Title = strings.TrimSpace(draft.Title)

	sourceType := strings.TrimSpace(req.SourceType)
	if sourceType != "" && !strings.EqualFold(sourceType, "bdmv") && !strings.EqualFold(sourceType, "iso") {
		return Draft{}, fmt.Errorf("%w: only bdmv and iso source payloads are supported", ErrInvalidDraft)
	}

	playlistName := strings.ToUpper(strings.TrimSpace(draft.Playlist))
	if playlistName == "" {
		playlistName = strings.ToUpper(strings.TrimSpace(req.PlaylistName))
	}
	if playlistName == "" {
		return Draft{}, fmt.Errorf("%w: job draft is missing playlist name", ErrInvalidDraft)
	}
	draft.Playlist = playlistName

	sourcePath := strings.TrimSpace(draft.SourcePath)
	if sourcePath == "" {
		return Draft{}, fmt.Errorf("%w: job draft is missing source path", ErrInvalidDraft)
	}
	if strings.EqualFold(filepath.Ext(sourcePath), ".mkv") {
		return Draft{}, fmt.Errorf("%w: only bdmv and iso source payloads are supported", ErrInvalidDraft)
	}
	makeMKVSourcePath := strings.TrimSpace(draft.MakeMKVSourcePath)
	if makeMKVSourcePath == "" {
		makeMKVSourcePath = sourcePath
	}
	if !strings.EqualFold(sourceType, "iso") && !strings.EqualFold(filepath.Ext(sourcePath), ".iso") {
		sourcePath = resolvePlaylistPath(sourcePath, playlistName)
	}
	draft.SourcePath = sourcePath
	draft.MakeMKVSourcePath = makeMKVSourcePath

	outputPath := strings.TrimSpace(draft.OutputPath)
	if outputPath == "" {
		outputPath = strings.TrimSpace(req.OutputPath)
	}
	if outputPath == "" {
		return Draft{}, fmt.Errorf("%w: job draft is missing output path", ErrInvalidDraft)
	}
	draft.OutputPath = outputPath

	for _, track := range draft.Audio {
		if track.Selected && track.SourceIndex < 0 {
			return Draft{}, fmt.Errorf("%w: audio sourceIndex %d is invalid", ErrInvalidDraft, track.SourceIndex)
		}
	}
	for _, track := range draft.Subtitles {
		if track.Selected && track.SourceIndex < 0 {
			return Draft{}, fmt.Errorf("%w: subtitle sourceIndex %d is invalid", ErrInvalidDraft, track.SourceIndex)
		}
	}

	return draft, nil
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
			name = "makemkvcon"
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

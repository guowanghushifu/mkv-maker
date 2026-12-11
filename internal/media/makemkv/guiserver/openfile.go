package guiserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var bdmvEntryCandidates = []string{
	"index.bdmv",
	"INDEX.BDM",
	"MovieObject.bdmv",
	"MOVIEOBJ.BDM",
}

var bdmvBackupCandidates = []string{
	"index.bdmv",
	"INDEX.BDM",
	"MovieObject.bdmv",
	"MOVIEOBJ.BDM",
}

// ResolveOpenFilePathWithinRoot resolves the MakeMKV open path for sourcePath and
// ensures both the resolved path and its symlink target remain contained inside root.
func ResolveOpenFilePathWithinRoot(root, sourcePath string) (string, error) {
	resolved, err := ResolveOpenFilePath(sourcePath)
	if err != nil {
		return "", err
	}

	trimmedRoot := strings.TrimSpace(root)
	if trimmedRoot == "" {
		return "", errors.New("input root is required")
	}
	realRoot, err := filepath.EvalSymlinks(trimmedRoot)
	if err != nil {
		return "", fmt.Errorf("resolve input root %q: %w", trimmedRoot, err)
	}
	realTarget, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve open path %q: %w", resolved, err)
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("resolved open path %q escapes input root %q", resolved, trimmedRoot)
	}
	return resolved, nil
}

// ResolveOpenFilePath maps a disc/file source path to the raw path expected by apCallOpenFile
// without any "file:" or "iso:" URI prefix.
func ResolveOpenFilePath(sourcePath string) (string, error) {
	trimmed := stripMakeMKVPrefix(strings.TrimSpace(sourcePath))
	if trimmed == "" {
		return "", errors.New("source path is required")
	}

	cleaned := filepath.Clean(trimmed)
	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".iso", ".mkv":
		return cleaned, nil
	case ".mpls":
		bdmvDir, err := locateBDMVDirFromMPLS(cleaned)
		if err != nil {
			return "", err
		}
		return locateBDMVEntryFile(bdmvDir)
	}

	base := filepath.Base(cleaned)
	if isDirectEntryFile(base) {
		return cleaned, nil
	}

	if strings.EqualFold(base, "BDMV") {
		if resolved, err := locateBDMVEntryFile(cleaned); err == nil {
			return resolved, nil
		}
		if subBDMV, ok := findChildDirCaseInsensitive(cleaned, "BDMV"); ok {
			return locateBDMVEntryFile(subBDMV)
		}
		return "", fmt.Errorf("locate BDMV entry file in %q: %w", cleaned, os.ErrNotExist)
	}

	if subBDMV, ok := findChildDirCaseInsensitive(cleaned, "BDMV"); ok {
		return locateBDMVEntryFile(subBDMV)
	}

	return "", fmt.Errorf("BDMV directory not found under %q: %w", cleaned, os.ErrNotExist)
}

func stripMakeMKVPrefix(value string) string {
	lower := strings.ToLower(value)
	switch {
	case strings.HasPrefix(lower, "file:"):
		return strings.TrimSpace(value[len("file:"):])
	case strings.HasPrefix(lower, "iso:"):
		return strings.TrimSpace(value[len("iso:"):])
	default:
		return value
	}
}

func isDirectEntryFile(base string) bool {
	for _, candidate := range []string{"index.bdmv", "INDEX.BDM", "MovieObject.bdmv", "MOVIEOBJ.BDM", "VIDEO_TS.IFO"} {
		if strings.EqualFold(base, candidate) {
			return true
		}
	}
	return false
}

func locateBDMVDirFromMPLS(mplsPath string) (string, error) {
	dir := filepath.Dir(mplsPath)
	for {
		if strings.EqualFold(filepath.Base(dir), "BDMV") {
			return dir, nil
		}
		if subBDMV, ok := findChildDirCaseInsensitive(dir, "BDMV"); ok {
			return subBDMV, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("BDMV directory not found for playlist %q: %w", mplsPath, os.ErrNotExist)
}

func locateBDMVEntryFile(bdmvDir string) (string, error) {
	if resolved, ok := findFileCaseInsensitive(bdmvDir, bdmvEntryCandidates); ok {
		return resolved, nil
	}
	if backupDir, ok := findChildDirCaseInsensitive(bdmvDir, "BACKUP"); ok {
		if resolved, ok := findFileCaseInsensitive(backupDir, bdmvBackupCandidates); ok {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("BDMV entry file not found in %q: %w", bdmvDir, os.ErrNotExist)
}

func findChildDirCaseInsensitive(parent, target string) (string, bool) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.Name() == target && isDirEntryOrSymlinkDir(parent, entry) {
			return filepath.Join(parent, entry.Name()), true
		}
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), target) && isDirEntryOrSymlinkDir(parent, entry) {
			return filepath.Join(parent, entry.Name()), true
		}
	}
	return "", false
}

func findFileCaseInsensitive(dir string, candidates []string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, candidate := range candidates {
		for _, entry := range entries {
			if entry.Name() == candidate && isRegularOrSymlinkFile(dir, entry) {
				return filepath.Join(dir, entry.Name()), true
			}
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), candidate) && isRegularOrSymlinkFile(dir, entry) {
				return filepath.Join(dir, entry.Name()), true
			}
		}
	}
	return "", false
}

func isDirEntryOrSymlinkDir(parent string, entry os.DirEntry) bool {
	if entry.IsDir() {
		return true
	}
	if entry.Type()&os.ModeSymlink != 0 {
		info, err := os.Stat(filepath.Join(parent, entry.Name()))
		return err == nil && info.IsDir()
	}
	return false
}

func isRegularOrSymlinkFile(parent string, entry os.DirEntry) bool {
	if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
		return true
	}
	if entry.Type()&os.ModeSymlink != 0 {
		info, err := os.Stat(filepath.Join(parent, entry.Name()))
		return err == nil && !info.IsDir()
	}
	return false
}

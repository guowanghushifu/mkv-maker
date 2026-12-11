package media

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type SourceType string

const (
	SourceBDMV SourceType = "bdmv"
	SourceISO  SourceType = "iso"
)

type SourceEntry struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Path       string     `json:"path"`
	Type       SourceType `json:"type"`
	Size       int64      `json:"size"`
	ModifiedAt time.Time  `json:"modifiedAt"`
}

type Scanner struct {
}

func NewScanner() *Scanner {
	return &Scanner{}
}

func (s *Scanner) Scan(root string) ([]SourceEntry, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}

	if isBDMVRootWithinRoot(realRoot, root) {
		info, err := os.Stat(root)
		if err != nil {
			return nil, err
		}
		size, err := directorySize(root)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(filepath.Clean(root))
		return []SourceEntry{{
			ID:         filepath.ToSlash(name),
			Name:       name,
			Path:       root,
			Type:       SourceBDMV,
			Size:       size,
			ModifiedAt: info.ModTime(),
		}}, nil
	}

	var out []SourceEntry
	visited := make(map[string]struct{})
	if err := s.scanDir(root, realRoot, root, true, visited, &out); err != nil {
		return nil, err
	}

	slices.SortFunc(out, func(a, b SourceEntry) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		default:
			return 0
		}
	})

	return out, nil
}

// Lookup resolves a single source entry by its relative ID without walking the entire root.
func (s *Scanner) Lookup(root, id string) (SourceEntry, bool, error) {
	if _, err := os.Stat(root); err != nil {
		return SourceEntry{}, false, err
	}

	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == "." || trimmed == ".." || strings.ContainsRune(trimmed, '\x00') {
		return SourceEntry{}, false, nil
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || filepath.IsAbs(trimmed) {
		return SourceEntry{}, false, nil
	}

	normalizedSlash := strings.ReplaceAll(trimmed, `\`, "/")
	cleanedRel := filepath.Clean(filepath.FromSlash(normalizedSlash))
	if cleanedRel == "." || cleanedRel == ".." || strings.HasPrefix(cleanedRel, ".."+string(filepath.Separator)) {
		return SourceEntry{}, false, nil
	}

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return SourceEntry{}, false, err
	}

	if isBDMVRootWithinRoot(realRoot, root) {
		rootName := filepath.Base(filepath.Clean(root))
		if cleanedRel == rootName {
			info, err := os.Stat(root)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return SourceEntry{}, false, nil
				}
				return SourceEntry{}, false, err
			}
			return SourceEntry{
				ID:         filepath.ToSlash(rootName),
				Name:       rootName,
				Path:       root,
				Type:       SourceBDMV,
				ModifiedAt: info.ModTime(),
			}, true, nil
		}
	}

	candidate := filepath.Join(root, cleanedRel)
	info, err := os.Stat(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SourceEntry{}, false, nil
		}
		return SourceEntry{}, false, err
	}

	realCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SourceEntry{}, false, nil
		}
		return SourceEntry{}, false, err
	}
	if !isRelContained(realRoot, realCandidate) {
		return SourceEntry{}, false, nil
	}

	canonicalID := filepath.ToSlash(cleanedRel)
	if info.IsDir() {
		if !isBDMVRootWithinRoot(realRoot, candidate) {
			return SourceEntry{}, false, nil
		}
		return SourceEntry{
			ID:         canonicalID,
			Name:       filepath.Base(candidate),
			Path:       candidate,
			Type:       SourceBDMV,
			ModifiedAt: info.ModTime(),
		}, true, nil
	}

	if info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(candidate), ".iso") {
		return SourceEntry{
			ID:         canonicalID,
			Name:       strings.TrimSuffix(filepath.Base(candidate), filepath.Ext(candidate)),
			Path:       candidate,
			Type:       SourceISO,
			Size:       info.Size(),
			ModifiedAt: info.ModTime(),
		}, true, nil
	}

	return SourceEntry{}, false, nil
}

func (s *Scanner) scanDir(root, realRoot, dir string, isRoot bool, visited map[string]struct{}, out *[]SourceEntry) error {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if isRoot {
			return err
		}
		log.Printf("scanner: skipping directory %s: %v", dir, err)
		return nil
	}
	if !isRoot && !isRelContained(realRoot, realDir) {
		log.Printf("scanner: skipping directory outside input root %s -> %s", dir, realDir)
		return nil
	}
	if _, seen := visited[realDir]; seen {
		return nil
	}
	visited[realDir] = struct{}{}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if isRoot {
			return err
		}
		log.Printf("scanner: skipping unreadable directory %s: %v", dir, err)
		return nil
	}

	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 && !isPathWithinRealRoot(realRoot, path) {
			log.Printf("scanner: skipping symlink outside input root %s", path)
			continue
		}
		isDir, info, ok := inspectDirEntry(path, entry)
		if !ok {
			continue
		}

		if isDir {
			if isBDMVRoot(path) {
				if !isBDMVRootWithinRoot(realRoot, path) {
					log.Printf("scanner: skipping BDMV directory with external symlink target %s", path)
					continue
				}
				realDiscDir, err := filepath.EvalSymlinks(path)
				if err == nil {
					if _, seen := visited[realDiscDir]; seen {
						continue
					}
					visited[realDiscDir] = struct{}{}
				}
				size, err := directorySize(path)
				if err != nil {
					log.Printf("scanner: skipping BDMV directory %s: %v", path, err)
					continue
				}
				*out = append(*out, SourceEntry{
					ID:         stableSourceID(root, path),
					Name:       filepath.Base(path),
					Path:       path,
					Type:       SourceBDMV,
					Size:       size,
					ModifiedAt: info.ModTime(),
				})
				continue
			}
			if err := s.scanDir(root, realRoot, path, false, visited, out); err != nil {
				return err
			}
			continue
		}

		if !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".iso") {
			continue
		}
		*out = append(*out, SourceEntry{
			ID:         stableSourceID(root, path),
			Name:       strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
			Path:       path,
			Type:       SourceISO,
			Size:       info.Size(),
			ModifiedAt: info.ModTime(),
		})
	}

	return nil
}

func inspectDirEntry(path string, entry os.DirEntry) (bool, os.FileInfo, bool) {
	if entry.Type()&os.ModeSymlink != 0 {
		info, err := os.Stat(path)
		if err != nil {
			log.Printf("scanner: skipping symlink %s: %v", path, err)
			return false, nil, false
		}
		return info.IsDir(), info, true
	}
	info, err := entry.Info()
	if err != nil {
		log.Printf("scanner: skipping entry %s: %v", path, err)
		return false, nil, false
	}
	return info.IsDir(), info, true
}

func stableSourceID(root, path string) string {
	if root != "" {
		if rel, err := filepath.Rel(root, path); err == nil {
			if rel != "." && rel != "" {
				return filepath.ToSlash(filepath.Clean(rel))
			}
		}
	}
	return filepath.ToSlash(filepath.Base(path))
}

func isBDMVRoot(path string) bool {
	bdmvDir, ok := findChildDirCaseInsensitive(path, "BDMV")
	if !ok {
		return false
	}
	if _, ok := findChildDirCaseInsensitive(bdmvDir, "PLAYLIST"); ok {
		return true
	}
	for _, candidate := range []string{"index.bdmv", "INDEX.BDM"} {
		if hasChildFileCaseInsensitive(bdmvDir, candidate) {
			return true
		}
	}
	return false
}

func findChildDirCaseInsensitive(parent, target string) (string, bool) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.Name() == target && isEntryDirOrSymlinkDir(parent, entry) {
			return filepath.Join(parent, entry.Name()), true
		}
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), target) && isEntryDirOrSymlinkDir(parent, entry) {
			return filepath.Join(parent, entry.Name()), true
		}
	}
	return "", false
}

func isBDMVRootWithinRoot(realRoot, path string) bool {
	bdmvDir, ok := findChildDirCaseInsensitive(path, "BDMV")
	if !ok || !isPathWithinRealRoot(realRoot, bdmvDir) {
		return false
	}
	hasMarker := false
	if playlistDir, ok := findChildDirCaseInsensitive(bdmvDir, "PLAYLIST"); ok {
		if !isPathWithinRealRoot(realRoot, playlistDir) {
			return false
		}
		hasMarker = true
	}
	for _, candidate := range []string{"index.bdmv", "INDEX.BDM"} {
		if filePath, ok := findChildFileCaseInsensitive(bdmvDir, candidate); ok {
			if !isPathWithinRealRoot(realRoot, filePath) {
				return false
			}
			hasMarker = true
		}
	}
	return hasMarker
}

func isPathWithinRealRoot(realRoot, candidate string) bool {
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return false
	}
	return isRelContained(realRoot, realTarget)
}

func isRelContained(realRoot, realTarget string) bool {
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func findChildFileCaseInsensitive(parent, target string) (string, bool) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), target) {
			candidate := filepath.Join(parent, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(candidate)
				if err == nil && !info.IsDir() {
					return candidate, true
				}
				return "", false
			}
			if !entry.IsDir() {
				return candidate, true
			}
		}
	}
	return "", false
}

func hasChildFileCaseInsensitive(parent, target string) bool {
	_, ok := findChildFileCaseInsensitive(parent, target)
	return ok
}

func isEntryDirOrSymlinkDir(parent string, entry os.DirEntry) bool {
	if entry.IsDir() {
		return true
	}
	if entry.Type()&os.ModeSymlink != 0 {
		info, err := os.Stat(filepath.Join(parent, entry.Name()))
		return err == nil && info.IsDir()
	}
	return false
}

func directorySize(root string) (int64, error) {
	var size int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			log.Printf("scanner: skipping %s while calculating size: %v", path, walkErr)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			log.Printf("scanner: skipping %s while stating size: %v", path, err)
			return nil
		}
		size += info.Size()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return size, nil
}

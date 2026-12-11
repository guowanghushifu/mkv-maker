package media

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScannerFindsBDMVFoldersOnly(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "DiscA", "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "DiscA", "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "DiscA", "BDMV", "PLAYLIST", "00000.mpls"), []byte("playlist"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}

	var bdmvSize int64 = -1
	for _, item := range items {
		if item.Type == SourceBDMV {
			bdmvSize = item.Size
			break
		}
	}
	if bdmvSize == -1 {
		t.Fatal("expected BDMV source in scan results")
	}
	if bdmvSize <= 0 {
		t.Fatalf("expected BDMV source size to be > 0, got %d", bdmvSize)
	}
}

func TestScannerFindsBDMVFoldersInNestedSubdirectories(t *testing.T) {
	root := t.TempDir()
	discPath := filepath.Join(root, "iso", "Furious Seven")
	if err := os.MkdirAll(filepath.Join(discPath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(discPath, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(discPath, "BDMV", "PLAYLIST", "00801.mpls"), []byte("playlist"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].Path != discPath {
		t.Fatalf("expected nested disc path %q, got %q", discPath, items[0].Path)
	}
	if items[0].Name != "Furious Seven" {
		t.Fatalf("expected nested disc name %q, got %q", "Furious Seven", items[0].Name)
	}
}

func TestScannerDoesNotReturnNestedBDMVInsideRecognizedRoot(t *testing.T) {
	root := t.TempDir()
	parentDiscPath := filepath.Join(root, "DiscA")
	if err := os.MkdirAll(filepath.Join(parentDiscPath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDiscPath, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDiscPath, "BDMV", "PLAYLIST", "00000.mpls"), []byte("playlist"), 0o644); err != nil {
		t.Fatal(err)
	}

	nestedDiscPath := filepath.Join(parentDiscPath, "nested-copy")
	if err := os.MkdirAll(filepath.Join(nestedDiscPath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDiscPath, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDiscPath, "BDMV", "PLAYLIST", "00001.mpls"), []byte("playlist"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected only top-level recognized root, got %d items", len(items))
	}
	if items[0].Path != parentDiscPath {
		t.Fatalf("expected top-level disc path %q, got %q", parentDiscPath, items[0].Path)
	}
}

func TestScannerFindsISOFiles(t *testing.T) {
	root := t.TempDir()
	isoPath := filepath.Join(root, "movies", "Nightcrawler.iso")
	if err := os.MkdirAll(filepath.Dir(isoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 || items[0].Type != SourceISO {
		t.Fatalf("expected one ISO item, got %+v", items)
	}
	if items[0].Name != "Nightcrawler" {
		t.Fatalf("expected ISO name Nightcrawler, got %q", items[0].Name)
	}
}

func TestScannerIncludesISOFilesWithoutFeatureFlags(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "DiscA.iso"), []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 || items[0].Type != SourceISO {
		t.Fatalf("expected ISO item without feature flags, got %+v", items)
	}
}

func TestScannerGivesDistinctIDsToISOFilesWithSameBasename(t *testing.T) {
	root := t.TempDir()
	isoOne := filepath.Join(root, "dir1", "Movie.iso")
	isoTwo := filepath.Join(root, "dir2", "Movie.iso")
	for _, path := range []string{isoOne, isoTwo} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("iso"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 ISO items, got %+v", items)
	}

	expectedIDs := map[string]string{
		filepath.ToSlash(filepath.Join("dir1", "Movie.iso")): isoOne,
		filepath.ToSlash(filepath.Join("dir2", "Movie.iso")): isoTwo,
	}
	for _, item := range items {
		if item.Type != SourceISO {
			t.Fatalf("expected ISO source, got %+v", item)
		}
		expectedPath, ok := expectedIDs[item.ID]
		if !ok {
			t.Fatalf("unexpected ISO ID %q, got %+v", item.ID, items)
		}
		if item.Path != expectedPath {
			t.Fatalf("expected ISO ID %q to map to path %q, got %q", item.ID, expectedPath, item.Path)
		}
		delete(expectedIDs, item.ID)
	}
	if len(expectedIDs) != 0 {
		t.Fatalf("missing expected ISO IDs, got %+v", items)
	}
}

func TestScannerFindsRootAndNestedISOFilesInSameInputTree(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "bd_input")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}

	rootISO := filepath.Join(root, "Batman.Begins.2005.V4.2160p.UHD-Athena@HDSky.iso")
	nestedISO := filepath.Join(
		root,
		"蝙蝠侠：侠影之谜.Batman.Begins.2005.V4.2160p.UHD.Blu-ray.HDR10.HEVC.DTS-HD.MA5.1-Athena@HDSky",
		"Batman.Begins.2005.V4.2160p.UHD-Athena@HDSky.iso",
	)
	if err := os.WriteFile(rootISO, []byte("root iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(nestedISO), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nestedISO, []byte("nested iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}

	found := map[string]bool{}
	for _, item := range items {
		if item.Type != SourceISO {
			continue
		}
		found[item.Path] = true
	}

	if len(found) != 2 {
		t.Fatalf("expected 2 ISO items, got %+v", items)
	}
	if !found[rootISO] {
		t.Fatalf("expected root-level ISO path %q in scan results, got %+v", rootISO, items)
	}
	if !found[nestedISO] {
		t.Fatalf("expected nested ISO path %q in scan results, got %+v", nestedISO, items)
	}
}

func TestScannerFindsMultipleRootLevelISOFiles(t *testing.T) {
	root := t.TempDir()
	isoPaths := []string{
		filepath.Join(root, "SGNB170.iso"),
		filepath.Join(root, "SGNB171.iso"),
		filepath.Join(root, "SGNB172.iso"),
	}
	for _, path := range isoPaths {
		if err := os.WriteFile(path, []byte("iso"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != len(isoPaths) {
		t.Fatalf("expected %d ISO items, got %+v", len(isoPaths), items)
	}

	found := make(map[string]string, len(items))
	for _, item := range items {
		if item.Type != SourceISO {
			t.Fatalf("expected ISO source, got %+v", item)
		}
		found[item.Path] = item.Name
	}
	for _, path := range isoPaths {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if found[path] != name {
			t.Fatalf("expected ISO path %q to map to name %q, got %+v", path, name, items)
		}
	}
}

func TestScannerGivesDistinctIDsToBDMVFoldersWithSameBasename(t *testing.T) {
	root := t.TempDir()
	discOne := filepath.Join(root, "dir1", "DiscA")
	discTwo := filepath.Join(root, "dir2", "DiscA")
	for _, discPath := range []string{discOne, discTwo} {
		if err := os.MkdirAll(filepath.Join(discPath, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(discPath, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 BDMV items, got %+v", items)
	}

	expectedIDs := map[string]string{
		"dir1/DiscA": discOne,
		"dir2/DiscA": discTwo,
	}
	for _, item := range items {
		if item.Type != SourceBDMV {
			t.Fatalf("expected BDMV source, got %+v", item)
		}
		expectedPath, ok := expectedIDs[item.ID]
		if !ok {
			t.Fatalf("unexpected BDMV ID %q, got %+v", item.ID, items)
		}
		if item.Path != expectedPath {
			t.Fatalf("expected BDMV ID %q to map to path %q, got %q", item.ID, expectedPath, item.Path)
		}
		delete(expectedIDs, item.ID)
	}
	if len(expectedIDs) != 0 {
		t.Fatalf("missing expected BDMV IDs, got %+v", items)
	}
}

func TestScannerPreservesSpecialCharactersInSourceIDs(t *testing.T) {
	root := t.TempDir()
	bdmvDir := filepath.Join(root, "2024", "Disc #1? 100% 中文")
	isoFile := filepath.Join(root, "sub", "Movie #1?.iso")
	if err := os.MkdirAll(filepath.Join(bdmvDir, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdmvDir, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(isoFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoFile, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %+v", items)
	}

	expectedIDs := map[string]string{
		"2024/Disc #1? 100% 中文": bdmvDir,
		"sub/Movie #1?.iso":      isoFile,
	}
	for _, item := range items {
		expectedPath, ok := expectedIDs[item.ID]
		if !ok {
			t.Fatalf("unexpected source ID %q, got %+v", item.ID, items)
		}
		if item.Path != expectedPath {
			t.Fatalf("expected source ID %q to map to path %q, got %q", item.ID, expectedPath, item.Path)
		}
		delete(expectedIDs, item.ID)
	}
	if len(expectedIDs) != 0 {
		t.Fatalf("missing expected IDs %+v", expectedIDs)
	}
}

func TestScannerSkipsUnreadableSubdirectoryAndDanglingSymlink(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0000 permission test is ineffective when running as root")
	}

	root := t.TempDir()
	goodISO := filepath.Join(root, "Good.iso")
	if err := os.WriteFile(goodISO, []byte("iso-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing.iso"), filepath.Join(root, "Dangling.iso")); err != nil {
		t.Fatal(err)
	}
	lockedDir := filepath.Join(root, "@eaDir")
	if err := os.MkdirAll(lockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Chmod(lockedDir, 0o755)
	}()

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("expected Scan to skip unreadable subdir and dangling symlink, got error: %v", err)
	}
	if len(items) != 1 || items[0].ID != "Good.iso" {
		t.Fatalf("expected only Good.iso, got %+v", items)
	}
}

func TestScannerSupportsSymlinksCycleProtectionCaseInsensitiveBDMVAndRootBDMV(t *testing.T) {
	t.Run("symlinked disc and cycle protection", func(t *testing.T) {
		root := t.TempDir()
		realDir := filepath.Join(root, "library")
		discDir := filepath.Join(realDir, "DiscLower")
		if err := os.MkdirAll(filepath.Join(discDir, "bdmv"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(discDir, "bdmv", "INDEX.BDM"), []byte("idx"), 0o644); err != nil {
			t.Fatal(err)
		}
		realISO := filepath.Join(realDir, "Film.iso")
		if err := os.WriteFile(realISO, []byte("123456"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Symlink ISO and directory cycle back to root.
		if err := os.Symlink(realISO, filepath.Join(root, "AliasFilm.iso")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(root, filepath.Join(realDir, "loop")); err != nil {
			t.Fatal(err)
		}

		scanner := NewScanner()
		items, err := scanner.Scan(root)
		if err != nil {
			t.Fatalf("Scan returned error: %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("expected 3 items (1 BDMV + 2 ISOs without infinite loop), got %+v", items)
		}

		var foundAlias bool
		var foundLowerBDMV bool
		for _, item := range items {
			if item.ID == "AliasFilm.iso" && item.Size == 6 && item.Type == SourceISO {
				foundAlias = true
			}
			if item.ID == "library/DiscLower" && item.Type == SourceBDMV {
				foundLowerBDMV = true
			}
		}
		if !foundAlias || !foundLowerBDMV {
			t.Fatalf("expected symlinked ISO with target size and case-insensitive BDMV, got %+v", items)
		}
	})

	t.Run("root directory itself is BDMV", func(t *testing.T) {
		parent := t.TempDir()
		discRoot := filepath.Join(parent, "SoloDisc")
		if err := os.MkdirAll(filepath.Join(discRoot, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(discRoot, "BDMV", "index.bdmv"), []byte("idx"), 0o644); err != nil {
			t.Fatal(err)
		}

		scanner := NewScanner()
		items, err := scanner.Scan(discRoot)
		if err != nil {
			t.Fatalf("Scan returned error: %v", err)
		}
		if len(items) != 1 || items[0].ID != "SoloDisc" || items[0].Path != discRoot {
			t.Fatalf("expected SoloDisc root entry, got %+v", items)
		}

		lookedUp, ok, err := scanner.Lookup(discRoot, "SoloDisc")
		if err != nil || !ok || lookedUp.Path != discRoot {
			t.Fatalf("Lookup(root-bdmv) = (%+v, %v, %v)", lookedUp, ok, err)
		}
	})
}

func TestScannerLookupResolvesValidEntriesAndRejectsInvalid(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideISO := filepath.Join(outside, "secret.iso")
	if err := os.WriteFile(outsideISO, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideISO, filepath.Join(root, "escape.iso")); err != nil {
		t.Fatal(err)
	}

	discDir := filepath.Join(root, "sub", "DiscA")
	if err := os.MkdirAll(filepath.Join(discDir, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "emptyDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	isoPath := filepath.Join(root, "sub", "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()

	if got, ok, err := scanner.Lookup(root, "sub/DiscA"); err != nil || !ok || got.Type != SourceBDMV || got.Path != discDir {
		t.Fatalf("Lookup BDMV = (%+v, %v, %v)", got, ok, err)
	}
	if got, ok, err := scanner.Lookup(root, "sub/Movie.iso"); err != nil || !ok || got.Type != SourceISO || got.Path != isoPath {
		t.Fatalf("Lookup ISO = (%+v, %v, %v)", got, ok, err)
	}
	for _, invalidID := range []string{"", ".", "..", "../escape.iso", "sub/../emptyDir", "escape.iso", "missing.iso", "/etc/passwd"} {
		if got, ok, err := scanner.Lookup(root, invalidID); err != nil || ok {
			t.Fatalf("expected Lookup(%q) to return not found, got (%+v, %v, %v)", invalidID, got, ok, err)
		}
	}
}

func TestScannerSkipsExternalSymlinksInScanAndLookup(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	// Valid in-root ISO
	validISO := filepath.Join(root, "Valid.iso")
	if err := os.WriteFile(validISO, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Escaping ISO symlink
	outsideISO := filepath.Join(outside, "Secret.iso")
	if err := os.WriteFile(outsideISO, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideISO, filepath.Join(root, "EscapeISO.iso")); err != nil {
		t.Fatal(err)
	}

	// Escaping directory symlink containing a BDMV tree
	outsideDisc := filepath.Join(outside, "OutsideDisc")
	if err := os.MkdirAll(filepath.Join(outsideDisc, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDisc, "BDMV", "index.bdmv"), []byte("idx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDisc, filepath.Join(root, "EscapeDir")); err != nil {
		t.Fatal(err)
	}

	// In-root disc dir whose BDMV/index.bdmv or BDMV/PLAYLIST points outside root
	trapDisc := filepath.Join(root, "TrapDisc")
	if err := os.MkdirAll(filepath.Join(trapDisc, "BDMV"), 0o755); err != nil {
		t.Fatal(err)
	}
	outsideIndex := filepath.Join(outside, "index.bdmv")
	if err := os.WriteFile(outsideIndex, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideIndex, filepath.Join(trapDisc, "BDMV", "index.bdmv")); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner()
	items, err := scanner.Scan(root)
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}
	if len(items) != 1 || items[0].ID != "Valid.iso" {
		t.Fatalf("expected only Valid.iso when escaping symlinks exist, got %+v", items)
	}

	for _, id := range []string{"EscapeISO.iso", "EscapeDir", "TrapDisc"} {
		if got, ok, err := scanner.Lookup(root, id); err != nil || ok {
			t.Fatalf("expected Lookup(%q) to reject escaping symlink, got (%+v, %v, %v)", id, got, ok, err)
		}
	}
}

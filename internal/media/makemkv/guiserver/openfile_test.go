package guiserver

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveOpenFilePathISOAndMKV(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{filepath.Join("movies", "sub", "..", "disc.iso"), filepath.Join("movies", "disc.iso")},
		{filepath.Join("movies", "DISC.ISO"), filepath.Join("movies", "DISC.ISO")},
		{filepath.Join("movies", "sample.mkv"), filepath.Join("movies", "sample.mkv")},
		{"file:" + filepath.Join("movies", "disc.iso"), filepath.Join("movies", "disc.iso")},
		{"iso:" + filepath.Join("movies", "disc.iso"), filepath.Join("movies", "disc.iso")},
	}

	for _, tc := range cases {
		got, err := ResolveOpenFilePath(tc.in)
		if err != nil {
			t.Fatalf("ResolveOpenFilePath(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ResolveOpenFilePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.HasPrefix(strings.ToLower(got), "file:") || strings.HasPrefix(strings.ToLower(got), "iso:") {
			t.Fatalf("ResolveOpenFilePath(%q) returned unexpected prefix: %q", tc.in, got)
		}
	}
}

func TestResolveOpenFilePathBDMVFallbackOrderAndInputs(t *testing.T) {
	createFile := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("BDMV"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Build full fallback hierarchy and peel off highest-priority files one by one.
	root := t.TempDir()
	bdmvDir := filepath.Join(root, "bdmv") // test case-insensitive BDMV dir name
	playlistPath := filepath.Join(bdmvDir, "PLAYLIST", "00800.mpls")
	createFile(t, playlistPath)

	order := []string{
		filepath.Join(bdmvDir, "index.bdmv"),
		filepath.Join(bdmvDir, "INDEX.BDM"),
		filepath.Join(bdmvDir, "MovieObject.bdmv"),
		filepath.Join(bdmvDir, "MOVIEOBJ.BDM"),
		filepath.Join(bdmvDir, "backup", "index.bdmv"),
		filepath.Join(bdmvDir, "backup", "MovieObject.bdmv"),
	}
	for _, p := range order {
		createFile(t, p)
	}

	for idx, want := range order {
		// On case-insensitive filesystems (Windows), index.bdmv and INDEX.BDM differ by extension so all 6 are distinct!
		for _, input := range []string{root, bdmvDir, playlistPath} {
			got, err := ResolveOpenFilePath(input)
			if err != nil {
				t.Fatalf("step %d input %q error: %v", idx, input, err)
			}
			if !strings.EqualFold(got, want) {
				t.Fatalf("step %d input %q = %q, want %q", idx, input, got, want)
			}
		}
		if err := os.Remove(want); err != nil {
			t.Fatal(err)
		}
	}

	// Once all candidates are removed, ResolveOpenFilePath returns os.ErrNotExist.
	if _, err := ResolveOpenFilePath(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist when no BDMV entry exists, got %v", err)
	}
}

func TestResolveOpenFilePathErrors(t *testing.T) {
	if _, err := ResolveOpenFilePath("   "); err == nil {
		t.Fatal("expected error for empty sourcePath")
	}
	missing := filepath.Join(t.TempDir(), "no-bdmv-here")
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveOpenFilePath(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for missing BDMV dir, got %v", err)
	}
}

func TestResolveOpenFilePathWithinRootRejectsSymlinkEscape(t *testing.T) {
	inputRoot := t.TempDir()
	outsideRoot := t.TempDir()

	outsideIndex := filepath.Join(outsideRoot, "index.bdmv")
	if err := os.WriteFile(outsideIndex, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}

	discDir := filepath.Join(inputRoot, "Disc")
	if err := os.MkdirAll(filepath.Join(discDir, "BDMV"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideIndex, filepath.Join(discDir, "BDMV", "index.bdmv")); err != nil {
		t.Fatal(err)
	}

	if _, err := ResolveOpenFilePathWithinRoot(inputRoot, discDir); err == nil {
		t.Fatal("expected ResolveOpenFilePathWithinRoot to reject escaping index.bdmv symlink")
	}

	// Valid in-root BDMV resolves cleanly.
	safeDisc := filepath.Join(inputRoot, "SafeDisc")
	if err := os.MkdirAll(filepath.Join(safeDisc, "BDMV"), 0o755); err != nil {
		t.Fatal(err)
	}
	safeIndex := filepath.Join(safeDisc, "BDMV", "index.bdmv")
	if err := os.WriteFile(safeIndex, []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveOpenFilePathWithinRoot(inputRoot, safeDisc)
	if err != nil {
		t.Fatalf("expected in-root ResolveOpenFilePathWithinRoot to succeed, got %v", err)
	}
	if got != safeIndex {
		t.Fatalf("got %q, want %q", got, safeIndex)
	}
}

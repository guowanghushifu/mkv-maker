package handlers

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateNewOutputPathWithinRootAllowsMissingLeafWithinRoot(t *testing.T) {
	outputRoot := t.TempDir()
	candidate := filepath.Join(outputRoot, "Disc.mkv")

	if err := validateNewOutputPathWithinRoot(outputRoot, candidate, false); err != nil {
		t.Fatalf("expected missing in-root output path to be allowed, got %v", err)
	}
}

func TestValidateNewOutputPathWithinRootRejectsExistingSymlinkLeaf(t *testing.T) {
	outputRoot := t.TempDir()
	outsideRoot := t.TempDir()
	linkPath := filepath.Join(outputRoot, "Disc.mkv")

	if err := os.Symlink(filepath.Join(outsideRoot, "escape.mkv"), linkPath); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}

	if err := validateNewOutputPathWithinRoot(outputRoot, linkPath, true); err == nil {
		t.Fatal("expected existing symlink output path to be rejected")
	}
}

func TestValidateNewOutputPathWithinRootHandlesExistingRegularFile(t *testing.T) {
	outputRoot := t.TempDir()
	candidate := filepath.Join(outputRoot, "Disc.mkv")

	if err := os.WriteFile(candidate, []byte("old"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	err := validateNewOutputPathWithinRoot(outputRoot, candidate, false)
	if !errors.Is(err, errOutputFileExists) {
		t.Fatalf("expected errOutputFileExists when allowOverwrite=false, got %v", err)
	}

	if err := validateNewOutputPathWithinRoot(outputRoot, candidate, true); err != nil {
		t.Fatalf("expected existing regular output file to be allowed when allowOverwrite=true, got %v", err)
	}
}

func TestIsPathWithinRootChecksExistingLeafSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	outsideFile := filepath.Join(outside, "secret.iso")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(root, "escape.iso")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Fatal(err)
	}
	if isPathWithinRoot(root, escapeLink) {
		t.Fatalf("expected existing leaf symlink pointing outside root (%s) to be rejected", escapeLink)
	}

	insideFile := filepath.Join(root, "real.iso")
	if err := os.WriteFile(insideFile, []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	insideLink := filepath.Join(root, "alias.iso")
	if err := os.Symlink(insideFile, insideLink); err != nil {
		t.Fatal(err)
	}
	if !isPathWithinRoot(root, insideLink) {
		t.Fatalf("expected existing leaf symlink pointing inside root (%s) to be allowed", insideLink)
	}
}

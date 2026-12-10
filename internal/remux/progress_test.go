package remux

import (
	"strings"
	"testing"
)

func TestFormatCommandPreviewRendersReadableMultiLineCommand(t *testing.T) {
	got := FormatCommandPreview("makemkvcon guiserver A0001+std", []string{
		"--open", "/bd_input/Nightcrawler/BDMV/index.bdmv",
		"--playlist", "00003.MPLS",
		"--output", "/remux/Nightcrawler.mkv",
		"+ mkvpropedit zh-Hans",
	})

	if !strings.HasPrefix(got, "makemkvcon guiserver A0001+std\n") {
		t.Fatalf("expected preview to start with guiserver header, got %q", got)
	}
	if !strings.Contains(got, "\n  --open /bd_input/Nightcrawler/BDMV/index.bdmv\n") {
		t.Fatalf("expected open option and value on one line, got %q", got)
	}
	if !strings.Contains(got, "\n  --playlist 00003.MPLS\n") {
		t.Fatalf("expected playlist option and value on one line, got %q", got)
	}
	if !strings.Contains(got, "\n  --output /remux/Nightcrawler.mkv\n") {
		t.Fatalf("expected output option and value on one line, got %q", got)
	}
	if !strings.HasSuffix(got, "\n  + mkvpropedit zh-Hans") {
		t.Fatalf("expected mkvpropedit hint on its own line, got %q", got)
	}
}

func TestFormatCommandPreviewKeepsProvidedBinaryName(t *testing.T) {
	got := FormatCommandPreview("/opt/makemkv/bin/makemkvcon", []string{"--output", "/remux/out.mkv"})
	if !strings.HasPrefix(got, "/opt/makemkv/bin/makemkvcon\n") {
		t.Fatalf("expected preview to keep provided binary name, got %q", got)
	}
}

func TestFormatCommandPreviewDefaultsEmptyBinaryToMakeMKVCon(t *testing.T) {
	got := FormatCommandPreview("   ", []string{"--output", "/remux/out.mkv"})
	if !strings.HasPrefix(got, "makemkvcon\n") {
		t.Fatalf("expected empty binary to default to makemkvcon, got %q", got)
	}
}

func TestScaleDirectProgressScalesAndClampsBounds(t *testing.T) {
	tests := []struct {
		name    string
		current int
		total   int
		want    int
	}{
		{name: "zero current", current: 0, total: 65536, want: 0},
		{name: "half of 65536", current: 32768, total: 65536, want: 50},
		{name: "quarter of 65536", current: 16384, total: 65536, want: 25},
		{name: "three quarters of 65536", current: 49152, total: 65536, want: 75},
		{name: "full 65536", current: 65536, total: 65536, want: 100},
		{name: "just under one percent", current: 655, total: 65536, want: 0},
		{name: "just at one percent", current: 656, total: 65536, want: 1},
		{name: "above total clamps to 100", current: 90000, total: 65536, want: 100},
		{name: "negative current clamps to 0", current: -5, total: 65536, want: 0},
		{name: "zero total returns 0", current: 100, total: 0, want: 0},
		{name: "negative total returns 0", current: 100, total: -10, want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScaleDirectProgress(tc.current, tc.total); got != tc.want {
				t.Fatalf("ScaleDirectProgress(%d, %d) = %d, want %d", tc.current, tc.total, got, tc.want)
			}
		})
	}
}

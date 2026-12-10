package remux

import (
	"io"
	"strings"
	"testing"
)

func TestFormatCommandPreviewRendersReadableMultiLineCommand(t *testing.T) {
	got := FormatCommandPreview("mkvmerge", []string{
		"--output", "/remux/Nightcrawler.mkv",
		"--track-name", "1:English Atmos",
		"--audio-tracks", "2,3",
		"/bd_input/Nightcrawler/BDMV/PLAYLIST/00003.MPLS",
	})

	if !strings.HasPrefix(got, "mkvmerge\n") {
		t.Fatalf("expected preview to start with mkvmerge, got %q", got)
	}
	if !strings.Contains(got, "\n  --output /remux/Nightcrawler.mkv\n") {
		t.Fatalf("expected output option and value on one line, got %q", got)
	}
	if !strings.Contains(got, "\n  --track-name 1:English Atmos\n") {
		t.Fatalf("expected track-name option and value on one line, got %q", got)
	}
	if !strings.Contains(got, "\n  --audio-tracks 2,3\n") {
		t.Fatalf("expected audio-tracks option and value on one line, got %q", got)
	}
	if !strings.Contains(got, "/bd_input/Nightcrawler/BDMV/PLAYLIST/00003.MPLS") {
		t.Fatalf("expected input path in preview, got %q", got)
	}
}

func TestExtractProgressPercentParsesExplicitMkvmmergePercentages(t *testing.T) {
	tests := []struct {
		line string
		want int
		ok   bool
	}{
		{line: "Progress: 42%", want: 42, ok: true},
		{line: "#GUI#progress 77%", want: 77, ok: true},
		{line: "muxing took 3 seconds", want: 0, ok: false},
	}

	for _, tc := range tests {
		got, ok := ExtractProgressPercent(tc.line)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("ExtractProgressPercent(%q) = (%d, %t), want (%d, %t)", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}

func TestFormatCommandPreviewKeepsProvidedBinaryName(t *testing.T) {
	got := FormatCommandPreview("/opt/homebrew/bin/mkvmerge", []string{"--output", "/remux/out.mkv"})
	if !strings.HasPrefix(got, "/opt/homebrew/bin/mkvmerge\n") {
		t.Fatalf("expected preview to keep provided binary name, got %q", got)
	}
}

func TestExtractProgressPercentsFromChunkParsesCarriageReturnAndSplitTokens(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk("", "Progress: 4", false)
	if len(percents) != 0 {
		t.Fatalf("expected no completed percent from partial chunk, got %v", percents)
	}
	if remainder != "Progress: 4" {
		t.Fatalf("expected partial remainder to be kept, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to stay disabled for mkvmerge partial progress")
	}

	percents, remainder, saving = extractProgressPercentsFromChunk(remainder, "2%\r#GUI#progress 77%\r", saving)
	if len(percents) != 2 || percents[0] != 88 || percents[1] != 95 {
		t.Fatalf("expected parsed percents [88 95], got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to stay disabled for mkvmerge progress")
	}
}

func TestStreamOutputEmitsCarriageReturnChunkWithoutNewline(t *testing.T) {
	reader, writer := io.Pipe()
	chunks := make(chan string, 4)
	done := make(chan struct{})

	go func() {
		defer close(done)
		streamOutput(reader, func(chunk string) {
			chunks <- chunk
		})
		close(chunks)
	}()

	if _, err := writer.Write([]byte("Progress: 42%\r")); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	_ = writer.Close()

	var combined string
	for chunk := range chunks {
		combined += chunk
	}
	<-done

	if !strings.Contains(combined, "Progress: 42%\r") {
		t.Fatalf("expected carriage-return progress chunk, got %q", combined)
	}
}

func TestExtractProgressPercentsFromChunkIgnoresMakeMKVProgressBeforeSavingPhase(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk("", "Total progress - 12%\n", false)
	if len(percents) != 0 {
		t.Fatalf("expected no progress before MakeMKV saving phase, got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to remain disabled before MakeMKV saving phase")
	}
}

func TestExtractProgressPercentsFromChunkMapsMakeMKVSavingPhaseToFirstEightyPercent(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk("", "Current action: Saving to MKV file\nTotal progress - 50%\n", false)
	if len(percents) != 1 || percents[0] != 40 {
		t.Fatalf("expected mapped MakeMKV progress [40], got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if !saving {
		t.Fatal("expected saving gate to stay enabled during MakeMKV saving phase")
	}
}

func TestExtractProgressPercentsFromChunkParsesMakeMKVCompositeSavingLine(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk(
		"",
		"Current action: Saving to MKV file\nCurrent progress - 97%  , Total progress - 96%\n",
		false,
	)
	if len(percents) != 1 || percents[0] != 76 {
		t.Fatalf("expected mapped MakeMKV composite progress [76], got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if !saving {
		t.Fatal("expected saving gate to stay enabled after composite MakeMKV progress")
	}
}

func TestExtractProgressPercentsFromChunkIgnoresCompositeMakeMKVProgressBeforeSavingAction(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk(
		"",
		"Current progress - 97%  , Total progress - 96%\n",
		false,
	)
	if len(percents) != 0 {
		t.Fatalf("expected no MakeMKV progress before saving action, got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to remain disabled before saving action")
	}
}

func TestExtractProgressPercentsFromChunkKeepsMakeMKVSavingAcrossChunks(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk(
		"",
		"Current action: Saving to MKV file\n",
		false,
	)
	if len(percents) != 0 {
		t.Fatalf("expected no progress from saving gate chunk, got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder after saving gate chunk, got %q", remainder)
	}
	if !saving {
		t.Fatal("expected saving gate to stay enabled after saving action")
	}

	percents, remainder, saving = extractProgressPercentsFromChunk(
		remainder,
		"Current progress - 2%  , Total progress - 2%\n",
		saving,
	)
	if len(percents) != 1 || percents[0] != 1 {
		t.Fatalf("expected mapped MakeMKV progress [1], got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder after MakeMKV progress line, got %q", remainder)
	}
	if !saving {
		t.Fatal("expected saving gate to remain enabled after MakeMKV progress line")
	}
}

func TestExtractProgressPercentsFromChunkStillIgnoresMakeMKVProgressBeforeSavingAcrossChunks(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk(
		"",
		"Current progress - 2%  , Total progress - 2%\n",
		false,
	)
	if len(percents) != 0 {
		t.Fatalf("expected no progress before saving gate, got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder before saving gate, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to remain disabled before saving action")
	}
}

func TestFormatCommandPreviewUsesProvidedBinaryName(t *testing.T) {
	got := FormatCommandPreview("makemkvcon", []string{"--messages=-null", "mkv", "file:/bd_input/Disc", "4", "/remux_tmp"})
	if !strings.HasPrefix(got, "makemkvcon\n") {
		t.Fatalf("expected preview to start with makemkvcon, got %q", got)
	}
}

func TestExtractProgressPercentsFromChunkMapsMkvmergeToLastTwentyPercent(t *testing.T) {
	percents, remainder, saving := extractProgressPercentsFromChunk("", "Progress: 50%\n", false)
	if len(percents) != 1 || percents[0] != 90 {
		t.Fatalf("expected mapped mkvmerge progress [90], got %v", percents)
	}
	if remainder != "" {
		t.Fatalf("expected empty remainder, got %q", remainder)
	}
	if saving {
		t.Fatal("expected saving gate to stay disabled for mkvmerge progress")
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

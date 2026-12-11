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
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_PROPEDIT_HELPER") == "1" {
		os.Exit(runPropEditHelperProcess())
	}
	os.Exit(m.Run())
}

func runPropEditHelperProcess() int {
	if argsFile := os.Getenv("PROPEDIT_HELPER_ARGS_FILE"); argsFile != "" {
		payload, err := json.Marshal(os.Args[1:])
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "helper marshal error: %v\n", err)
			return 2
		}
		if err := os.WriteFile(argsFile, payload, 0o644); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "helper write args error: %v\n", err)
			return 2
		}
	}

	switch os.Getenv("PROPEDIT_HELPER_MODE") {
	case "fail":
		_, _ = fmt.Fprintln(os.Stdout, "The file is being analyzed.")
		_, _ = fmt.Fprintln(os.Stderr, "Error: The file '/bad/out.mkv' could not be opened for reading.")
		return 2
	case "sleep":
		_, _ = fmt.Fprintln(os.Stdout, "waiting for cancel")
		time.Sleep(10 * time.Second)
		return 0
	default:
		_, _ = fmt.Fprintln(os.Stdout, "The file is being analyzed.")
		_, _ = fmt.Fprintln(os.Stderr, "The changes are written to the file.")
		return 0
	}
}

func TestNeedsChineseBCP47Patch(t *testing.T) {
	tests := []struct {
		language string
		want     bool
	}{
		{language: "chi", want: true},
		{language: "CHI", want: true},
		{language: " chi ", want: true},
		{language: "zho", want: true},
		{language: "ZHO", want: true},
		{language: " zho ", want: true},
		{language: "zh", want: true},
		{language: "ZH", want: true},
		{language: " zh ", want: true},
		{language: "zh-Hans", want: true},
		{language: "zh-Hant", want: true},
		{language: "zh-CN", want: true},
		{language: "ZH-TW", want: true},
		{language: " zh-SG ", want: true},
		{language: "zh-", want: true},
		{language: "eng", want: false},
		{language: "jpn", want: false},
		{language: "und", want: false},
		{language: "", want: false},
		{language: "   ", want: false},
		{language: "zho-Hans", want: false},
		{language: "chinese", want: false},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%q", tc.language), func(t *testing.T) {
			if got := NeedsChineseBCP47Patch(tc.language); got != tc.want {
				t.Fatalf("NeedsChineseBCP47Patch(%q) = %v, want %v", tc.language, got, tc.want)
			}
		})
	}
}

func TestResolveChineseBCP47Tag(t *testing.T) {
	cases := []struct {
		in   string
		tag  string
		want bool
	}{
		{"chi", "zh-Hans", true},
		{"ZHO", "zh-Hans", true},
		{"zh", "zh-Hans", true},
		{"zh-CN", "zh-Hans", true},
		{"zh-SG", "zh-Hans", true},
		{"zh-Hans", "zh-Hans", true},
		{"zh-Hant", "zh-Hant", true},
		{"ZH-TW", "zh-TW", true},
		{"zh-hk", "zh-HK", true},
		{"zh-mo", "zh-MO", true},
		{"zh-Hant-TW", "zh-Hant-TW", true},
		{"eng", "", false},
	}
	for _, tc := range cases {
		tag, ok := ResolveChineseBCP47Tag(tc.in)
		if ok != tc.want || tag != tc.tag {
			t.Fatalf("ResolveChineseBCP47Tag(%q) = (%q, %v), want (%q, %v)", tc.in, tag, ok, tc.tag, tc.want)
		}
	}
}

func TestBuildMKVPropEditArgs(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }

	tests := []struct {
		name    string
		mkvPath string
		spec    PropEditSpec
		want    []string
	}{
		{
			name:    "no-op empty spec returns nil",
			mkvPath: "/remux/movie.mkv",
			spec:    PropEditSpec{},
			want:    nil,
		},
		{
			name:    "track with no edits returns nil",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				Tracks: []PropEditTrackPatch{
					{Selector: "a1", Language: "   "},
				},
			},
			want: nil,
		},
		{
			name:    "empty mkvPath rejected cleanly as nil",
			mkvPath: "   ",
			spec: PropEditSpec{
				VideoName: strPtr("Main Video"),
			},
			want: nil,
		},
		{
			name:    "empty track selector rejected cleanly as nil",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				Tracks: []PropEditTrackPatch{
					{Selector: "  ", Language: "zh-Hans"},
				},
			},
			want: nil,
		},
		{
			name:    "zh-Hans language patches on a1 and s2",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				Tracks: []PropEditTrackPatch{
					{Selector: "a1", Language: "zh-Hans"},
					{Selector: "s2", Language: "zh-Hans"},
				},
			},
			want: []string{
				"/remux/movie.mkv",
				"--edit", "track:a1", "--set", "language=zh-Hans",
				"--edit", "track:s2", "--set", "language=zh-Hans",
			},
		},
		{
			name:    "video name fallback only",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				VideoName: strPtr("Main Video HEVC"),
			},
			want: []string{
				"/remux/movie.mkv",
				"--edit", "track:v1", "--set", "name=Main Video HEVC",
			},
		},
		{
			name:    "segment title and video name fallback",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				SegmentTitle: strPtr("Nightcrawler 2014"),
				VideoName:    strPtr("Main Video HEVC"),
			},
			want: []string{
				"/remux/movie.mkv",
				"--edit", "info", "--set", "title=Nightcrawler 2014",
				"--edit", "track:v1", "--set", "name=Main Video HEVC",
			},
		},
		{
			name:    "empty string video and track names clear via explicit non-nil pointer",
			mkvPath: "/remux/movie.mkv",
			spec: PropEditSpec{
				VideoName: strPtr(""),
				Tracks: []PropEditTrackPatch{
					{Selector: "a1", Name: strPtr("")},
				},
			},
			want: []string{
				"/remux/movie.mkv",
				"--edit", "track:v1", "--set", "name=",
				"--edit", "track:a1", "--set", "name=",
			},
		},
		{
			name:    "default and forced bool pointers with full arg ordering",
			mkvPath: " /remux/movie.mkv ",
			spec: PropEditSpec{
				VideoName: strPtr("Main Video"),
				Tracks: []PropEditTrackPatch{
					{Selector: "a1", Language: "zh-Hans", Name: strPtr("国语 TrueHD"), Default: boolPtr(true), Forced: boolPtr(false)},
					{Selector: "a2"}, // untouched track is omitted
					{Selector: "s1", Language: "zh-Hans", Name: strPtr("简体强制"), Default: boolPtr(false), Forced: boolPtr(true)},
				},
			},
			want: []string{
				"/remux/movie.mkv",
				"--edit", "track:v1", "--set", "name=Main Video",
				"--edit", "track:a1", "--set", "language=zh-Hans", "--set", "name=国语 TrueHD", "--set", "flag-default=1", "--set", "flag-forced=0",
				"--edit", "track:s1", "--set", "language=zh-Hans", "--set", "name=简体强制", "--set", "flag-default=0", "--set", "flag-forced=1",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildMKVPropEditArgs(tc.mkvPath, tc.spec)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("BuildMKVPropEditArgs() = %#v, want %#v", got, tc.want)
			}
			if tc.want == nil && got != nil {
				t.Fatalf("expected nil slice for no-op/invalid args, got %#v", got)
			}
		})
	}
}

func TestRunMKVPropEditSkipsNoOpWithoutExecutingBinary(t *testing.T) {
	missingBinary := filepath.Join(t.TempDir(), "does-not-exist-mkvpropedit")
	var outputCalls int
	onOutput := func(string) { outputCalls++ }

	for _, spec := range []PropEditSpec{
		{},
		{Tracks: []PropEditTrackPatch{{Selector: "a1"}}},
	} {
		err := RunMKVPropEdit(context.Background(), missingBinary, "/remux/movie.mkv", spec, onOutput)
		if err != nil {
			t.Fatalf("expected no-op spec %+v to skip binary execution, got error: %v", spec, err)
		}
	}
	if outputCalls != 0 {
		t.Fatalf("expected no output callbacks on no-op skip, got %d", outputCalls)
	}
}

func TestRunMKVPropEditRejectsInvalidInputs(t *testing.T) {
	missingBinary := filepath.Join(t.TempDir(), "does-not-exist-mkvpropedit")
	videoName := "Main Video"

	if err := RunMKVPropEdit(context.Background(), missingBinary, "  ", PropEditSpec{VideoName: &videoName}, nil); err == nil || !strings.Contains(err.Error(), "mkv path") {
		t.Fatalf("expected empty mkv path error, got %v", err)
	}

	if err := RunMKVPropEdit(context.Background(), missingBinary, "/remux/movie.mkv", PropEditSpec{
		Tracks: []PropEditTrackPatch{{Selector: " ", Language: "zh-Hans"}},
	}, nil); err == nil || !strings.Contains(err.Error(), "selector") {
		t.Fatalf("expected empty selector error, got %v", err)
	}
}

func TestRunMKVPropEditHelperSuccessCapturesArgsAndOutput(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	argsFile := filepath.Join(t.TempDir(), "args.json")
	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "success")
	t.Setenv("PROPEDIT_HELPER_ARGS_FILE", argsFile)

	emptyName := ""
	isDefault := true
	isForced := false
	spec := PropEditSpec{
		VideoName: &emptyName,
		Tracks: []PropEditTrackPatch{
			{Selector: "a1", Language: "zh-Hans", Name: strPtrForTest("国语"), Default: &isDefault},
			{Selector: "s1", Forced: &isForced},
		},
	}

	var mu sync.Mutex
	var captured strings.Builder
	err = RunMKVPropEdit(context.Background(), exePath, "/remux/test.mkv", spec, func(chunk string) {
		mu.Lock()
		captured.WriteString(chunk)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("RunMKVPropEdit returned error: %v", err)
	}

	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("ReadFile(%q) failed: %v", argsFile, err)
	}
	var gotArgs []string
	if err := json.Unmarshal(rawArgs, &gotArgs); err != nil {
		t.Fatalf("Unmarshal args failed: %v", err)
	}
	wantArgs := BuildMKVPropEditArgs("/remux/test.mkv", spec)
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("subprocess args = %#v, want %#v", gotArgs, wantArgs)
	}

	mu.Lock()
	out := captured.String()
	mu.Unlock()
	if !strings.Contains(out, "The file is being analyzed.") || !strings.Contains(out, "The changes are written to the file.") {
		t.Fatalf("expected captured stdout/stderr in onOutput, got %q", out)
	}
}

func TestPropEditRunnerResolvesDefaultBinaryFromPATH(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	binDir := t.TempDir()
	binName := defaultMKVPropEditBinary
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	copyTestBinary(t, exePath, filepath.Join(binDir, binName))

	argsFile := filepath.Join(t.TempDir(), "args.json")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "success")
	t.Setenv("PROPEDIT_HELPER_ARGS_FILE", argsFile)

	spec := PropEditSpec{
		Tracks: []PropEditTrackPatch{
			{Selector: "a1", Language: "zh-Hans"},
		},
	}
	if err := (PropEditRunner{}).Run(context.Background(), "/remux/default-bin.mkv", spec, nil); err != nil {
		t.Fatalf("PropEditRunner.Run with default binary failed: %v", err)
	}

	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("ReadFile(%q) failed: %v", argsFile, err)
	}
	var gotArgs []string
	if err := json.Unmarshal(rawArgs, &gotArgs); err != nil {
		t.Fatalf("Unmarshal args failed: %v", err)
	}
	wantArgs := []string{"/remux/default-bin.mkv", "--edit", "track:a1", "--set", "language=zh-Hans"}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("default binary subprocess args = %#v, want %#v", gotArgs, wantArgs)
	}
}

func TestRunMKVPropEditHelperFailurePropagatesOutput(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "fail")

	var mu sync.Mutex
	var captured strings.Builder
	err = RunMKVPropEdit(context.Background(), exePath, "/bad/out.mkv", PropEditSpec{
		Tracks: []PropEditTrackPatch{{Selector: "a1", Language: "zh-Hans"}},
	}, func(chunk string) {
		mu.Lock()
		captured.WriteString(chunk)
		mu.Unlock()
	})
	if err == nil {
		t.Fatal("expected error from failing helper process")
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected error to wrap *exec.ExitError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "The file is being analyzed.") || !strings.Contains(err.Error(), "could not be opened for reading") {
		t.Fatalf("expected error to include stdout/stderr output, got %q", err.Error())
	}

	mu.Lock()
	out := captured.String()
	mu.Unlock()
	if !strings.Contains(out, "could not be opened for reading") {
		t.Fatalf("expected onOutput to receive stderr error line, got %q", out)
	}
}

func TestRunMKVPropEditMissingBinaryReturnsError(t *testing.T) {
	missingBinary := filepath.Join(t.TempDir(), "missing-mkvpropedit")
	err := RunMKVPropEdit(context.Background(), missingBinary, "/remux/movie.mkv", PropEditSpec{
		Tracks: []PropEditTrackPatch{{Selector: "a1", Language: "zh-Hans"}},
	}, nil)
	if err == nil {
		t.Fatal("expected error for missing mkvpropedit binary")
	}
}

func TestRunMKVPropEditContextCancellation(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	t.Setenv("GO_WANT_PROPEDIT_HELPER", "1")
	t.Setenv("PROPEDIT_HELPER_MODE", "sleep")

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err = RunMKVPropEdit(ctx, exePath, "/remux/movie.mkv", PropEditSpec{
		Tracks: []PropEditTrackPatch{{Selector: "a1", Language: "zh-Hans"}},
	}, nil)
	if err == nil {
		t.Fatal("expected context deadline cancellation error")
	}
}

func strPtrForTest(s string) *string {
	return &s
}

func copyTestBinary(t *testing.T, srcPath, dstPath string) {
	t.Helper()
	src, err := os.Open(srcPath)
	if err != nil {
		t.Fatalf("open %q failed: %v", srcPath, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatalf("create %q failed: %v", dstPath, err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatalf("copy to %q failed: %v", dstPath, err)
	}
	if err := dst.Close(); err != nil {
		t.Fatalf("close %q failed: %v", dstPath, err)
	}
}

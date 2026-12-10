package remux

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

const defaultMKVPropEditBinary = "mkvpropedit"

// PropEditTrackPatch describes in-place mkvpropedit updates for a single track.
// Selector targets an mkvpropedit track selector such as "a1", "a2", or "s1".
// Pointer fields distinguish omitted properties (nil) from explicit updates,
// including clearing an existing name with a non-nil pointer to "".
type PropEditTrackPatch struct {
	Selector string
	Language string
	Name     *string
	Default  *bool
	Forced   *bool
}

// PropEditSpec defines all in-place mkvpropedit edits to apply to an MKV file.
type PropEditSpec struct {
	VideoName *string
	Tracks    []PropEditTrackPatch
}

// PropEditRunner executes mkvpropedit to apply in-place metadata patches.
type PropEditRunner struct {
	Binary string
}

// NeedsChineseBCP47Patch reports whether language matches a Chinese language tag
// ("chi", "zho", "zh", or "zh-*", case-insensitive) that should be normalized
// to BCP 47 "zh-Hans".
func NeedsChineseBCP47Patch(language string) bool {
	normalized := strings.ToLower(strings.TrimSpace(language))
	return normalized == "chi" || normalized == "zho" || normalized == "zh" || strings.HasPrefix(normalized, "zh-")
}

// BuildMKVPropEditArgs builds the mkvpropedit argument list for spec.
// It returns nil when there are no edits to apply or when required inputs are invalid.
func BuildMKVPropEditArgs(mkvPath string, spec PropEditSpec) []string {
	args, err := buildMKVPropEditArgs(mkvPath, spec)
	if err != nil {
		return nil
	}
	return args
}

// RunMKVPropEdit runs mkvpropedit on mkvPath for spec, skipping execution when
// no edits are required.
func RunMKVPropEdit(ctx context.Context, binary string, mkvPath string, spec PropEditSpec, onOutput func(string)) error {
	return PropEditRunner{Binary: binary}.Run(ctx, mkvPath, spec, onOutput)
}

// Run applies spec to mkvPath in place using r.Binary or "mkvpropedit" by default.
// It skips execution when no edits are required, forwards command output to onOutput,
// and includes captured stdout/stderr details in any returned error.
func (r PropEditRunner) Run(ctx context.Context, mkvPath string, spec PropEditSpec, onOutput func(string)) error {
	args, err := buildMKVPropEditArgs(mkvPath, spec)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cmd := exec.CommandContext(ctx, resolvePropEditBinary(r.Binary), args...)
	output := &propEditOutputCapture{onOutput: onOutput}
	cmd.Stdout = output
	cmd.Stderr = output

	if err := cmd.Run(); err != nil {
		captured := strings.TrimSpace(output.String())
		if captured != "" {
			return fmt.Errorf("mkvpropedit failed: %w: %s", err, captured)
		}
		return fmt.Errorf("mkvpropedit failed: %w", err)
	}
	return nil
}

func buildMKVPropEditArgs(mkvPath string, spec PropEditSpec) ([]string, error) {
	trimmedPath := strings.TrimSpace(mkvPath)
	if trimmedPath == "" {
		return nil, errors.New("mkv path is required")
	}

	var editArgs []string
	if spec.VideoName != nil {
		editArgs = append(editArgs, "--edit", "track:v1", "--set", "name="+*spec.VideoName)
	}

	for i, track := range spec.Tracks {
		selector := strings.TrimSpace(track.Selector)
		if selector == "" {
			return nil, fmt.Errorf("track patch %d selector is required", i)
		}

		trackArgs := buildTrackPropEditSetArgs(track)
		if len(trackArgs) == 0 {
			continue
		}
		editArgs = append(editArgs, "--edit", "track:"+selector)
		editArgs = append(editArgs, trackArgs...)
	}

	if len(editArgs) == 0 {
		return nil, nil
	}

	args := make([]string, 0, 1+len(editArgs))
	args = append(args, trimmedPath)
	args = append(args, editArgs...)
	return args, nil
}

func buildTrackPropEditSetArgs(track PropEditTrackPatch) []string {
	var args []string
	if language := strings.TrimSpace(track.Language); language != "" {
		args = append(args, "--set", "language="+language)
	}
	if track.Name != nil {
		args = append(args, "--set", "name="+*track.Name)
	}
	if track.Default != nil {
		args = append(args, "--set", "flag-default="+propEditBoolFlag(*track.Default))
	}
	if track.Forced != nil {
		args = append(args, "--set", "flag-forced="+propEditBoolFlag(*track.Forced))
	}
	return args
}

func propEditBoolFlag(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func resolvePropEditBinary(binary string) string {
	trimmed := strings.TrimSpace(binary)
	if trimmed == "" {
		return defaultMKVPropEditBinary
	}
	return trimmed
}

type propEditOutputCapture struct {
	mu       sync.Mutex
	buf      strings.Builder
	onOutput func(string)
}

func (c *propEditOutputCapture) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	chunk := string(p)
	c.mu.Lock()
	c.buf.WriteString(chunk)
	c.mu.Unlock()
	if c.onOutput != nil {
		c.onOutput(chunk)
	}
	return len(p), nil
}

func (c *propEditOutputCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

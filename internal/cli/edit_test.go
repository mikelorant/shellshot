package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditCmdRegisteredAndHelp(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"edit", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"shellshot edit", "--output", "--graphics", "auto|kitty|halfblock|text", "--theme", "--fps"} {
		if !strings.Contains(out, want) {
			t.Errorf("help output missing %q:\n%s", want, out)
		}
	}
}

func TestEditCmdFlagValidation(t *testing.T) {
	t.Parallel()

	tmp := filepath.Join(t.TempDir(), "sample.shot")
	if err := os.WriteFile(tmp, []byte("placeholder"), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing positional argument",
			args: []string{"edit"},
			want: "accepts 1 arg(s)",
		},
		{
			name: "invalid graphics mode",
			args: []string{"edit", "--graphics", "sixel", tmp},
			want: "graphics",
		},
		{
			name: "zero fps",
			args: []string{"edit", "--fps", "0", tmp},
			want: "--fps",
		},
		{
			name: "negative fps",
			args: []string{"edit", "--fps", "-5", tmp},
			want: "--fps",
		},
		{
			name: "fps above max",
			args: []string{"edit", "--fps", "1001", tmp},
			want: "between 1 and 1000",
		},
		{
			name: "missing file",
			args: []string{"edit", filepath.Join(t.TempDir(), "does-not-exist.shot")},
			want: "does-not-exist.shot",
		},
		{
			name: "halfblock graphics flag accepted",
			args: []string{"edit", "--graphics", "halfblock", filepath.Join(t.TempDir(), "missing-hb.shot")},
			want: "missing-hb.shot",
		},
		{
			name: "half-block graphics alias accepted",
			args: []string{"edit", "--graphics", "half-block", filepath.Join(t.TempDir(), "missing-hb-alias.shot")},
			want: "missing-hb-alias.shot",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tc.args, &stdout, &stderr)
			if code == 0 {
				t.Fatalf("expected non-zero exit code for args %v", tc.args)
			}
			if !strings.Contains(strings.ToLower(stderr.String()), strings.ToLower(tc.want)) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.want)
			}
		})
	}
}

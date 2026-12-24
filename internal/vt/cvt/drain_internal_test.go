package cvt

import (
	"bytes"
	"testing"
)

func TestDeliverSplitsOnBarriers(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		want   string
		syncs  int
	}{
		{"no barrier", []string{"abc"}, "abc", 0},
		{"barrier alone", []string{string(barrier)}, "", 1},
		{"reply then barrier", []string{"abc" + string(barrier)}, "abc", 1},
		{"two replies two barriers", []string{"a" + string(barrier) + "b" + string(barrier)}, "ab", 2},
		{"barrier split in two", []string{"abc" + string(barrier[:5]), string(barrier[5:])}, "abc", 1},
		{"barrier split byte by byte", splitBytes("x" + string(barrier) + "y" + string(barrier)), "xy", 2},
		{"escape that is not a barrier", []string{"\x1b_G1\x1b\\"}, "\x1b_G1\x1b\\", 0},
		{"prefix that never completes is delivered later", []string{"a\x1b_shell", "x"}, "a\x1b_shellx", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got bytes.Buffer
			syncs := make(chan struct{}, 8)
			term := &Terminal{reply: func(p []byte) { got.Write(p) }, synced: syncs}
			var pending []byte
			for _, chunk := range tc.chunks {
				pending = append(pending, chunk...)
				pending = term.deliver(pending)
			}
			if got.String() != tc.want {
				t.Errorf("delivered %q, want %q", got.String(), tc.want)
			}
			if len(syncs) != tc.syncs {
				t.Errorf("barriers signalled = %d, want %d", len(syncs), tc.syncs)
			}
		})
	}
}

func splitBytes(s string) []string {
	out := make([]string, len(s))
	for i := range s {
		out[i] = s[i : i+1]
	}
	return out
}

package head

import (
	"maps"
	"math"
	"strconv"
	"testing"
	"time"
)

func TestParseTrimMeta(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		meta    map[string]string
		wantIn  time.Duration
		wantOut time.Duration
	}{
		{"nil", nil, 0, 0},
		{"empty", map[string]string{}, 0, 0},
		{"unrelated keys", map[string]string{"author": "alice"}, 0, 0},
		{"in only", map[string]string{MetaTrimInKey: "1500000000"}, 1500 * time.Millisecond, 0},
		{"out only", map[string]string{MetaTrimOutKey: "8000000000"}, 0, 8 * time.Second},
		{"both valid", map[string]string{MetaTrimInKey: "1000000000", MetaTrimOutKey: "9000000000"}, time.Second, 9 * time.Second},
		{"zeros ignored", map[string]string{MetaTrimInKey: "0", MetaTrimOutKey: "0"}, 0, 0},
		{"negative ignored", map[string]string{MetaTrimInKey: "-100", MetaTrimOutKey: "5000"}, 0, 5000},
		{"malformed ignored", map[string]string{MetaTrimInKey: "abc", MetaTrimOutKey: "1.5s"}, 0, 0},
		{"overflow ignored", map[string]string{MetaTrimInKey: "99999999999999999999999"}, 0, 0},
		{"equal in and out invalid", map[string]string{MetaTrimInKey: "5000", MetaTrimOutKey: "5000"}, 0, 0},
		{"inverted in and out invalid", map[string]string{MetaTrimInKey: "6000", MetaTrimOutKey: "5000"}, 0, 0},
		{"max int64 accepted", map[string]string{MetaTrimOutKey: strconv.FormatInt(math.MaxInt64, 10)}, 0, time.Duration(math.MaxInt64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, out := ParseTrimMeta(tt.meta)
			if in != tt.wantIn || out != tt.wantOut {
				t.Errorf("ParseTrimMeta(%v) = (%v, %v), want (%v, %v)", tt.meta, in, out, tt.wantIn, tt.wantOut)
			}
		})
	}
}

func TestSetTrimMeta(t *testing.T) {
	t.Parallel()
	if got := SetTrimMeta(nil, 0, 0); got != nil {
		t.Fatalf("SetTrimMeta(nil, 0, 0) = %v, want nil", got)
	}
	got := SetTrimMeta(nil, 2*time.Second, 7*time.Second)
	want := map[string]string{
		MetaTrimInKey:  "2000000000",
		MetaTrimOutKey: "7000000000",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("SetTrimMeta(nil, 2s, 7s) = %v, want %v", got, want)
	}

	// Clearing keys preserves unrelated metadata.
	got["note"] = "keep"
	got = SetTrimMeta(got, 0, 5*time.Second)
	want = map[string]string{
		"note":         "keep",
		MetaTrimOutKey: "5000000000",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("after clear in = %v, want %v", got, want)
	}

	got = SetTrimMeta(got, 0, 0)
	want = map[string]string{"note": "keep"}
	if !maps.Equal(got, want) {
		t.Fatalf("after clear both = %v, want %v", got, want)
	}
}

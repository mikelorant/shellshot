package edit

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/codec"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

type rawEvent struct {
	at   time.Duration
	kind event.Kind
	data []byte
}

func readAllEvents(t *testing.T, path string) (head.Head, *head.Theme, map[string]string, []rawEvent) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	r, err := bin.OpenAt(f, fi.Size(), bin.ReaderOptions{CopyData: true})
	if err != nil {
		t.Fatal(err)
	}
	var evs []rawEvent
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, rawEvent{at: ev.At, kind: ev.Kind, data: ev.Data})
	}
	return r.Head(), r.Theme(), r.Meta(), evs
}

func nonSpanEvents(evs []rawEvent) []rawEvent {
	var out []rawEvent
	for _, ev := range evs {
		if ev.kind == event.KindSpan {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func writeTestRecording(t *testing.T, name string, h head.Head, o bin.WriterOptions, mode os.FileMode, fill func(*bin.Writer)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	var buf bytes.Buffer
	o.Now = func() time.Time { return time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC) }
	w, err := bin.NewWriter(&buf, h, o)
	if err != nil {
		t.Fatal(err)
	}
	fill(w)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSaveRoundTripPreservesNonSpanEventsAndMeta(t *testing.T) {
	t.Parallel()
	theme := &head.Theme{
		FG:        head.Color{R: 220, G: 220, B: 220},
		BG:        head.Color{R: 20, G: 24, B: 30},
		Cursor:    head.Color{R: 255, G: 180, B: 0},
		HasCursor: true,
	}
	srcMeta := map[string]string{
		"author":       "bob",
		"shell":        "zsh",
		MetaTrimInKey:  "500000000",
		MetaTrimOutKey: "9500000000",
	}
	src := writeTestRecording(t, "src.shot", head.Head{
		Cols:   80,
		Rows:   24,
		TickNS: head.DefaultTickNS,
		Flags:  head.FlagInputRecorded,
		Argv:   []string{"demo"},
	}, bin.WriterOptions{
		Theme:         theme,
		Meta:          srcMeta,
		CoalesceTicks: 0,
	}, 0o600, func(w *bin.Writer) {
		if err := w.Output(100*time.Millisecond, []byte("first")); err != nil {
			t.Fatal(err)
		}
		// Adjacent OUT event at same tick/close tick must NOT be coalesced on save.
		if err := w.Output(101*time.Millisecond, []byte("second")); err != nil {
			t.Fatal(err)
		}
		if err := w.Input(200*time.Millisecond, []byte("ls\r")); err != nil {
			t.Fatal(err)
		}
		if err := w.Span(300*time.Millisecond, event.Span{
			Op: event.SpanBegin, ID: 99, Type: event.SpanScene, Name: "old",
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.Resize(400*time.Millisecond, 90, 30, 9, 18); err != nil {
			t.Fatal(err)
		}
		if err := w.Mark(500*time.Millisecond, "checkpoint"); err != nil {
			t.Fatal(err)
		}
		if err := w.WriteEvent(600*time.Millisecond, event.Kind(70), []byte{1, 2, 3, 4}); err != nil {
			t.Fatal(err)
		}
		if err := w.Span(700*time.Millisecond, event.Span{Op: event.SpanEnd, ID: 99}); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(2*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})

	origHead, origTheme, _, origEvs := readAllEvents(t, src)
	doc := NewDoc(2*time.Second, nil, Trim{In: 250 * time.Millisecond, Out: 1500 * time.Millisecond}, []spans.Span{
		{ID: 7, Type: event.SpanScene, Name: "intro", Hints: event.SpanHints{Speed: 2000, Hold: 500 * time.Millisecond}, Start: 0, End: time.Second},
		{ID: 8, Type: event.SpanHidden, Name: "secret", Start: 200 * time.Millisecond, End: time.Second},
		{ID: 9, Type: event.SpanScene, Name: "outro", Start: time.Second, End: 2 * time.Second},
		{ID: 10, Type: event.SpanHidden, Name: "tail", Start: time.Second, End: 2 * time.Second},
	})
	doc.Rev = 3

	dst := filepath.Join(t.TempDir(), "dst.shot")
	if err := Save(src, dst, doc); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if doc.SavedRev != 3 || doc.Dirty() {
		t.Errorf("after Save: SavedRev=%d Rev=%d Dirty=%v, want 3/3/false", doc.SavedRev, doc.Rev, doc.Dirty())
	}

	gotHead, gotTheme, gotMeta, gotEvs := readAllEvents(t, dst)
	if !reflect.DeepEqual(gotHead, origHead) {
		t.Errorf("head mismatch:\ngot  %+v\nwant %+v", gotHead, origHead)
	}
	if !reflect.DeepEqual(gotTheme, origTheme) {
		t.Errorf("theme mismatch: got %+v, want %+v", gotTheme, origTheme)
	}

	wantMeta := map[string]string{
		"author":       "bob",
		"shell":        "zsh",
		MetaTrimInKey:  strconv.FormatInt(int64(250*time.Millisecond), 10),
		MetaTrimOutKey: strconv.FormatInt(int64(1500*time.Millisecond), 10),
	}
	if !maps.Equal(gotMeta, wantMeta) {
		t.Errorf("meta = %v, want %v", gotMeta, wantMeta)
	}

	// Non-SPAN events (including separate OUT chunks, IN, RESIZE, MARK, unknown ancillary, EXIT)
	// must be byte-for-byte identical with exact timestamps.
	wantNonSpan := nonSpanEvents(origEvs)
	gotNonSpan := nonSpanEvents(gotEvs)
	if !reflect.DeepEqual(gotNonSpan, wantNonSpan) {
		t.Fatalf("non-SPAN events differ:\ngot  %+v\nwant %+v", gotNonSpan, wantNonSpan)
	}

	// Verify permission mode preserved.
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("dst mode = %o, want 0600", fi.Mode().Perm())
	}

	// Verify spans.Scan reconstructs all nested scene+hidden spans cleanly at equal boundaries.
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dfi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	r, err := bin.OpenAt(f, dfi.Size(), bin.ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	scanned, err := spans.Scan(r)
	if err != nil {
		t.Fatalf("spans.Scan failed: %v", err)
	}
	if len(scanned) != len(doc.Spans) {
		t.Fatalf("spans.Scan returned %d spans, want %d\ngot:  %+v\nwant: %+v", len(scanned), len(doc.Spans), scanned, doc.Spans)
	}
	for i, w := range doc.Spans {
		g := scanned[i]
		if g.ID != uint64(i+1) || g.ID != w.ID || g.Type != w.Type || g.Name != w.Name ||
			g.Parent != w.Parent || g.Hints != w.Hints || g.Start != w.Start || g.End != w.End || g.Open {
			t.Errorf("span[%d] mismatch:\ngot  %+v\nwant %+v", i, g, w)
		}
	}

	// Verify clearing trim deletes both trim keys while keeping unrelated metadata.
	doc.ClearTrim()
	doc.Rev = 4
	if err := Save(dst, dst, doc); err != nil {
		t.Fatalf("in-place Save() error = %v", err)
	}
	if doc.SavedRev != 4 || doc.Dirty() {
		t.Errorf("after in-place Save: SavedRev=%d Rev=%d Dirty=%v", doc.SavedRev, doc.Rev, doc.Dirty())
	}
	_, _, clearedMeta, _ := readAllEvents(t, dst)
	wantCleared := map[string]string{"author": "bob", "shell": "zsh"}
	if !maps.Equal(clearedMeta, wantCleared) {
		t.Errorf("cleared meta = %v, want %v", clearedMeta, wantCleared)
	}
}

func TestSavePreservesPresetDictionary(t *testing.T) {
	t.Parallel()
	dict := bytes.Repeat([]byte("\x1b[0mprompt$ "), 16)
	cases := []struct {
		name      string
		opts      bin.WriterOptions
		wantID    uint64
		wantCodec codec.ID
	}{
		{
			name:      "zstd",
			opts:      bin.WriterOptions{Codec: codec.Zstd, Dict: dict, DictID: 7},
			wantID:    7,
			wantCodec: codec.Zstd,
		},
		{
			name:      "flate",
			opts:      bin.WriterOptions{Codec: codec.Flate, Dict: dict, DictID: 9},
			wantID:    9,
			wantCodec: codec.Flate,
		},
		{
			name:      "none",
			opts:      bin.WriterOptions{Uncompressed: true, Dict: dict},
			wantID:    1,
			wantCodec: codec.None,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := writeTestRecording(t, "dict.shot", head.Head{
				Cols: 80, Rows: 24, TickNS: head.DefaultTickNS,
			}, tc.opts, 0o644, func(w *bin.Writer) {
				if err := w.Output(100*time.Millisecond, []byte("prompt$ ls\r\n")); err != nil {
					t.Fatal(err)
				}
				if err := w.Exit(200*time.Millisecond, 0); err != nil {
					t.Fatal(err)
				}
			})
			origHead, _, _, origEvs := readAllEvents(t, src)
			if origHead.RequiredFeatures&head.FeatureBlockDictionaries == 0 {
				t.Fatalf("expected source fixture to have FeatureBlockDictionaries set")
			}

			doc := NewDoc(200*time.Millisecond, nil, Trim{}, nil)
			dst := filepath.Join(t.TempDir(), "out.shot")
			if err := Save(src, dst, doc); err != nil {
				t.Fatalf("Save() error = %v", err)
			}

			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			fi, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			r, err := bin.OpenAt(f, fi.Size(), bin.ReaderOptions{CopyData: true})
			if err != nil {
				t.Fatalf("OpenAt(%s): %v", dst, err)
			}
			if r.Head().RequiredFeatures&head.FeatureBlockDictionaries == 0 {
				t.Errorf("RequiredFeatures = %#x, expected FeatureBlockDictionaries preserved", r.Head().RequiredFeatures)
			}
			gotID, gotCodec, gotDict, ok := r.Dict()
			if !ok {
				t.Fatalf("Dict() ok = false, want true")
			}
			if gotID != tc.wantID || gotCodec != tc.wantCodec || !bytes.Equal(gotDict, dict) {
				t.Errorf("Dict() = (%d, %v, match=%v), want (%d, %v, true)", gotID, gotCodec, bytes.Equal(gotDict, dict), tc.wantID, tc.wantCodec)
			}
			var gotEvs []rawEvent
			for {
				ev, err := r.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("Next(): %v", err)
				}
				gotEvs = append(gotEvs, rawEvent{at: ev.At, kind: ev.Kind, data: ev.Data})
			}
			if !reflect.DeepEqual(gotEvs, origEvs) {
				t.Errorf("events changed after dict save:\ngot  %+v\nwant %+v", gotEvs, origEvs)
			}
		})
	}
}

func TestSaveClearsFeatureBlockDictionariesWithoutDict(t *testing.T) {
	t.Parallel()
	src := writeTestRecording(t, "stale-flag.shot", head.Head{
		Cols: 80, Rows: 24, TickNS: head.DefaultTickNS,
		RequiredFeatures: head.FeatureBlockDictionaries,
	}, bin.WriterOptions{}, 0o644, func(w *bin.Writer) {
		if err := w.Output(100*time.Millisecond, []byte("hello\r\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(200*time.Millisecond, 0); err != nil {
			t.Fatal(err)
		}
	})
	origHead, _, _, origEvs := readAllEvents(t, src)
	if origHead.RequiredFeatures&head.FeatureBlockDictionaries == 0 {
		t.Fatalf("expected source fixture to have FeatureBlockDictionaries set")
	}

	doc := NewDoc(200*time.Millisecond, nil, Trim{}, nil)
	dst := filepath.Join(t.TempDir(), "nodict.shot")
	if err := Save(src, dst, doc); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	gotHead, _, _, gotEvs := readAllEvents(t, dst)
	if gotHead.RequiredFeatures&head.FeatureBlockDictionaries != 0 {
		t.Errorf("RequiredFeatures = %#x, expected FeatureBlockDictionaries cleared", gotHead.RequiredFeatures)
	}
	if !reflect.DeepEqual(gotEvs, origEvs) {
		t.Errorf("events changed after rewrite:\ngot  %+v\nwant %+v", gotEvs, origEvs)
	}
}

func TestSaveRefusesInPlaceOverwriteOnTruncatedFile(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	w, err := bin.NewWriter(&buf, head.Head{Cols: 80, Rows: 24}, bin.WriterOptions{
		Now: func() time.Time { return time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Output(100*time.Millisecond, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	// Append partial bytes simulating a torn tail after a valid chunk.
	raw := append(bytes.Clone(buf.Bytes()), 0x20, 0x00, 0x00, 0x00, 'E', 'V', 'N', 'T')
	path := filepath.Join(t.TempDir(), "torn.shot")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	doc := NewDoc(100*time.Millisecond, nil, Trim{In: 50 * time.Millisecond}, nil)
	doc.Rev = 1

	err = Save(path, path, doc)
	if !errors.Is(err, bin.ErrTruncated) {
		t.Fatalf("in-place Save() error = %v, want bin.ErrTruncated", err)
	}
	if doc.SavedRev != 0 || !doc.Dirty() {
		t.Errorf("failed Save mutated SavedRev=%d Rev=%d", doc.SavedRev, doc.Rev)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(after, raw) {
		t.Errorf("truncated source file was modified by refused in-place Save")
	}

	// No stray temp files left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "torn.shot" {
		t.Errorf("unexpected files in dir after refused Save: %v", entries)
	}

	// Saving to a different path (-o) succeeds using the valid prefix.
	dst := filepath.Join(t.TempDir(), "recovered.shot")
	if err := Save(path, dst, doc); err != nil {
		t.Fatalf("Save to dst path error = %v", err)
	}
	if doc.SavedRev != 1 {
		t.Errorf("SavedRev = %d, want 1", doc.SavedRev)
	}
}

func TestSaveSpanEventsEmittedAfterLastSourceEvent(t *testing.T) {
	t.Parallel()
	src := writeTestRecording(t, "short.shot", head.Head{Cols: 40, Rows: 10}, bin.WriterOptions{}, 0o644, func(w *bin.Writer) {
		if err := w.Output(100*time.Millisecond, []byte("hi")); err != nil {
			t.Fatal(err)
		}
	})
	doc := NewDoc(2*time.Second, nil, Trim{}, []spans.Span{
		{ID: 1, Type: event.SpanScene, Name: "full", Start: 0, End: 2 * time.Second},
	})
	dst := filepath.Join(t.TempDir(), "out.shot")
	if err := Save(src, dst, doc); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	r, err := bin.OpenAt(f, fi.Size(), bin.ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := spans.Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Start != 0 || got[0].End != 2*time.Second || got[0].Open {
		t.Fatalf("got spans = %+v, want single closed [0, 2s]", got)
	}
}

func TestSaveRejectsInvalidTrimRange(t *testing.T) {
	t.Parallel()
	src := writeTestRecording(t, "src.shot", head.Head{Cols: 40, Rows: 10}, bin.WriterOptions{}, 0o644, func(w *bin.Writer) {
		if err := w.Output(10*time.Second, []byte("end")); err != nil {
			t.Fatal(err)
		}
	})
	cases := []struct {
		name string
		trim Trim
	}{
		{"equal in and out", Trim{In: 5 * time.Second, Out: 5 * time.Second}},
		{"in greater than out", Trim{In: 7 * time.Second, Out: 3 * time.Second}},
		{"in equal to duration with unset out", Trim{In: 10 * time.Second}},
		{"in greater than duration with unset out", Trim{In: 12 * time.Second}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := &Doc{Duration: 10 * time.Second, Trim: tc.trim}
			dst := filepath.Join(t.TempDir(), "out.shot")
			err := Save(src, dst, doc)
			if err == nil {
				t.Fatalf("Save() with trim %+v succeeded, want validation error", tc.trim)
			}
			if !strings.Contains(err.Error(), "invalid trim range") {
				t.Fatalf("Save() error = %v, want substring %q", err, "invalid trim range")
			}
		})
	}
}

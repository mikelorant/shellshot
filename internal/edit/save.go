package edit

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/codec"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
)

type spanEvent struct {
	at    time.Duration
	depth int
	span  event.Span
}

// Save non-destructively rewrites srcPath to dstPath using the edited trim
// metadata and spans from doc.
//
// All non-SPAN events (OUT, IN, RESIZE, MARK, EXIT, and unknown ancillary
// kinds) are copied verbatim with CoalesceTicks disabled, preserving exact
// timestamps. All unrelated meta keys and the theme chunk are preserved.
// When the source recording carries a preset DICT chunk, its dictionary, ID,
// and codec are preserved (if multiple exist, the lowest-ID entry is kept
// because bin.Writer emits a single DICT chunk). head.FeatureBlockDictionaries
// is cleared from RequiredFeatures only when no dictionary is written.
//
// Writes are atomic via a temporary file in filepath.Dir(dstPath), preserving
// the source file's permission mode. When srcPath and dstPath refer to the
// same file and srcPath has a torn tail (bin.ErrTruncated), Save refuses to
// overwrite it in place so crash-recovered bytes are not silently lost.
// On success, doc.SavedRev is updated to doc.Rev.
func Save(srcPath, dstPath string, doc *Doc) (err error) {
	if doc == nil {
		return errors.New("edit: save: nil document")
	}
	inPlace := sameFile(srcPath, dstPath)

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("edit: save: %w", err)
	}
	srcClosed := false
	closeSrc := func() error {
		if srcClosed {
			return nil
		}
		srcClosed = true
		return srcFile.Close()
	}
	defer func() {
		_ = closeSrc()
	}()

	fi, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf("edit: save: %w", err)
	}
	r, err := bin.OpenAt(srcFile, fi.Size(), bin.ReaderOptions{})
	if err != nil {
		return fmt.Errorf("edit: save: open %s: %w", srcPath, err)
	}

	h := r.Head()
	wo := bin.WriterOptions{
		Theme:         r.Theme(),
		CoalesceTicks: 0,
	}
	if dictID, dictCodec, dictData, ok := r.Dict(); ok {
		wo.Dict = dictData
		wo.DictID = dictID
		wo.Codec = dictCodec
		wo.Uncompressed = dictCodec == codec.None
	} else {
		h.RequiredFeatures &^= head.FeatureBlockDictionaries
	}

	trimIn, trimOut := doc.Trim.In, doc.Trim.Out
	if trimOut > 0 && trimIn >= trimOut {
		return fmt.Errorf("edit: save: invalid trim range: in (%s) >= out (%s)", trimIn, trimOut)
	}
	if doc.Duration > 0 && trimIn >= doc.Duration {
		return fmt.Errorf("edit: save: invalid trim range: in (%s) >= duration (%s)", trimIn, doc.Duration)
	}
	spansDoc := Doc{
		Duration: doc.Duration,
		Trim:     doc.Trim,
		Spans:    slices.Clone(doc.Spans),
	}
	spansDoc.Normalize()
	trimIn, trimOut = spansDoc.Trim.In, spansDoc.Trim.Out
	meta := head.SetTrimMeta(r.Meta(), trimIn, trimOut)

	spanEvents, err := buildSpanEvents(spansDoc.Spans)
	if err != nil {
		return fmt.Errorf("edit: save: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), "."+filepath.Base(dstPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("edit: save: create temp: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	wo.Meta = meta
	w, err := bin.NewWriter(tmp, h, wo)
	if err != nil {
		return fmt.Errorf("edit: save: create writer: %w", err)
	}

	spanIdx := 0
	for {
		ev, nextErr := r.Next()
		if nextErr != nil {
			if nextErr == io.EOF {
				break
			}
			if errors.Is(nextErr, bin.ErrTruncated) {
				if inPlace {
					return fmt.Errorf("edit: save: refusing in-place overwrite of truncated recording %s: %w", srcPath, nextErr)
				}
				break
			}
			return fmt.Errorf("edit: save: read %s: %w", srcPath, nextErr)
		}
		if ev.Kind == event.KindSpan {
			continue
		}
		for spanIdx < len(spanEvents) && spanEvents[spanIdx].at <= ev.At {
			se := spanEvents[spanIdx]
			spanIdx++
			if err = w.Span(se.at, se.span); err != nil {
				return fmt.Errorf("edit: save: write span: %w", err)
			}
		}
		if err = w.WriteEvent(ev.At, ev.Kind, ev.Data); err != nil {
			return fmt.Errorf("edit: save: write event: %w", err)
		}
	}

	for ; spanIdx < len(spanEvents); spanIdx++ {
		se := spanEvents[spanIdx]
		if err = w.Span(se.at, se.span); err != nil {
			return fmt.Errorf("edit: save: write span: %w", err)
		}
	}

	if err = w.Close(); err != nil {
		return fmt.Errorf("edit: save: close writer: %w", err)
	}
	if err = tmp.Chmod(fi.Mode().Perm()); err != nil {
		return fmt.Errorf("edit: save: chmod %s: %w", dstPath, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("edit: save: sync temp: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("edit: save: close temp: %w", err)
	}
	if err = closeSrc(); err != nil {
		return fmt.Errorf("edit: save: close %s: %w", srcPath, err)
	}
	if err = os.Rename(tmp.Name(), dstPath); err != nil {
		return fmt.Errorf("edit: save: rename to %s: %w", dstPath, err)
	}
	doc.SavedRev = doc.Rev
	return nil
}

func buildSpanEvents(items []SpanItem) ([]spanEvent, error) {
	events := make([]spanEvent, 0, len(items)*2)
	for _, s := range items {
		depth := 0
		if s.Parent != 0 {
			depth = 1
		}
		begin := event.Span{
			Op:     event.SpanBegin,
			ID:     s.ID,
			Type:   s.Type,
			Parent: s.Parent,
			Name:   s.Name,
			Hints:  s.Hints,
		}
		if err := begin.Validate(); err != nil {
			return nil, err
		}
		end := event.Span{Op: event.SpanEnd, ID: s.ID}
		if err := end.Validate(); err != nil {
			return nil, err
		}
		events = append(events,
			spanEvent{at: s.Start, depth: depth, span: begin},
			spanEvent{at: s.End, depth: depth, span: end},
		)
	}
	slices.SortStableFunc(events, func(a, b spanEvent) int {
		if c := cmp.Compare(a.at, b.at); c != 0 {
			return c
		}
		if a.span.Op != b.span.Op {
			if a.span.Op == event.SpanEnd {
				return -1
			}
			return 1
		}
		if a.span.Op == event.SpanEnd && a.depth != b.depth {
			return cmp.Compare(b.depth, a.depth) // close nested hidden before parent scene
		}
		if a.span.Op == event.SpanBegin && a.depth != b.depth {
			return cmp.Compare(a.depth, b.depth) // open parent scene before nested hidden
		}
		return cmp.Compare(a.span.ID, b.span.ID)
	})
	return events, nil
}

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

package edit

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/mikelorant/shellshot/internal/export/spanplan"
	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/recording/frames"
	"github.com/mikelorant/shellshot/internal/recording/spans"
	"github.com/mikelorant/shellshot/internal/snapshot"
	"github.com/mikelorant/shellshot/internal/vt/cvt"
)

const (
	// defaultIndexFPS is the sampling rate used by LoadIndex when fps <= 0.
	defaultIndexFPS = 30
	// maxCachedFrames bounds the number of terminal snapshots retained in
	// memory by an Index (about 60s of distinct frames at 30fps). When a
	// recording exceeds this limit, CacheCapped reports true.
	maxCachedFrames = 1800
	// activityBuckets is the fixed power-of-two bucket count for the output
	// byte-density histogram recorded during LoadIndex.
	activityBuckets = 2048
)

// activityHistogram tracks KindOut byte counts in a fixed-size, power-of-two
// folding histogram over [0, activityBuckets*bucketNS). Whenever an event falls
// past the current span, adjacent bucket pairs are summed and bucketNS doubles,
// keeping memory constant (16 KiB) and updates O(1) amortized per KindOut event.
type activityHistogram struct {
	buckets  [activityBuckets]int64
	bucketNS uint64 // width of one bucket in nanoseconds; 0 means uninitialized
	total    int64
}

func (h *activityHistogram) add(at time.Duration, n int) {
	if n <= 0 {
		return
	}
	if h.bucketNS == 0 {
		h.bucketNS = 1
	}
	var ns uint64
	if at > 0 {
		ns = uint64(at)
	}
	for ns/h.bucketNS >= activityBuckets {
		for i := range activityBuckets / 2 {
			h.buckets[i] = h.buckets[2*i] + h.buckets[2*i+1]
		}
		clear(h.buckets[activityBuckets/2:])
		h.bucketNS *= 2
	}
	h.buckets[ns/h.bucketNS] += int64(n)
	h.total += int64(n)
}

// IndexedFrame pairs a recording timestamp with the terminal screen snapshot
// active at that moment.
type IndexedFrame struct {
	At   time.Duration
	Snap snapshot.Snapshot
}

// Mark records a KindMark event captured during LoadIndex.
type Mark struct {
	At    time.Duration
	Label string
}

// Index holds the preloaded metadata, initialized editable Doc, and a bounded
// cache of deduplicated terminal snapshots for one .shot recording.
type Index struct {
	Path     string
	FileSize int64
	Head     head.Head
	Theme    *head.Theme
	Meta     map[string]string
	Doc      *Doc
	Marks    []Mark

	frames      []IndexedFrame
	duration    time.Duration
	activity    activityHistogram
	truncated   bool
	cacheCapped bool
}

type tailSpanSource struct {
	r         *bin.Reader
	tail      spanplan.Tail
	activity  activityHistogram
	marks     []Mark
	truncated bool
}

func (s *tailSpanSource) Next() (bin.Event, error) {
	ev, err := s.r.Next()
	if err != nil {
		if errors.Is(err, bin.ErrTruncated) {
			s.truncated = true
			return bin.Event{}, io.EOF
		}
		return bin.Event{}, err
	}
	at := max(ev.At, s.tail.LastEvent)
	s.tail.LastEvent = at
	if (ev.Kind == event.KindOut && len(ev.Data) > 0) || ev.Kind == event.KindResize {
		s.tail.HasVisible = true
		s.tail.LastVisible = at
	}
	if ev.Kind == event.KindOut && len(ev.Data) > 0 {
		s.activity.add(ev.At, len(ev.Data))
	}
	if ev.Kind == event.KindMark {
		s.marks = append(s.marks, Mark{
			At:    ev.At,
			Label: string(ev.Data),
		})
	}
	return ev, nil
}

type frameSource struct {
	r         *bin.Reader
	truncated bool
}

func (s *frameSource) Head() head.Head { return s.r.Head() }

func (s *frameSource) Next() (bin.Event, error) {
	ev, err := s.r.Next()
	if err != nil {
		if errors.Is(err, bin.ErrTruncated) {
			s.truncated = true
			return bin.Event{}, io.EOF
		}
		return bin.Event{}, err
	}
	return ev, nil
}

// LoadIndex opens the .shot recording at path with bin.OpenAt, hydrates trim
// metadata and scanned spans into an initialized Doc, and replays frames via
// frames.New + cvt.New into a bounded snapshot cache (capped at
// maxCachedFrames). Non-positive fps selects defaultIndexFPS.
//
// A torn tail (bin.ErrTruncated) is not fatal: valid events before the tear
// are indexed and Truncated reports true.
func LoadIndex(path string, fps int) (*Index, error) {
	if fps <= 0 {
		fps = defaultIndexFPS
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("edit: index: %w", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("edit: index: %w", err)
	}

	r, err := bin.OpenAt(f, fi.Size(), bin.ReaderOptions{})
	if err != nil {
		return nil, fmt.Errorf("edit: index: open %s: %w", path, err)
	}

	hd := r.Head()
	theme := r.Theme()
	meta := r.Meta()
	trimIn, trimOut := head.ParseTrimMeta(meta)

	ts := &tailSpanSource{r: r}
	found, err := spans.Scan(ts)
	if err != nil {
		return nil, fmt.Errorf("edit: index: scan spans %s: %w", path, err)
	}
	tail := ts.tail
	doc := NewDoc(tail.LastEvent, &tail, Trim{In: trimIn, Out: trimOut}, found)
	doc.SavedRev = doc.Rev

	if err := r.Seek(0); err != nil {
		return nil, fmt.Errorf("edit: index: seek %s: %w", path, err)
	}

	fs := &frameSource{r: r}
	it, err := frames.New(fs, frames.Options{
		FPS:     fps,
		Factory: cvt.New,
	})
	if err != nil {
		return nil, fmt.Errorf("edit: index: frames %s: %w", path, err)
	}
	defer func() { _ = it.Close() }()

	var (
		cached      []IndexedFrame
		cacheCapped bool
	)
	for {
		fr, err := it.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("edit: index: replay %s: %w", path, err)
		}
		if len(cached) >= maxCachedFrames {
			cacheCapped = true
			break
		}
		cached = append(cached, IndexedFrame{
			At:   fr.At,
			Snap: fr.Snapshot,
		})
	}

	return &Index{
		Path:        path,
		FileSize:    fi.Size(),
		Head:        hd,
		Theme:       theme,
		Meta:        meta,
		Doc:         doc,
		Marks:       ts.marks,
		frames:      cached,
		duration:    doc.Duration,
		activity:    ts.activity,
		truncated:   ts.truncated || fs.truncated,
		cacheCapped: cacheCapped,
	}, nil
}

// FrameAt returns the latest cached frame with At <= t. If t precedes the
// first cached frame, it returns the first frame. It returns false only when
// the index has no cached frames.
func (idx *Index) FrameAt(t time.Duration) (IndexedFrame, bool) {
	if idx == nil || len(idx.frames) == 0 {
		return IndexedFrame{}, false
	}
	i := sort.Search(len(idx.frames), func(i int) bool {
		return idx.frames[i].At > t
	})
	if i == 0 {
		return idx.frames[0], true
	}
	return idx.frames[i-1], true
}

// FrameCount returns the number of cached frames in the index.
func (idx *Index) FrameCount() int {
	if idx == nil {
		return 0
	}
	return len(idx.frames)
}

// Duration returns the recording duration captured from the event log.
func (idx *Index) Duration() time.Duration {
	if idx == nil {
		return 0
	}
	return idx.duration
}

// Truncated reports whether the recording ended with a torn tail
// (bin.ErrTruncated) when loaded.
func (idx *Index) Truncated() bool {
	if idx == nil {
		return false
	}
	return idx.truncated
}

// CacheCapped reports whether frame caching stopped at maxCachedFrames.
func (idx *Index) CacheCapped() bool {
	if idx == nil {
		return false
	}
	return idx.cacheCapped
}

// ActivityBuckets resamples the recorded KindOut byte-density histogram across
// [start, end] into n normalized values in [0, 1].
//
// Values are normalized by the maximum resampled bin within [start, end] with
// square-root scaling (math.Sqrt(bin/max)) so small typing bursts remain visible
// alongside large output dumps, and zoomed windows use the full [0, 1] range.
//
// The requested [start, end] window is not clamped to [0, duration]; intervals
// outside [0, duration] contribute zero. For n > 1, bin i covers the exact
// interval that TimeToCol rounds to column i (half-width bins at edges,
// full-width centered bins in the interior). Returns nil when idx is nil,
// n <= 0, end <= start, or the recording has no KindOut bytes.
func (idx *Index) ActivityBuckets(n int, start, end time.Duration) []float64 {
	if idx == nil || n <= 0 || end <= start || idx.activity.total <= 0 {
		return nil
	}
	out := make([]float64, n)
	if idx.activity.bucketNS == 0 {
		return out
	}

	bw := float64(idx.activity.bucketNS)
	winStart, winEnd := float64(start), float64(end)
	first, last, ok := activityBucketRange(winStart, winEnd, bw)
	if !ok {
		return out
	}

	var step float64
	if n > 1 {
		step = (winEnd - winStart) / float64(n-1)
	}
	durF := float64(idx.duration)
	for b := first; b <= last; b++ {
		count := idx.activity.buckets[b]
		if count == 0 {
			continue
		}
		b0 := float64(b) * bw
		// Include an event sitting exactly at duration when the window's
		// right edge lands on duration (half-open [start, end) would miss it).
		if idx.duration > 0 && winEnd == durF && b0 == durF {
			out[n-1] += float64(count)
			continue
		}
		accumulateActivityBucket(out, count, b0, bw, winStart, winEnd, step)
	}

	normalizeActivitySqrt(out)
	return out
}

func activityBucketRange(winStart, winEnd, bw float64) (first, last int, ok bool) {
	if winStart >= float64(activityBuckets)*bw || winEnd < 0 {
		return 0, 0, false
	}
	if winStart > 0 {
		first = int(math.Floor(winStart / bw))
	}
	last = activityBuckets - 1
	if hi := winEnd / bw; hi < float64(last) {
		last = int(math.Floor(hi))
	}
	return first, last, true
}

func accumulateActivityBucket(out []float64, count int64, b0, bw, winStart, winEnd, step float64) {
	lo := max(b0, winStart)
	hi := min(b0+bw, winEnd)
	if hi <= lo {
		return
	}
	n := len(out)
	if n == 1 {
		out[0] += float64(count) * ((hi - lo) / bw)
		return
	}
	iStart := min(max(int(math.Floor((lo-winStart)/step+0.5)), 0), n-1)
	iEnd := min(max(int(math.Floor((hi-winStart)/step+0.5)), 0), n-1)
	for i := iStart; i <= iEnd; i++ {
		o0 := max(winStart, winStart+(float64(i)-0.5)*step)
		o1 := min(winEnd, winStart+(float64(i)+0.5)*step)
		if ov := min(hi, o1) - max(lo, o0); ov > 0 {
			out[i] += float64(count) * (ov / bw)
		}
	}
}

func normalizeActivitySqrt(out []float64) {
	maxVal := slices.Max(out)
	if maxVal <= 0 {
		return
	}
	for i, v := range out {
		if v > 0 {
			out[i] = math.Sqrt(v / maxVal)
		}
	}
}

// IsVisible reports whether timestamp t is visible under doc's dedicated Trim
// bounds and, when showHidden is false, its SpanHidden spans. Trim bounds
// always apply regardless of showHidden.
func (idx *Index) IsVisible(t time.Duration, doc *Doc, showHidden bool) bool {
	dur := idx.effectiveDuration(doc)
	if t < 0 || t > dur {
		return false
	}
	skips := visibleSkips(doc, dur, showHidden)
	for _, r := range skips {
		if t >= r.start && t < r.end {
			return false
		}
	}
	return true
}

// NextVisibleTime returns the earliest visible timestamp >= max(t, 0) within
// [0, dur], skipping doc.Trim and (when showHidden is false) SpanHidden spans.
// It returns false when no visible timestamp exists at or after t.
func (idx *Index) NextVisibleTime(t time.Duration, doc *Doc, showHidden bool) (time.Duration, bool) {
	dur := idx.effectiveDuration(doc)
	cur := max(t, 0)
	if cur > dur {
		return 0, false
	}
	skips := visibleSkips(doc, dur, showHidden)
	for _, r := range skips {
		if cur >= r.start && cur < r.end {
			cur = r.end
		}
	}
	if cur > dur {
		return 0, false
	}
	return cur, true
}

// PrevVisibleTime returns the latest visible timestamp <= min(t, dur) within
// [0, dur], skipping doc.Trim and (when showHidden is false) SpanHidden spans.
// It returns false when no visible timestamp exists at or before t.
func (idx *Index) PrevVisibleTime(t time.Duration, doc *Doc, showHidden bool) (time.Duration, bool) {
	dur := idx.effectiveDuration(doc)
	cur := min(t, dur)
	if cur < 0 {
		return 0, false
	}
	skips := visibleSkips(doc, dur, showHidden)
	for i := len(skips) - 1; i >= 0; i-- {
		r := skips[i]
		if cur >= r.start && cur < r.end {
			cur = r.start - 1
		}
	}
	if cur < 0 {
		return 0, false
	}
	return cur, true
}

func (idx *Index) effectiveDuration(doc *Doc) time.Duration {
	if doc != nil && doc.Duration > 0 {
		return doc.Duration
	}
	return idx.Duration()
}

type skipInterval struct {
	start, end time.Duration // half-open [start, end)
}

// visibleSkips returns sorted, merged, disjoint half-open skip intervals
// covering doc.Trim (always) and SpanHidden spans (when !showHidden).
func visibleSkips(doc *Doc, dur time.Duration, showHidden bool) []skipInterval {
	if doc == nil {
		return nil
	}
	durEnd := time.Duration(math.MaxInt64)
	if dur < math.MaxInt64 {
		durEnd = dur + 1
	}

	var raw []skipInterval
	in := clampDuration(doc.Trim.In, 0, dur)
	out := doc.Trim.EffectiveOut(dur)
	if doc.Trim.Out > 0 && in >= out {
		return []skipInterval{{start: 0, end: durEnd}}
	}
	if in > 0 {
		raw = append(raw, skipInterval{start: 0, end: in})
	}
	if doc.Trim.Out > 0 && doc.Trim.Out < dur {
		raw = append(raw, skipInterval{start: out, end: durEnd})
	}

	if !showHidden {
		for _, s := range doc.Spans {
			if s.Type != event.SpanHidden || s.End <= s.Start {
				continue
			}
			start := clampDuration(s.Start, 0, dur)
			end := clampDuration(s.End, 0, dur)
			if end <= start {
				continue
			}
			if s.End >= dur {
				end = durEnd
			}
			raw = append(raw, skipInterval{start: start, end: end})
		}
	}

	if len(raw) <= 1 {
		return raw
	}
	slices.SortFunc(raw, func(a, b skipInterval) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(a.end, b.end)
	})
	merged := raw[:1]
	for _, r := range raw[1:] {
		last := &merged[len(merged)-1]
		if r.start <= last.end {
			last.end = max(last.end, r.end)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

package edit

import (
	"testing"
	"time"
)

func TestComputeLayoutModes(t *testing.T) {
	tests := []struct {
		name           string
		cols, rows     int
		drawer         bool
		wantMode       LayoutMode
		wantSpansEmpty bool
		wantStripEmpty bool
	}{
		{"standard 120x36", 120, 36, false, LayoutStandard, false, true},
		{"standard min 100x30", 100, 30, false, LayoutStandard, false, true},
		{"compact 99x30", 99, 30, false, LayoutCompact, true, false},
		{"compact 100x29", 100, 29, false, LayoutCompact, true, false},
		{"compact 80x24 collapsed", 80, 24, false, LayoutCompact, true, false},
		{"compact 80x24 drawer open", 80, 24, true, LayoutCompact, false, false},
		{"compact min 60x18", 60, 18, false, LayoutCompact, true, false},
		{"too small 59x17", 59, 17, false, LayoutTooSmall, true, true},
		{"too small 59x24", 59, 24, false, LayoutTooSmall, true, true},
		{"too small 80x17", 80, 17, false, LayoutTooSmall, true, true},
		{"too small 0x0", 0, 0, false, LayoutTooSmall, true, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := ComputeLayout(tc.cols, tc.rows, tc.drawer)
			if l.Mode != tc.wantMode {
				t.Fatalf("mode = %v, want %v", l.Mode, tc.wantMode)
			}
			if got := l.SpansPanel.Empty(); got != tc.wantSpansEmpty {
				t.Fatalf("SpansPanel.Empty() = %v, want %v (%+v)", got, tc.wantSpansEmpty, l.SpansPanel)
			}
			if got := l.SpanStrip.Empty(); got != tc.wantStripEmpty {
				t.Fatalf("SpanStrip.Empty() = %v, want %v (%+v)", got, tc.wantStripEmpty, l.SpanStrip)
			}
			assertLayoutInBounds(t, l)
			if !tc.drawer || l.Mode == LayoutStandard {
				assertNoTopLevelOverlap(t, l)
			}
		})
	}
}

func TestComputeLayoutStandard120x36(t *testing.T) {
	l := ComputeLayout(120, 36, false)
	if l.Mode != LayoutStandard {
		t.Fatalf("mode = %v, want standard", l.Mode)
	}
	if l.Header != (Rect{0, 0, 120, 1}) {
		t.Fatalf("Header = %+v", l.Header)
	}
	if l.PreviewOuter.X != 0 || l.PreviewOuter.Y != 1 || l.PreviewOuter.H != 21 {
		t.Fatalf("PreviewOuter = %+v", l.PreviewOuter)
	}
	if l.PreviewInner.X != 1 || l.PreviewInner.Y != 2 || l.PreviewInner.W != l.PreviewOuter.W-2 || l.PreviewInner.H != l.PreviewOuter.H-2 {
		t.Fatalf("PreviewInner = %+v (outer %+v)", l.PreviewInner, l.PreviewOuter)
	}
	if l.DetailsPanel.X != l.PreviewOuter.W || l.DetailsPanel.Y != 1 || l.DetailsPanel.H != 5 || l.DetailsPanel.X+l.DetailsPanel.W != 120 {
		t.Fatalf("DetailsPanel = %+v (previewW=%d)", l.DetailsPanel, l.PreviewOuter.W)
	}
	if l.SettingsPanel.X != l.PreviewOuter.W || l.SettingsPanel.Y != 6 || l.SettingsPanel.H != 4 || l.SettingsPanel.X+l.SettingsPanel.W != 120 {
		t.Fatalf("SettingsPanel = %+v (previewW=%d)", l.SettingsPanel, l.PreviewOuter.W)
	}
	if l.SpansPanel.X != l.PreviewOuter.W || l.SpansPanel.Y != 10 || l.SpansPanel.H != 12 || l.SpansPanel.X+l.SpansPanel.W != 120 {
		t.Fatalf("SpansPanel = %+v (previewW=%d)", l.SpansPanel, l.PreviewOuter.W)
	}
	if l.Transport != (Rect{0, 22, 120, 1}) {
		t.Fatalf("Transport = %+v", l.Transport)
	}
	if l.Timeline != (Rect{0, 23, 120, 11}) {
		t.Fatalf("Timeline = %+v", l.Timeline)
	}
	if l.Footer != (Rect{0, 34, 120, 1}) {
		t.Fatalf("Footer = %+v", l.Footer)
	}
	if l.Status != (Rect{0, 35, 120, 1}) {
		t.Fatalf("Status = %+v", l.Status)
	}

	assertTimelineSubRects(t, l)
}

func TestComputeLayoutCompact80x24(t *testing.T) {
	l := ComputeLayout(80, 24, false)
	if l.Mode != LayoutCompact {
		t.Fatalf("mode = %v, want compact", l.Mode)
	}
	if l.Header != (Rect{0, 0, 80, 1}) {
		t.Fatalf("Header = %+v", l.Header)
	}
	if l.PreviewOuter != (Rect{0, 1, 80, 13}) {
		t.Fatalf("PreviewOuter = %+v", l.PreviewOuter)
	}
	if l.PreviewInner != (Rect{1, 2, 78, 11}) {
		t.Fatalf("PreviewInner = %+v", l.PreviewInner)
	}
	if l.Transport != (Rect{0, 14, 80, 1}) {
		t.Fatalf("Transport = %+v", l.Transport)
	}
	if l.Timeline != (Rect{0, 15, 80, 6}) {
		t.Fatalf("Timeline = %+v", l.Timeline)
	}
	if l.SpanStrip != (Rect{0, 21, 80, 1}) {
		t.Fatalf("SpanStrip = %+v", l.SpanStrip)
	}
	if l.Footer != (Rect{0, 22, 80, 1}) {
		t.Fatalf("Footer = %+v", l.Footer)
	}
	if l.Status != (Rect{0, 23, 80, 1}) {
		t.Fatalf("Status = %+v", l.Status)
	}
	if !l.DetailsPanel.Empty() {
		t.Fatalf("expected empty DetailsPanel in compact mode, got %+v", l.DetailsPanel)
	}
	if !l.SettingsPanel.Empty() {
		t.Fatalf("expected empty SettingsPanel in compact mode, got %+v", l.SettingsPanel)
	}
	if !l.SpansPanel.Empty() {
		t.Fatalf("expected collapsed SpansPanel, got %+v", l.SpansPanel)
	}
	assertTimelineSubRects(t, l)
}

func TestRectContainsAndIntersects(t *testing.T) {
	r := Rect{X: 10, Y: 5, W: 4, H: 3}
	if !r.Contains(10, 5) || !r.Contains(13, 7) {
		t.Fatal("expected inclusive origin and last cell to be contained")
	}
	if r.Contains(9, 5) || r.Contains(14, 5) || r.Contains(10, 4) || r.Contains(10, 8) {
		t.Fatal("expected outside cells not to be contained")
	}
	if (Rect{}).Contains(0, 0) {
		t.Fatal("empty rect must not contain any cell")
	}
	if !r.Intersects(Rect{X: 13, Y: 7, W: 2, H: 2}) {
		t.Fatal("expected overlapping rects to intersect")
	}
	if r.Intersects(Rect{X: 14, Y: 5, W: 2, H: 3}) {
		t.Fatal("adjacent rects must not intersect")
	}
}

func TestHitMapPriority(t *testing.T) {
	var hm HitMap
	hm.Add(HitRegion{Kind: HitTrack, Rect: Rect{0, 0, 20, 3}, SpanIdx: -1, Priority: hitPriorityTrack})
	hm.Add(HitRegion{Kind: HitTrimIn, Rect: Rect{5, 0, 3, 3}, SpanIdx: -1, Priority: hitPriorityTrimHandle})
	hm.Add(HitRegion{Kind: HitPlayhead, Rect: Rect{6, 0, 3, 3}, SpanIdx: -1, Priority: hitPriorityPlayhead})
	hm.Add(HitRegion{Kind: HitButton, Rect: Rect{0, 0, 0, 1}, Button: BtnSave, SpanIdx: -1, Priority: hitPriorityButton}) // empty ignored

	if got, ok := hm.HitTest(2, 1); !ok || got.Kind != HitTrack {
		t.Fatalf("HitTest(2,1) = %+v, %v; want track", got, ok)
	}
	if got, ok := hm.HitTest(5, 1); !ok || got.Kind != HitTrimIn {
		t.Fatalf("HitTest(5,1) = %+v, %v; want trim_in", got, ok)
	}
	if got, ok := hm.HitTest(6, 1); !ok || got.Kind != HitPlayhead {
		t.Fatalf("HitTest(6,1) = %+v, %v; want playhead", got, ok)
	}
	if _, ok := hm.HitTest(25, 1); ok {
		t.Fatal("expected miss outside all regions")
	}

	// Equal priority resolves to the most recently added region.
	hm.Add(HitRegion{Kind: HitButton, Rect: Rect{5, 1, 1, 1}, Button: BtnPlay, SpanIdx: -1, Priority: hitPriorityButton})
	hm.Add(HitRegion{Kind: HitButton, Rect: Rect{5, 1, 1, 1}, Button: BtnSave, SpanIdx: -1, Priority: hitPriorityButton})
	if got, ok := hm.HitTest(5, 1); !ok || got.Button != BtnSave {
		t.Fatalf("tie-break HitTest(5,1) = %+v, %v; want BtnSave", got, ok)
	}
}

func TestTimeColRoundTrip(t *testing.T) {
	track := Rect{X: 1, Y: 25, W: 118, H: 2}
	dur := 16 * time.Second

	cases := []struct {
		name      string
		viewStart time.Duration
		viewEnd   time.Duration
	}{
		{"zoom 1x", 0, dur},
		{"zoom 4x start", 0, 4 * time.Second},
		{"zoom 4x middle", 6 * time.Second, 10 * time.Second},
		{"zoom 4x end", 12 * time.Second, dur},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TimeToCol(tc.viewStart, track, tc.viewStart, tc.viewEnd); got != track.X {
				t.Fatalf("TimeToCol(start) = %d, want %d", got, track.X)
			}
			if got := TimeToCol(tc.viewEnd, track, tc.viewStart, tc.viewEnd); got != track.X+track.W-1 {
				t.Fatalf("TimeToCol(end) = %d, want %d", got, track.X+track.W-1)
			}
			if got := TimeToCol(tc.viewStart-time.Second, track, tc.viewStart, tc.viewEnd); got != track.X {
				t.Fatalf("clamped left = %d, want %d", got, track.X)
			}
			if got := TimeToCol(tc.viewEnd+time.Second, track, tc.viewStart, tc.viewEnd); got != track.X+track.W-1 {
				t.Fatalf("clamped right = %d, want %d", got, track.X+track.W-1)
			}
			if got := ColToTime(track.X-5, track, tc.viewStart, tc.viewEnd); got != tc.viewStart {
				t.Fatalf("ColToTime left clamp = %v, want %v", got, tc.viewStart)
			}
			if got := ColToTime(track.X+track.W+5, track, tc.viewStart, tc.viewEnd); got != tc.viewEnd {
				t.Fatalf("ColToTime right clamp = %v, want %v", got, tc.viewEnd)
			}

			for col := track.X; col < track.X+track.W; col++ {
				ts := ColToTime(col, track, tc.viewStart, tc.viewEnd)
				if ts < tc.viewStart || ts > tc.viewEnd {
					t.Fatalf("col %d -> %v outside [%v, %v]", col, ts, tc.viewStart, tc.viewEnd)
				}
				back := TimeToCol(ts, track, tc.viewStart, tc.viewEnd)
				if back != col {
					t.Fatalf("col %d -> %v -> col %d", col, ts, back)
				}
			}

			// Every timestamp in the window maps within tolerance of half a cell.
			step := (tc.viewEnd - tc.viewStart) / 200
			cellDur := (tc.viewEnd - tc.viewStart) / time.Duration(track.W-1)
			tol := cellDur/2 + time.Millisecond
			for ts := tc.viewStart; ts <= tc.viewEnd; ts += step {
				col := TimeToCol(ts, track, tc.viewStart, tc.viewEnd)
				back := ColToTime(col, track, tc.viewStart, tc.viewEnd)
				diff := back - ts
				if diff < 0 {
					diff = -diff
				}
				if diff > tol {
					t.Fatalf("ts %v -> col %d -> %v (diff %v > tol %v)", ts, col, back, diff, tol)
				}
			}
		})
	}
}

func assertLayoutInBounds(t *testing.T, l Layout) {
	t.Helper()
	rects := []struct {
		name string
		r    Rect
	}{
		{"Header", l.Header},
		{"PreviewOuter", l.PreviewOuter},
		{"PreviewInner", l.PreviewInner},
		{"DetailsPanel", l.DetailsPanel},
		{"SettingsPanel", l.SettingsPanel},
		{"SpansPanel", l.SpansPanel},
		{"Transport", l.Transport},
		{"Timeline", l.Timeline},
		{"Ruler", l.Ruler},
		{"Track", l.Track},
		{"SceneLane", l.SceneLane},
		{"ActionStrip", l.ActionStrip},
		{"SpanStrip", l.SpanStrip},
		{"Footer", l.Footer},
		{"Status", l.Status},
	}
	for _, item := range rects {
		if item.r.Empty() {
			continue
		}
		if item.r.X < 0 || item.r.Y < 0 || item.r.X+item.r.W > l.Cols || item.r.Y+item.r.H > l.Rows {
			t.Errorf("%s out of bounds (%dx%d): %+v", item.name, l.Cols, l.Rows, item.r)
		}
	}
	for i, hr := range l.Hits.Regions {
		if hr.Rect.X < 0 || hr.Rect.Y < 0 || hr.Rect.X+hr.Rect.W > l.Cols || hr.Rect.Y+hr.Rect.H > l.Rows {
			t.Errorf("Hit[%d] (%v) out of bounds (%dx%d): %+v", i, hr.Kind, l.Cols, l.Rows, hr.Rect)
		}
	}
}

func assertNoTopLevelOverlap(t *testing.T, l Layout) {
	t.Helper()
	panels := []struct {
		name string
		r    Rect
	}{
		{"Header", l.Header},
		{"PreviewOuter", l.PreviewOuter},
		{"DetailsPanel", l.DetailsPanel},
		{"SettingsPanel", l.SettingsPanel},
		{"SpansPanel", l.SpansPanel},
		{"Transport", l.Transport},
		{"Timeline", l.Timeline},
		{"SpanStrip", l.SpanStrip},
		{"Footer", l.Footer},
		{"Status", l.Status},
	}
	for i := range panels {
		if panels[i].r.Empty() {
			continue
		}
		for j := i + 1; j < len(panels); j++ {
			if panels[j].r.Empty() {
				continue
			}
			if panels[i].r.Intersects(panels[j].r) {
				t.Errorf("overlap between %s %+v and %s %+v", panels[i].name, panels[i].r, panels[j].name, panels[j].r)
			}
		}
	}
}

func assertTimelineSubRects(t *testing.T, l Layout) {
	t.Helper()
	if !l.ActionStrip.Empty() {
		t.Fatalf("expected ActionStrip empty, got %+v", l.ActionStrip)
	}
	subs := []struct {
		name string
		r    Rect
	}{
		{"Ruler", l.Ruler},
		{"Track", l.Track},
		{"SceneLane", l.SceneLane},
	}
	inner := Rect{X: l.Timeline.X + 1, Y: l.Timeline.Y + 1, W: l.Timeline.W - 2, H: l.Timeline.H - 2}
	for i, s := range subs {
		if s.r.Empty() {
			t.Fatalf("%s is empty", s.name)
		}
		if s.r.X < inner.X || s.r.Y < inner.Y || s.r.X+s.r.W > inner.X+inner.W || s.r.Y+s.r.H > inner.Y+inner.H {
			t.Fatalf("%s %+v outside timeline inner %+v", s.name, s.r, inner)
		}
		for j := i + 1; j < len(subs); j++ {
			if s.r.Intersects(subs[j].r) {
				t.Fatalf("timeline overlap between %s %+v and %s %+v", s.name, s.r, subs[j].name, subs[j].r)
			}
		}
	}
	if l.SceneLane.Y != l.Timeline.Y+l.Timeline.H-2 {
		t.Fatalf("SceneLane.Y = %d, want directly above bottom border (%d)", l.SceneLane.Y, l.Timeline.Y+l.Timeline.H-2)
	}
	if l.Track.Y != l.Ruler.Y+1 || l.Track.Y+l.Track.H != l.SceneLane.Y {
		t.Fatalf("Track %+v should fill between Ruler %+v and SceneLane %+v", l.Track, l.Ruler, l.SceneLane)
	}
}

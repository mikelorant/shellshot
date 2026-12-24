package edit

import (
	"math"
	"time"
)

const (
	// MinStandardCols and MinStandardRows define the threshold for the
	// side-by-side standard layout with a persistent Spans panel.
	MinStandardCols = 100
	MinStandardRows = 30

	// MinCompactCols and MinCompactRows define the smallest terminal size
	// supported by the editor UI.
	MinCompactCols = 60
	MinCompactRows = 18
)

// Priority tiers for HitRegion resolution. Higher values win on overlap.
const (
	hitPriorityViewport   = 10
	hitPriorityTrack      = 20
	hitPriorityRuler      = 30
	hitPrioritySpanScene  = 50
	hitPrioritySpanHidden = 60
	hitPrioritySpanRow    = 70
	hitPriorityTrimHandle = 85
	hitPriorityPlayhead   = 90
	hitPriorityButton     = 100
)

// Rect is a 0-based terminal cell rectangle with origin (X, Y) and size (W, H).
type Rect struct {
	X int
	Y int
	W int
	H int
}

// Empty reports whether r has non-positive width or height.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Contains reports whether 0-based cell (x, y) lies inside r.
func (r Rect) Contains(x, y int) bool {
	if r.Empty() {
		return false
	}
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Intersects reports whether r and other share at least one terminal cell.
func (r Rect) Intersects(other Rect) bool {
	if r.Empty() || other.Empty() {
		return false
	}
	return r.X < other.X+other.W &&
		other.X < r.X+r.W &&
		r.Y < other.Y+other.H &&
		other.Y < r.Y+r.H
}

// HitKind identifies the interactive role of a HitRegion.
type HitKind uint8

const (
	HitNone HitKind = iota
	HitButton
	HitTrimIn
	HitTrimOut
	HitPlayhead
	HitRuler
	HitTrack
	HitSpanScene
	HitSpanHidden
	HitSpanRow
	HitViewport
)

// String returns a concise name for k.
func (k HitKind) String() string {
	switch k {
	case HitButton:
		return "button"
	case HitTrimIn:
		return "trim_in"
	case HitTrimOut:
		return "trim_out"
	case HitPlayhead:
		return "playhead"
	case HitRuler:
		return "ruler"
	case HitTrack:
		return "track"
	case HitSpanScene:
		return "span_scene"
	case HitSpanHidden:
		return "span_hidden"
	case HitSpanRow:
		return "span_row"
	case HitViewport:
		return "viewport"
	default:
		return "none"
	}
}

// ButtonID identifies a clickable control button rendered in the chrome.
type ButtonID uint8

const (
	BtnNone ButtonID = iota
	BtnPrev
	BtnStepBack
	BtnPlay
	BtnStepFwd
	BtnNext
	BtnSpeed
	BtnLoop
	BtnShowHidden
	BtnSave
	BtnHideSel
	BtnUnhide
	BtnSplit
	BtnAddScene
	BtnToggleList
)

// String returns a concise name for b.
func (b ButtonID) String() string {
	switch b {
	case BtnPrev:
		return "prev"
	case BtnStepBack:
		return "step_back"
	case BtnPlay:
		return "play"
	case BtnStepFwd:
		return "step_fwd"
	case BtnNext:
		return "next"
	case BtnSpeed:
		return "speed"
	case BtnLoop:
		return "loop"
	case BtnShowHidden:
		return "show_hidden"
	case BtnSave:
		return "save"
	case BtnHideSel:
		return "hide_sel"
	case BtnUnhide:
		return "unhide"
	case BtnSplit:
		return "split"
	case BtnAddScene:
		return "add_scene"
	case BtnToggleList:
		return "toggle_list"
	default:
		return "none"
	}
}

// HitRegion maps a screen rectangle to an interactive target.
// SpanIdx holds a 0-based index into Doc.Spans for span targets, or -1 otherwise.
type HitRegion struct {
	Kind     HitKind
	Rect     Rect
	Button   ButtonID
	SpanIdx  int
	Priority int
}

// HitMap stores interactive regions and resolves pointer hits by priority.
type HitMap struct {
	Regions []HitRegion
}

// Add appends r to the HitMap when its rectangle is non-empty.
func (h *HitMap) Add(r HitRegion) {
	if r.Rect.Empty() {
		return
	}
	h.Regions = append(h.Regions, r)
}

// HitTest returns the highest-priority region containing 0-based cell (x, y).
// On equal priority, the most recently added region wins (painter's order).
func (h HitMap) HitTest(x, y int) (HitRegion, bool) {
	found := false
	var best HitRegion
	for _, r := range h.Regions {
		if !r.Rect.Contains(x, y) {
			continue
		}
		if !found || r.Priority >= best.Priority {
			best = r
			found = true
		}
	}
	return best, found
}

// LayoutMode classifies the responsive editor layout for a terminal size.
type LayoutMode uint8

const (
	LayoutTooSmall LayoutMode = iota
	LayoutCompact
	LayoutStandard
)

// String returns a concise name for m.
func (m LayoutMode) String() string {
	switch m {
	case LayoutStandard:
		return "standard"
	case LayoutCompact:
		return "compact"
	default:
		return "too_small"
	}
}

// Layout contains computed panel geometry and baseline HitMap for a terminal size.
type Layout struct {
	Cols int
	Rows int
	Mode LayoutMode

	Header        Rect
	PreviewOuter  Rect
	PreviewInner  Rect
	DetailsPanel  Rect
	SettingsPanel Rect
	SpansPanel    Rect
	Transport     Rect
	Timeline      Rect
	Ruler         Rect
	Track         Rect
	SceneLane     Rect
	ActionStrip   Rect
	SpanStrip     Rect
	Footer        Rect
	Status        Rect

	DrawerOpen bool
	Hits       HitMap
}

// ComputeLayout computes responsive panel rectangles and baseline hit regions
// for a terminal of cols×rows cells. showListDrawer opens the overlay Spans
// drawer in LayoutCompact; in LayoutStandard the Spans panel is always visible.
func ComputeLayout(cols, rows int, showListDrawer bool) Layout {
	cols = max(0, cols)
	rows = max(0, rows)

	l := Layout{Cols: cols, Rows: rows}
	if cols < MinCompactCols || rows < MinCompactRows {
		l.Mode = LayoutTooSmall
		return l
	}

	l.Header = Rect{X: 0, Y: 0, W: cols, H: 1}
	l.Footer = Rect{X: 0, Y: rows - 2, W: cols, H: 1}
	l.Status = Rect{X: 0, Y: rows - 1, W: cols, H: 1}

	if cols >= MinStandardCols && rows >= MinStandardRows {
		l.Mode = LayoutStandard
		timelineH := clampInt(rows-25, 7, 11)
		timelineY := l.Footer.Y - timelineH
		transportY := timelineY - 1
		upperY := 1
		upperH := transportY - upperY

		spansW := clampInt(cols*29/100, 30, 40)
		previewW := cols - spansW

		l.PreviewOuter = Rect{X: 0, Y: upperY, W: previewW, H: upperH}
		l.PreviewInner = Rect{X: 1, Y: upperY + 1, W: previewW - 2, H: upperH - 2}
		const (
			detailsH  = 6
			settingsH = 5
		)
		switch {
		case upperH >= detailsH+settingsH+3:
			l.DetailsPanel = Rect{X: previewW, Y: upperY, W: spansW, H: detailsH}
			l.SettingsPanel = Rect{X: previewW, Y: upperY + detailsH, W: spansW, H: settingsH}
			l.SpansPanel = Rect{X: previewW, Y: upperY + detailsH + settingsH, W: spansW, H: upperH - detailsH - settingsH}
		case upperH >= settingsH+3:
			l.SettingsPanel = Rect{X: previewW, Y: upperY, W: spansW, H: settingsH}
			l.SpansPanel = Rect{X: previewW, Y: upperY + settingsH, W: spansW, H: upperH - settingsH}
		default:
			l.SpansPanel = Rect{X: previewW, Y: upperY, W: spansW, H: upperH}
		}
		l.Transport = Rect{X: 0, Y: transportY, W: cols, H: 1}
		l.Timeline = Rect{X: 0, Y: timelineY, W: cols, H: timelineH}
		l.DrawerOpen = false
	} else {
		l.Mode = LayoutCompact
		l.SpanStrip = Rect{X: 0, Y: l.Footer.Y - 1, W: cols, H: 1}
		timelineH := 6
		timelineY := l.SpanStrip.Y - timelineH
		transportY := timelineY - 1
		upperY := 1
		upperH := transportY - upperY

		l.PreviewOuter = Rect{X: 0, Y: upperY, W: cols, H: upperH}
		l.PreviewInner = Rect{X: 1, Y: upperY + 1, W: cols - 2, H: upperH - 2}
		l.Transport = Rect{X: 0, Y: transportY, W: cols, H: 1}
		l.Timeline = Rect{X: 0, Y: timelineY, W: cols, H: timelineH}

		if showListDrawer {
			l.DrawerOpen = true
			drawerW := clampInt(cols*45/100, 26, 34)
			l.SpansPanel = Rect{
				X: cols - drawerW,
				Y: upperY,
				W: drawerW,
				H: l.SpanStrip.Y - upperY,
			}
		}
	}

	// Timeline interior (1-cell border on all sides).
	innerX := l.Timeline.X + 1
	innerW := l.Timeline.W - 2
	innerY := l.Timeline.Y + 1

	l.Ruler = Rect{X: innerX, Y: innerY, W: innerW, H: 1}
	l.ActionStrip = Rect{}
	l.SceneLane = Rect{X: innerX, Y: l.Timeline.Y + l.Timeline.H - 2, W: innerW, H: 1}

	trackY := l.Ruler.Y + 1
	trackH := l.SceneLane.Y - trackY
	l.Track = Rect{X: innerX, Y: trackY, W: innerW, H: max(1, trackH)}

	// Populate baseline static hit regions. RenderChrome layers dynamic
	// buttons, handles, playhead, span blocks, and list rows on top.
	l.Hits.Add(HitRegion{
		Kind:     HitViewport,
		Rect:     l.PreviewInner,
		SpanIdx:  -1,
		Priority: hitPriorityViewport,
	})
	l.Hits.Add(HitRegion{
		Kind:     HitTrack,
		Rect:     l.Track,
		SpanIdx:  -1,
		Priority: hitPriorityTrack,
	})
	l.Hits.Add(HitRegion{
		Kind:     HitRuler,
		Rect:     l.Ruler,
		SpanIdx:  -1,
		Priority: hitPriorityRuler,
	})
	return l
}

// ColToTime maps terminal column x inside track to a timestamp in [viewStart, viewEnd].
// Columns outside track are clamped to the nearest window edge.
func ColToTime(x int, track Rect, viewStart, viewEnd time.Duration) time.Duration {
	if viewEnd <= viewStart || track.W <= 1 {
		return max(0, viewStart)
	}
	offset := x - track.X
	if offset <= 0 {
		return viewStart
	}
	span := track.W - 1
	if offset >= span {
		return viewEnd
	}
	frac := float64(offset) / float64(span)
	return viewStart + time.Duration(math.Round(frac*float64(viewEnd-viewStart)))
}

// TimeToCol maps timestamp t within [viewStart, viewEnd] to a terminal column
// inside track. Timestamps outside the window are clamped to the nearest edge.
func TimeToCol(t time.Duration, track Rect, viewStart, viewEnd time.Duration) int {
	if track.W <= 0 {
		return track.X
	}
	if track.W == 1 || viewEnd <= viewStart || t <= viewStart {
		return track.X
	}
	span := track.W - 1
	if t >= viewEnd {
		return track.X + span
	}
	frac := float64(t-viewStart) / float64(viewEnd-viewStart)
	return clampInt(track.X+int(math.Round(frac*float64(span))), track.X, track.X+span)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

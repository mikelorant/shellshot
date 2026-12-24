package edit

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
)

const (
	syncBegin = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"

	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiReverse = "\x1b[7m"

	fgRed     = "\x1b[38;5;203m"
	fgGreen   = "\x1b[38;5;114m"
	fgYellow  = "\x1b[38;5;221m"
	fgCyan    = "\x1b[38;5;80m"
	fgMuted   = "\x1b[38;5;244m"
	fgBorder  = "\x1b[38;5;240m"
	fgAccent  = "\x1b[38;5;111m"
	fgWhite   = "\x1b[38;5;255m"
	bgBar     = "\x1b[48;5;236m"
	bgSelect  = "\x1b[48;5;24m"
	bgWarn    = "\x1b[48;5;52m"
	bgHover   = "\x1b[48;5;238m"
	bgHidden  = "\x1b[48;5;53m"
	bgModal   = "\x1b[48;5;235m"
	bgTrimOut = "\x1b[48;5;234m"
)

// Selection represents an active timeline range selection.
type Selection struct {
	HasSel   bool
	SelStart time.Duration
	SelEnd   time.Duration
}

// Normalized returns [lo, hi] with lo <= hi.
func (s Selection) Normalized() (lo, hi time.Duration) {
	if s.SelStart <= s.SelEnd {
		return s.SelStart, s.SelEnd
	}
	return s.SelEnd, s.SelStart
}

// RenamePrompt holds state for the inline span-rename bar prompt.
type RenamePrompt struct {
	Active bool
	Input  string
}

// ViewState holds all inputs required to render one pure text-chrome frame.
type ViewState struct {
	FileName     string
	Doc          *Doc
	Playhead     time.Duration
	Playing      bool
	Speed        float64
	Loop         bool
	ShowHidden   bool
	Zoom         float64
	ViewStart    time.Duration
	ViewEnd      time.Duration
	Selection    Selection
	SelectedSpan int
	FocusSpans   bool
	DrawerOpen   bool
	QuitPrompt   bool
	HelpOpen     bool
	RenamePrompt RenamePrompt
	GraphicsMode string
	StatusToast  string
	CanUndo      bool
	CanRedo      bool
	SrcCols      int
	SrcRows      int
	Truncated    bool
	HoverButton  ButtonID
}

// RenderChrome renders the complete text UI chrome for layout and st wrapped
// in synchronized-update markers. It leaves layout.PreviewInner untouched so
// callers can layer Kitty graphics or fallback text preview inside it.
// Returned HitRegions combine layout.Hits with dynamic button, handle,
// playhead, span-block, and span-row targets guaranteed within terminal bounds.
func RenderChrome(layout Layout, st ViewState) (string, []HitRegion) {
	var b strings.Builder
	b.WriteString(syncBegin)

	if layout.Mode == LayoutTooSmall {
		renderTooSmall(&b, layout)
		b.WriteString(syncEnd)
		return b.String(), nil
	}

	var hits HitMap
	for _, r := range layout.Hits.Regions {
		if clamped, ok := clampRect(r.Rect, layout.Cols, layout.Rows); ok {
			r.Rect = clamped
			hits.Add(r)
		}
	}

	dur, kept, trimIn, trimOut, spans := docSnapshot(st.Doc)
	viewStart, viewEnd := normalizeViewWindow(dur, st.ViewStart, st.ViewEnd)
	zoom := st.Zoom
	if zoom <= 0 {
		if dur > 0 && viewEnd > viewStart {
			zoom = float64(dur) / float64(viewEnd-viewStart)
		} else {
			zoom = 1.0
		}
	}

	renderHeader(&b, layout, st, dur, kept, &hits)
	renderPreviewFrame(&b, layout, st)
	renderTransport(&b, layout, st, dur, kept, &hits)
	renderTimeline(&b, layout, st, dur, trimIn, trimOut, viewStart, viewEnd, zoom, spans, &hits)

	if layout.Mode == LayoutCompact && !layout.SpanStrip.Empty() {
		renderSpanStrip(&b, layout, st, spans, &hits)
	}
	if !layout.SpansPanel.Empty() {
		renderSpansPanel(&b, layout, st, spans, &hits)
	}

	renderFooter(&b, layout, st)
	renderStatus(&b, layout, st, zoom, kept)

	if st.HelpOpen {
		renderHelpModal(&b, layout)
	}

	b.WriteString(ansiReset)
	b.WriteString(syncEnd)

	return b.String(), hits.Regions
}

func renderTooSmall(b *strings.Builder, layout Layout) {
	if layout.Cols <= 0 || layout.Rows <= 0 {
		return
	}
	blank := strings.Repeat(" ", layout.Cols)
	for y := 0; y < layout.Rows; y++ {
		moveTo(b, 0, y)
		b.WriteString(ansiReset)
		b.WriteString(blank)
	}
	msg := fmt.Sprintf("Terminal too small (need >= %dx%d)", MinCompactCols, MinCompactRows)
	msg = ansi.Truncate(msg, layout.Cols, "")
	w := ansi.StringWidth(msg)
	x := max(0, (layout.Cols-w)/2)
	y := layout.Rows / 2
	moveTo(b, x, y)
	b.WriteString(ansiBold + fgYellow)
	b.WriteString(msg)
	b.WriteString(ansiReset)
}

func renderHeader(b *strings.Builder, layout Layout, st ViewState, dur, kept time.Duration, hits *HitMap) {
	r := layout.Header
	if r.Empty() {
		return
	}
	dirty := st.Doc != nil && st.Doc.Dirty()
	name := st.FileName
	if name == "" {
		name = "untitled.shot"
	}

	saveLabel := "[Save ^S]"
	saveW := ansi.StringWidth(saveLabel)
	saveX := r.X + r.W - saveW
	if saveX < r.X {
		saveX = r.X
	}
	saveStyle := bgBar + fgMuted
	if dirty {
		saveStyle = bgBar + ansiBold + fgGreen
	}
	if st.HoverButton == BtnSave {
		saveStyle = ansiReverse + ansiBold + fgGreen
	}

	// Build left section.
	left := " shellshot edit " + name
	if dirty {
		left += " ●"
	}
	if st.Truncated {
		left += " [torn]"
	}

	// Build right meta section (excluding Save badge).
	var metaParts []string
	if r.W >= 95 {
		metaParts = append(metaParts, fmt.Sprintf("%d×%d", layout.Cols, layout.Rows))
	}
	if st.SrcCols > 0 && st.SrcRows > 0 && r.W >= 90 {
		metaParts = append(metaParts, fmt.Sprintf("%d×%d src", st.SrcCols, st.SrcRows))
	}
	if dur > 0 {
		if kept < dur {
			metaParts = append(metaParts, fmt.Sprintf("%s → %s", formatShortDuration(dur), formatShortDuration(kept)))
		} else {
			metaParts = append(metaParts, formatShortDuration(dur))
		}
	}
	meta := ""
	if len(metaParts) > 0 {
		meta = strings.Join(metaParts, "  ") + "  "
	}

	availForLeft := r.W - saveW
	metaW := ansi.StringWidth(meta)
	if metaW >= availForLeft-6 {
		meta = ""
		metaW = 0
	}
	maxLeft := availForLeft - metaW
	left = fitPlain(left, maxLeft)
	leftW := ansi.StringWidth(left)
	gap := max(0, availForLeft-leftW-metaW)

	moveTo(b, r.X, r.Y)
	b.WriteString(bgBar)
	// Style dirty dot distinctly while keeping exact cell width.
	if dirty {
		if idx := strings.Index(left, "●"); idx >= 0 {
			b.WriteString(fgWhite + ansiBold)
			b.WriteString(left[:idx])
			b.WriteString(fgYellow + ansiBold + "●" + ansiReset + bgBar)
			b.WriteString(fgWhite + left[idx+len("●"):])
		} else {
			b.WriteString(fgWhite + ansiBold + left)
		}
	} else {
		b.WriteString(fgWhite + ansiBold + left)
	}
	b.WriteString(ansiReset + bgBar)
	if gap > 0 {
		b.WriteString(strings.Repeat(" ", gap))
	}
	if meta != "" {
		b.WriteString(fgCyan + meta + ansiReset + bgBar)
	}
	b.WriteString(saveStyle)
	b.WriteString(fitPlain(saveLabel, r.W-(saveX-r.X)))
	b.WriteString(ansiReset)

	addBoundedHit(hits, layout, HitRegion{
		Kind:     HitButton,
		Rect:     Rect{X: saveX, Y: r.Y, W: min(saveW, r.X+r.W-saveX), H: 1},
		Button:   BtnSave,
		SpanIdx:  -1,
		Priority: hitPriorityButton,
	})
}

func renderPreviewFrame(b *strings.Builder, layout Layout, st ViewState) {
	outer := layout.PreviewOuter
	if outer.Empty() || outer.W < 2 || outer.H < 2 {
		return
	}
	mode := st.GraphicsMode
	if mode == "" {
		mode = "TEXT"
	}
	var title string
	if strings.EqualFold(mode, "TEXT") {
		title = "Preview (TEXT PREVIEW)"
	} else if st.SrcCols > 0 && st.SrcRows > 0 {
		title = fmt.Sprintf("Preview (%s · %d×%d → %d×%d cells)",
			mode, st.SrcCols, st.SrcRows, layout.PreviewInner.W, layout.PreviewInner.H)
	} else {
		title = fmt.Sprintf("Preview (%s · %d×%d cells)",
			mode, layout.PreviewInner.W, layout.PreviewInner.H)
	}
	drawBoxBorderOnly(b, outer, title, fgBorder, fgAccent)
}

func renderTransport(b *strings.Builder, layout Layout, st ViewState, dur, kept time.Duration, hits *HitMap) {
	r := layout.Transport
	if r.Empty() {
		return
	}
	compact := r.W < 92

	moveTo(b, r.X, r.Y)
	b.WriteString(bgBar + strings.Repeat(" ", r.W) + ansiReset)

	type btnSpec struct {
		id     ButtonID
		label  string
		active bool
	}

	playLabel := "[▶ Play]"
	if st.Playing {
		playLabel = "[⏸ Pause]"
	}
	if compact {
		if st.Playing {
			playLabel = "[⏸]"
		} else {
			playLabel = "[▶]"
		}
	}

	leftBtns := []btnSpec{
		{BtnPrev, "[⏮]", false},
		{BtnStepBack, "[⏴]", false},
		{BtnPlay, playLabel, st.Playing},
		{BtnStepFwd, "[⏵]", false},
		{BtnNext, "[⏭]", false},
	}

	x := r.X + 1
	for _, btn := range leftBtns {
		w := ansi.StringWidth(btn.label)
		if x+w > r.X+r.W {
			break
		}
		writeButton(b, x, r.Y, btn.label, btn.active, st.HoverButton == btn.id)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: x, Y: r.Y, W: w, H: 1},
			Button:   btn.id,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
		x += w + 1
	}

	speed := st.Speed
	if speed <= 0 {
		speed = 1
	}
	speedLabel := fmt.Sprintf("[%gx]", speed)
	loopLabel := "[↻ Loop]"
	if compact {
		loopLabel = "[↻]"
	}
	eyeLabel := "[👁]"
	rightBtns := []btnSpec{
		{BtnSpeed, speedLabel, speed != 1},
		{BtnLoop, loopLabel, st.Loop},
		{BtnShowHidden, eyeLabel, st.ShowHidden},
	}

	rightTotal := 0
	for i, btn := range rightBtns {
		rightTotal += ansi.StringWidth(btn.label)
		if i+1 < len(rightBtns) {
			rightTotal++
		}
	}
	rightStart := r.X + r.W - 1 - rightTotal
	if rightStart > x {
		rx := rightStart
		for _, btn := range rightBtns {
			w := ansi.StringWidth(btn.label)
			writeButton(b, rx, r.Y, btn.label, btn.active, st.HoverButton == btn.id)
			addBoundedHit(hits, layout, HitRegion{
				Kind:     HitButton,
				Rect:     Rect{X: rx, Y: r.Y, W: w, H: 1},
				Button:   btn.id,
				SpanIdx:  -1,
				Priority: hitPriorityButton,
			})
			rx += w + 1
		}
	} else {
		rightStart = r.X + r.W
	}

	// Centered/middle timecode between transport buttons and right toggles.
	avail := rightStart - x - 1
	if avail >= 10 {
		playhead := clampDuration(st.Playhead, 0, max(dur, st.Playhead))
		tc := fmt.Sprintf("%s / %s", formatTimecode(playhead), formatTimecode(dur))
		if !compact && kept < dur {
			withKept := fmt.Sprintf("%s  (kept %s)", tc, formatShortDuration(kept))
			if ansi.StringWidth(withKept) <= avail {
				tc = withKept
			}
		}
		tc = fitPlain(tc, avail)
		moveTo(b, x+1, r.Y)
		b.WriteString(bgBar + fgWhite + tc + ansiReset)
	}
}

func renderTimeline(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	dur, trimIn, trimOut, viewStart, viewEnd time.Duration,
	zoom float64,
	spans []SpanItem,
	hits *HitMap,
) {
	tl := layout.Timeline
	if tl.Empty() {
		return
	}

	title := fmt.Sprintf("Timeline (zoom %.1fx)", zoom)
	if tl.W >= 86 {
		title = fmt.Sprintf("Timeline (zoom %.1fx · drag ruler=scrub · drag [ ]=trim · drag bar=select)", zoom)
	}
	drawBox(b, tl, title, fgBorder, fgAccent, "")

	renderRuler(b, layout.Ruler, viewStart, viewEnd)
	renderTrack(b, layout, st, dur, trimIn, trimOut, viewStart, viewEnd, spans, hits)
	renderSceneLane(b, layout, st, viewStart, viewEnd, spans, hits)
	renderActionStrip(b, layout, st, trimIn, trimOut, hits)
}

func renderRuler(b *strings.Builder, ruler Rect, viewStart, viewEnd time.Duration) {
	if ruler.Empty() {
		return
	}
	buf := make([]rune, ruler.W)
	for i := range buf {
		buf[i] = ' '
	}

	win := viewEnd - viewStart
	if win > 0 && ruler.W > 1 {
		step := chooseTickStep(win, ruler.W)
		first := (viewStart / step) * step
		if first < viewStart {
			first += step
		}
		lastLabelEnd := -2
		for t := first; t <= viewEnd; t += step {
			col := TimeToCol(t, ruler, viewStart, viewEnd) - ruler.X
			if col < 0 || col >= ruler.W {
				continue
			}
			label := formatTick(t, step)
			lrunes := []rune(label)
			if col <= lastLabelEnd || col+len(lrunes) > ruler.W {
				continue
			}
			copy(buf[col:], lrunes)
			lastLabelEnd = col + len(lrunes)
		}
	} else {
		copy(buf, []rune("0s"))
	}

	moveTo(b, ruler.X, ruler.Y)
	b.WriteString(fgMuted + string(buf) + ansiReset)
}

func renderTrack(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	dur, trimIn, trimOut, viewStart, viewEnd time.Duration,
	spans []SpanItem,
	hits *HitMap,
) {
	track := layout.Track
	if track.Empty() {
		return
	}
	barY := track.Y
	if track.H >= 3 {
		barY = track.Y + 1
	}

	selLo, selHi := st.Selection.Normalized()
	hasSel := st.Selection.HasSel && selHi > selLo

	// Pre-compute visible hidden span column intervals for styling and HitMap.
	type colSpan struct {
		idx      int
		startCol int
		endCol   int
	}
	var hiddenCols []colSpan
	for i, s := range spans {
		if s.Type != event.SpanHidden || s.End <= viewStart || s.Start >= viewEnd {
			continue
		}
		c0 := TimeToCol(s.Start, track, viewStart, viewEnd)
		c1 := TimeToCol(s.End, track, viewStart, viewEnd)
		if c1 < c0 {
			c1 = c0
		}
		hiddenCols = append(hiddenCols, colSpan{idx: i, startCol: c0, endCol: c1})
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitSpanHidden,
			Rect:     Rect{X: c0, Y: barY, W: c1 - c0 + 1, H: 1},
			SpanIdx:  i,
			Priority: hitPrioritySpanHidden,
		})
	}

	inVisible := dur > 0 && trimIn >= viewStart && trimIn <= viewEnd
	outVisible := dur > 0 && trimOut >= viewStart && trimOut <= viewEnd
	playVisible := dur >= 0 && st.Playhead >= viewStart && st.Playhead <= viewEnd

	inCol, outCol, playCol := -1, -1, -1
	if inVisible {
		inCol = TimeToCol(trimIn, track, viewStart, viewEnd)
		grabX := max(track.X, inCol-1)
		grabEnd := min(track.X+track.W-1, inCol+1)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitTrimIn,
			Rect:     Rect{X: grabX, Y: track.Y, W: grabEnd - grabX + 1, H: track.H},
			SpanIdx:  -1,
			Priority: hitPriorityTrimHandle,
		})
	}
	if outVisible {
		outCol = TimeToCol(trimOut, track, viewStart, viewEnd)
		grabX := max(track.X, outCol-1)
		grabEnd := min(track.X+track.W-1, outCol+1)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitTrimOut,
			Rect:     Rect{X: grabX, Y: track.Y, W: grabEnd - grabX + 1, H: track.H},
			SpanIdx:  -1,
			Priority: hitPriorityTrimHandle,
		})
	}
	if playVisible {
		playCol = TimeToCol(st.Playhead, track, viewStart, viewEnd)
		grabX := max(track.X, playCol-1)
		grabEnd := min(track.X+track.W-1, playCol+1)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitPlayhead,
			Rect:     Rect{X: grabX, Y: track.Y, W: grabEnd - grabX + 1, H: track.H},
			SpanIdx:  -1,
			Priority: hitPriorityPlayhead,
		})
	}

	// Render composite bar row.
	moveTo(b, track.X, barY)
	for col := track.X; col < track.X+track.W; col++ {
		t := ColToTime(col, track, viewStart, viewEnd)
		inHidden := false
		for _, hs := range hiddenCols {
			if col >= hs.startCol && col <= hs.endCol {
				inHidden = true
				break
			}
		}
		trimmed := dur > 0 && (t < trimIn || t > trimOut)
		selected := hasSel && t >= selLo && t <= selHi

		switch {
		case col == playCol:
			b.WriteString(ansiBold + fgWhite + "┃" + ansiReset)
		case col == inCol:
			b.WriteString(ansiBold + fgYellow + "[" + ansiReset)
		case col == outCol:
			b.WriteString(ansiBold + fgYellow + "]" + ansiReset)
		case inHidden:
			if st.ShowHidden {
				b.WriteString(bgHidden + fgRed + "▓" + ansiReset)
			} else {
				b.WriteString(ansiDim + fgRed + "▓" + ansiReset)
			}
		case selected:
			b.WriteString(bgSelect + fgCyan + "█" + ansiReset)
		case trimmed:
			b.WriteString(bgTrimOut + fgMuted + "░" + ansiReset)
		default:
			b.WriteString(fgAccent + "█" + ansiReset)
		}
	}

	// Optional marker row immediately underneath composite bar when track has room.
	if barY+1 < track.Y+track.H {
		markerY := barY + 1
		moveTo(b, track.X, markerY)
		buf := make([]rune, track.W)
		for i := range buf {
			buf[i] = ' '
		}
		for _, hs := range hiddenCols {
			off := hs.startCol - track.X
			if off >= 0 && off < track.W {
				buf[off] = '▲'
			}
		}
		if playCol >= track.X && playCol < track.X+track.W {
			buf[playCol-track.X] = '▲'
		}
		b.WriteString(fgMuted + string(buf) + ansiReset)
	}
}

func renderSceneLane(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	viewStart, viewEnd time.Duration,
	spans []SpanItem,
	hits *HitMap,
) {
	lane := layout.SceneLane
	if lane.Empty() {
		return
	}
	moveTo(b, lane.X, lane.Y)
	b.WriteString(fgBorder + strings.Repeat("─", lane.W) + ansiReset)

	for i, s := range spans {
		if s.Type != event.SpanScene || s.End <= viewStart || s.Start >= viewEnd {
			continue
		}
		c0 := TimeToCol(s.Start, lane, viewStart, viewEnd)
		c1 := TimeToCol(s.End, lane, viewStart, viewEnd)
		if c1 < c0 {
			c1 = c0
		}
		w := c1 - c0 + 1
		text := formatSceneBlock(s.Name, w)
		moveTo(b, c0, lane.Y)
		if i == st.SelectedSpan {
			b.WriteString(bgSelect + ansiBold + fgWhite + text + ansiReset)
		} else {
			b.WriteString(fgCyan + text + ansiReset)
		}
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitSpanScene,
			Rect:     Rect{X: c0, Y: lane.Y, W: w, H: 1},
			SpanIdx:  i,
			Priority: hitPrioritySpanScene,
		})
	}
}

func renderActionStrip(b *strings.Builder, layout Layout, st ViewState, trimIn, trimOut time.Duration, hits *HitMap) {
	strip := layout.ActionStrip
	if strip.Empty() {
		return
	}
	moveTo(b, strip.X, strip.Y)
	b.WriteString(strings.Repeat(" ", strip.W))

	hideLabel := "[H] Hide sel"
	unhideLabel := "[U] Unhide"
	hideW := ansi.StringWidth(hideLabel)
	unhideW := ansi.StringWidth(unhideLabel)

	unhideX := strip.X + strip.W - unhideW
	hideX := unhideX - 2 - hideW

	leftInfo := fmt.Sprintf("In %s  Out %s", formatClock(trimIn), formatClock(trimOut))
	if st.Selection.HasSel {
		lo, hi := st.Selection.Normalized()
		leftInfo += fmt.Sprintf("  Sel %s–%s", formatClock(lo), formatClock(hi))
	}
	if hideX > strip.X {
		moveTo(b, strip.X, strip.Y)
		b.WriteString(fgMuted + fitPlain(leftInfo, hideX-strip.X-1) + ansiReset)
	}

	if hideX >= strip.X {
		writeButton(b, hideX, strip.Y, hideLabel, st.Selection.HasSel, st.HoverButton == BtnHideSel)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: hideX, Y: strip.Y, W: hideW, H: 1},
			Button:   BtnHideSel,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
	}
	if unhideX >= strip.X {
		writeButton(b, unhideX, strip.Y, unhideLabel, false, st.HoverButton == BtnUnhide)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: unhideX, Y: strip.Y, W: unhideW, H: 1},
			Button:   BtnUnhide,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
	}
}

func renderSpanStrip(b *strings.Builder, layout Layout, st ViewState, spans []SpanItem, hits *HitMap) {
	r := layout.SpanStrip
	if r.Empty() {
		return
	}
	moveTo(b, r.X, r.Y)
	b.WriteString(bgBar + strings.Repeat(" ", r.W) + ansiReset)

	btnLabel := fmt.Sprintf("[L] list (%d)", len(spans))
	btnW := ansi.StringWidth(btnLabel)
	btnX := max(r.X, r.X+r.W-btnW-1)
	writeButton(b, btnX, r.Y, btnLabel, layout.DrawerOpen || st.DrawerOpen, st.HoverButton == BtnToggleList)
	addBoundedHit(hits, layout, HitRegion{
		Kind:     HitButton,
		Rect:     Rect{X: btnX, Y: r.Y, W: min(btnW, r.X+r.W-btnX), H: 1},
		Button:   BtnToggleList,
		SpanIdx:  -1,
		Priority: hitPriorityButton,
	})

	avail := max(0, btnX-r.X-2)
	var summary string
	if st.SelectedSpan >= 0 && st.SelectedSpan < len(spans) {
		s := spans[st.SelectedSpan]
		name := s.Name
		if name == "" {
			name = spanTypeLabel(s.Type)
		}
		summary = fmt.Sprintf("▸ %s: %s %s–%s", spanTypeLabel(s.Type), name, formatClock(s.Start), formatClock(s.End))
	} else if len(spans) == 0 {
		summary = "(no spans)"
	} else {
		summary = fmt.Sprintf("Spans: %d", len(spans))
	}
	if avail > 0 {
		moveTo(b, r.X+1, r.Y)
		b.WriteString(bgBar + fgWhite + fitPlain(summary, avail) + ansiReset)
	}
}

func renderSpansPanel(b *strings.Builder, layout Layout, st ViewState, spans []SpanItem, hits *HitMap) {
	p := layout.SpansPanel
	if p.Empty() || p.W < 4 || p.H < 3 {
		return
	}
	borderColor := fgBorder
	if st.FocusSpans || layout.DrawerOpen {
		borderColor = fgAccent
	}
	title := fmt.Sprintf("Spans (%d)", len(spans))
	drawBox(b, p, title, borderColor, fgAccent, bgModal)

	innerX := p.X + 1
	innerY := p.Y + 1
	innerW := p.W - 2
	innerH := p.H - 2
	if len(spans) == 0 {
		moveTo(b, innerX, innerY)
		b.WriteString(bgModal + fgMuted + fitPlain(" (no spans)", innerW) + ansiReset)
		return
	}

	rowsPerItem := 1
	if innerH >= 6 {
		rowsPerItem = 2
	}
	visible := max(1, innerH/rowsPerItem)
	startIdx := 0
	if st.SelectedSpan >= 0 && st.SelectedSpan < len(spans) {
		if st.SelectedSpan >= visible {
			startIdx = st.SelectedSpan - visible + 1
		}
	}
	if startIdx+visible > len(spans) {
		startIdx = max(0, len(spans)-visible)
	}

	rowY := innerY
	for i := startIdx; i < len(spans) && rowY < innerY+innerH; i++ {
		s := spans[i]
		selected := i == st.SelectedSpan
		active := st.Playhead >= s.Start && st.Playhead < s.End
		marker := "  "
		if selected {
			marker = "● "
		} else if active {
			marker = "▸ "
		}
		pill := spanTypeLabel(s.Type)
		pillColor := fgCyan
		if s.Type == event.SpanHidden {
			pillColor = fgRed
		}
		name := s.Name
		if name == "" {
			name = pill
		}

		rowBg := bgModal
		if selected {
			rowBg = bgSelect
		}

		spanRows := 1
		if rowsPerItem == 2 && rowY+1 < innerY+innerH {
			spanRows = 2
			line2 := fmt.Sprintf("   %s %s–%s", name, formatClock(s.Start), formatClock(s.End))

			moveTo(b, innerX, rowY)
			b.WriteString(rowBg)
			// Draw line 1 with colored pill.
			prefix := fitPlain(fmt.Sprintf("%s%02d  ", marker, i+1), innerW)
			rem := max(0, innerW-ansi.StringWidth(prefix))
			pillFit := fitPlain(pill, rem)
			pad := max(0, innerW-ansi.StringWidth(prefix)-ansi.StringWidth(pillFit))
			if selected {
				b.WriteString(ansiBold + fgYellow + prefix + pillColor + pillFit + ansiReset + rowBg + strings.Repeat(" ", pad))
			} else {
				b.WriteString(fgWhite + prefix + pillColor + pillFit + ansiReset + rowBg + strings.Repeat(" ", pad))
			}
			b.WriteString(ansiReset)

			moveTo(b, innerX, rowY+1)
			b.WriteString(rowBg + fgMuted + padRight(fitPlain(line2, innerW), innerW) + ansiReset)
		} else {
			line := fmt.Sprintf("%s%02d %s %s %s", marker, i+1, pill[:1], name, formatShortDuration(s.Duration()))
			moveTo(b, innerX, rowY)
			b.WriteString(rowBg)
			if selected {
				b.WriteString(ansiBold + fgWhite)
			} else {
				b.WriteString(pillColor)
			}
			b.WriteString(padRight(fitPlain(line, innerW), innerW) + ansiReset)
		}

		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitSpanRow,
			Rect:     Rect{X: innerX, Y: rowY, W: innerW, H: spanRows},
			SpanIdx:  i,
			Priority: hitPrioritySpanRow,
		})
		rowY += spanRows
	}
}

func renderFooter(b *strings.Builder, layout Layout, st ViewState) {
	r := layout.Footer
	if r.Empty() {
		return
	}
	var text string
	switch {
	case st.QuitPrompt:
		text = "Quit prompt active — choose [s] Save & quit, [d] Discard & quit, or [Esc/c] Cancel"
	case st.RenamePrompt.Active:
		text = "Renaming span — type new name, press [Enter] to apply or [Esc] to cancel"
	case st.HelpOpen:
		text = "Help overlay — press [?] or [Esc] to close"
	case layout.Mode == LayoutCompact:
		text = " Spc play  [/] trim  h hide  u unhide  L list  ^S save  ? help  q quit"
	default:
		undoTag := "^Z undo"
		if !st.CanUndo {
			undoTag = "^Z -undo"
		}
		redoTag := "^Y redo"
		if !st.CanRedo {
			redoTag = "^Y -redo"
		}
		text = fmt.Sprintf(" Space play  ,/. step  [/] trim  ←/→ scrub  h hide  u unhide  n/p jump  +/- zoom  %s %s  ^S save  q quit", undoTag, redoTag)
	}
	moveTo(b, r.X, r.Y)
	b.WriteString(fgMuted + padRight(fitPlain(text, r.W), r.W) + ansiReset)
}

func renderStatus(b *strings.Builder, layout Layout, st ViewState, zoom float64, kept time.Duration) {
	r := layout.Status
	if r.Empty() {
		return
	}
	moveTo(b, r.X, r.Y)
	switch {
	case st.QuitPrompt:
		msg := " Unsaved changes — [s] Save & quit  [d] Discard & quit  [Esc/c] Cancel"
		b.WriteString(bgWarn + ansiBold + fgYellow + padRight(fitPlain(msg, r.W), r.W) + ansiReset)
	case st.RenamePrompt.Active:
		msg := fmt.Sprintf(" Rename span: %s█  [Enter] Apply  [Esc] Cancel", st.RenamePrompt.Input)
		b.WriteString(bgSelect + ansiBold + fgWhite + padRight(fitPlain(msg, r.W), r.W) + ansiReset)
	case st.StatusToast != "":
		msg := " " + st.StatusToast
		b.WriteString(bgBar + fgWhite + padRight(fitPlain(msg, r.W), r.W) + ansiReset)
	default:
		state := "clean"
		if st.Doc != nil && st.Doc.Dirty() {
			state = "modified"
		}
		msg := fmt.Sprintf(" %s · zoom %.1fx · kept %s", state, zoom, formatShortDuration(kept))
		if st.Truncated {
			msg += " · torn tail (use -o to save)"
		}
		b.WriteString(bgBar + fgMuted + padRight(fitPlain(msg, r.W), r.W) + ansiReset)
	}
}

func renderHelpModal(b *strings.Builder, layout Layout) {
	lines := []string{
		"Playback   Space play/pause  ,/. step  ←/→ scrub  Home/End trim",
		"Trim       [ / ] set in/out  { / } clear  p / n jump boundary",
		"Edit       h hide sel  u unhide  x split  r rename  m mark sel",
		"Options    s speed  o loop  v show hidden  +/- zoom  0 reset",
		"List       Tab / L toggle spans  ↑/↓ or j/k select span",
		"History    ^Z undo  ^Y redo  ^S save  q quit",
		"",
		"Press ? or Esc to close",
	}
	w := min(layout.Cols-2, 68)
	h := min(layout.Rows-2, len(lines)+2)
	if w < 20 || h < 5 {
		return
	}
	x := (layout.Cols - w) / 2
	y := (layout.Rows - h) / 2
	box := Rect{X: x, Y: y, W: w, H: h}
	drawBox(b, box, "Keyboard Shortcuts", fgAccent, fgWhite, bgModal)
	innerW := w - 2
	for i := 0; i < h-2 && i < len(lines); i++ {
		moveTo(b, x+1, y+1+i)
		b.WriteString(bgModal + fgWhite + padRight(fitPlain(" "+lines[i], innerW), innerW) + ansiReset)
	}
}

func drawBox(b *strings.Builder, r Rect, title, borderStyle, titleStyle, fillBg string) {
	drawBoxBorderOnly(b, r, title, borderStyle, titleStyle)
	if fillBg == "" || r.W <= 2 || r.H <= 2 {
		return
	}
	blank := strings.Repeat(" ", r.W-2)
	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		moveTo(b, r.X+1, y)
		b.WriteString(fillBg + blank + ansiReset)
	}
}

func drawBoxBorderOnly(b *strings.Builder, r Rect, title, borderStyle, titleStyle string) {
	if r.W < 2 || r.H < 2 {
		return
	}
	innerW := r.W - 2
	top := borderStyle + "┌"
	if title != "" && innerW >= 4 {
		t := fitPlain(" "+title+" ", innerW-1)
		tw := ansi.StringWidth(t)
		top += "─" + ansiReset + titleStyle + t + ansiReset + borderStyle + strings.Repeat("─", max(0, innerW-1-tw))
	} else {
		top += strings.Repeat("─", innerW)
	}
	top += "┐" + ansiReset

	moveTo(b, r.X, r.Y)
	b.WriteString(top)

	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		moveTo(b, r.X, y)
		b.WriteString(borderStyle + "│" + ansiReset)
		moveTo(b, r.X+r.W-1, y)
		b.WriteString(borderStyle + "│" + ansiReset)
	}

	moveTo(b, r.X, r.Y+r.H-1)
	b.WriteString(borderStyle + "└" + strings.Repeat("─", innerW) + "┘" + ansiReset)
}

func writeButton(b *strings.Builder, x, y int, label string, active, hover bool) {
	moveTo(b, x, y)
	switch {
	case hover:
		b.WriteString(ansiReverse + ansiBold + fgWhite)
	case active:
		b.WriteString(bgSelect + ansiBold + fgCyan)
	default:
		b.WriteString(bgHover + fgWhite)
	}
	b.WriteString(label)
	b.WriteString(ansiReset)
}

func moveTo(b *strings.Builder, col, row int) {
	b.WriteString("\x1b[")
	b.WriteString(strconv.Itoa(row + 1))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(col + 1))
	b.WriteByte('H')
}

func docSnapshot(doc *Doc) (dur, kept, trimIn, trimOut time.Duration, spans []SpanItem) {
	if doc == nil {
		return 0, 0, 0, 0, nil
	}
	dur = max(0, doc.Duration)
	kept = doc.KeptDuration()
	trimIn = clampDuration(doc.Trim.In, 0, dur)
	trimOut = doc.Trim.EffectiveOut(dur)
	spans = doc.Spans
	return dur, kept, trimIn, trimOut, spans
}

func normalizeViewWindow(dur, start, end time.Duration) (time.Duration, time.Duration) {
	if dur <= 0 {
		return 0, 0
	}
	if end <= start {
		return 0, dur
	}
	start = clampDuration(start, 0, dur)
	end = clampDuration(end, 0, dur)
	if end <= start {
		return 0, dur
	}
	return start, end
}

func addBoundedHit(hits *HitMap, layout Layout, r HitRegion) {
	if clamped, ok := clampRect(r.Rect, layout.Cols, layout.Rows); ok {
		r.Rect = clamped
		hits.Add(r)
	}
}

func clampRect(r Rect, cols, rows int) (Rect, bool) {
	if r.Empty() || cols <= 0 || rows <= 0 {
		return Rect{}, false
	}
	x0 := max(0, r.X)
	y0 := max(0, r.Y)
	x1 := min(cols, r.X+r.W)
	y1 := min(rows, r.Y+r.H)
	if x1 <= x0 || y1 <= y0 {
		return Rect{}, false
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

func fitPlain(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return ansi.Truncate(s, 1, "")
	}
	return ansi.Truncate(s, maxW, "…")
}

func padRight(s string, width int) string {
	w := ansi.StringWidth(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func spanTypeLabel(t event.SpanType) string {
	if t == event.SpanHidden {
		return "hidden"
	}
	return "scene"
}

func formatSceneBlock(name string, width int) string {
	if width <= 0 {
		return ""
	}
	if width == 1 {
		return "│"
	}
	if width == 2 {
		return "[]"
	}
	inner := width - 2
	label := name
	if label == "" {
		label = "scene"
	}
	label = fitPlain(label, inner)
	lw := ansi.StringWidth(label)
	rem := inner - lw
	left := rem / 2
	right := rem - left
	return "[" + strings.Repeat("█", left) + label + strings.Repeat("█", right) + "]"
}

func formatShortDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := d.Seconds()
	if sec < 60 {
		return fmt.Sprintf("%.1fs", sec)
	}
	mins := int(sec) / 60
	rem := sec - float64(mins*60)
	return fmt.Sprintf("%d:%04.1f", mins, rem)
}

func formatTimecode(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalCentis := int(math.Round(d.Seconds() * 100))
	mins := totalCentis / 6000
	secs := (totalCentis / 100) % 60
	centis := totalCentis % 100
	return fmt.Sprintf("%02d:%02d.%02d", mins, secs, centis)
}

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	tenths := int(math.Round(d.Seconds() * 10))
	mins := tenths / 600
	secs := (tenths / 10) % 60
	t := tenths % 10
	return fmt.Sprintf("%d:%02d.%d", mins, secs, t)
}

func chooseTickStep(win time.Duration, width int) time.Duration {
	steps := []time.Duration{
		100 * time.Millisecond,
		250 * time.Millisecond,
		500 * time.Millisecond,
		time.Second,
		2 * time.Second,
		5 * time.Second,
		10 * time.Second,
		15 * time.Second,
		30 * time.Second,
		time.Minute,
		2 * time.Minute,
		5 * time.Minute,
	}
	maxTicks := max(2, width/9)
	target := win / time.Duration(maxTicks)
	for _, s := range steps {
		if s >= target {
			return s
		}
	}
	return steps[len(steps)-1]
}

func formatTick(t, step time.Duration) string {
	if step < time.Second {
		return fmt.Sprintf("%.1fs", t.Seconds())
	}
	if t >= time.Minute && t%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(t/time.Minute))
	}
	if t >= time.Minute {
		return fmt.Sprintf("%d:%02d", int(t/time.Minute), int((t%time.Minute)/time.Second))
	}
	return fmt.Sprintf("%ds", int(t.Seconds()))
}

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

	// Catppuccin-inspired 24-bit truecolor palette matching mock-main.svg.
	// Surfaces (backgrounds).
	bgCanvas        = "\x1b[48;2;15;17;23m"    // #0f1117 base canvas
	bgBar           = "\x1b[48;2;22;25;34m"    // #161922 bars / chrome
	bgPanel         = "\x1b[48;2;19;22;32m"    // #131620 recessed panels
	bgCard          = "\x1b[48;2;24;28;40m"    // #181c28 span card surface
	bgCardActive    = "\x1b[48;2;40;54;82m"    // #283652 active span card
	bgTrack         = "\x1b[48;2;26;31;46m"    // #1a1f2e subtle timeline track
	bgTrimOut       = "\x1b[48;2;17;19;26m"    // #11131a trimmed-out wing
	bgHidden        = "\x1b[48;2;36;24;32m"    // #241820 hidden span tint
	bgHiddenStrong  = "\x1b[48;2;61;30;42m"    // #3d1e2a strong hidden tint / badge
	bgPill          = "\x1b[48;2;38;44;59m"    // #262c3b default pill button
	bgPillHover     = "\x1b[48;2;47;55;76m"    // #2f374c hover pill button
	bgPillBlue      = "\x1b[48;2;43;63;102m"   // #2b3f66 active blue pill / selection
	bgPillGreen     = "\x1b[48;2;22;48;43m"    // #16302b saved / kept / loop ON pill
	bgPillYellow    = "\x1b[48;2;58;47;24m"    // #3a2f18 unsaved / trim pill
	bgPillPurple    = "\x1b[48;2;44;34;63m"    // #2c223f purple scene / badge pill
	bgPillCyan      = "\x1b[48;2;23;44;58m"    // #172c3a halfblock / cyan pill
	bgPrimaryBtn    = "\x1b[48;2;137;180;250m" // #89b4fa primary Play/Pause pill
	bgSaveDirty     = "\x1b[48;2;166;227;161m" // #a6e3a1 dirty Save pill
	bgWarn          = "\x1b[48;2;61;30;42m"    // #3d1e2a quit-dirty banner
	bgSelTrack      = "\x1b[48;2;28;50;82m"    // #1c3252 selected range on track
	bgSceneBlue     = "\x1b[48;2;28;41;66m"    // #1c2942 scene bar 0
	bgSceneGreen    = "\x1b[48;2;24;51;41m"    // #183329 scene bar 1
	bgScenePurple   = "\x1b[48;2;44;34;63m"    // #2c223f scene bar 2
	bgSceneBlueHi   = "\x1b[48;2;43;63;102m"   // #2b3f66 active scene bar 0
	bgSceneGreenHi  = "\x1b[48;2;31;71;56m"    // #1f4738 active scene bar 1
	bgScenePurpleHi = "\x1b[48;2;66;48;97m"    // #423061 active scene bar 2

	// Foregrounds.
	fgCanvas       = "\x1b[38;2;15;17;23m"    // #0f1117 dark text on bright pills
	fgText         = "\x1b[38;2;205;214;244m" // #cdd6f4 primary text
	fgBright       = "\x1b[38;2;226;232;240m" // #e2e8f0 bright white text
	fgWhite        = "\x1b[38;2;255;255;255m" // #ffffff playhead / high contrast
	fgMuted        = "\x1b[38;2;127;132;156m" // #7f849c muted labels
	fgDim          = "\x1b[38;2;108;112;134m" // #6c7086 dimmer metadata / ticks
	fgSubtle       = "\x1b[38;2;69;71;90m"    // #45475a subtle guides / baselines
	fgBorder       = "\x1b[38;2;47;55;76m"    // #2f374c rounded box border
	fgBorderSubtle = "\x1b[38;2;38;44;59m"    // #262c3b inner card divider
	fgBlue         = "\x1b[38;2;137;180;250m" // #89b4fa primary accent blue
	fgGreen        = "\x1b[38;2;166;227;161m" // #a6e3a1 saved / kept / loop green
	fgRed          = "\x1b[38;2;243;139;168m" // #f38ba8 hidden / redact pink-red
	fgYellow       = "\x1b[38;2;249;226;175m" // #f9e2af trim / unsaved yellow
	fgPurple       = "\x1b[38;2;203;166;247m" // #cba6f7 secondary purple
	fgCyan         = "\x1b[38;2;125;207;255m" // #7dcfff cyan / peak activity
	fgHiddenHatch  = "\x1b[38;2;140;64;92m"   // #8c405c hatch over #241820
	fgHiddenBright = "\x1b[38;2;196;92;130m"  // #c45c82 hatch when ShowHidden ON
	fgTrimHatch    = "\x1b[38;2;54;61;82m"    // #363d52 trimmed wing stipple
	fgBarMid       = "\x1b[38;2;108;154;232m" // #6c9ae8 mid activity bar
	fgBarBaseline  = "\x1b[38;2;58;69;98m"    // #3a4562 fallback baseline bar
)

type rgbStop struct {
	pos     float64
	r, g, b int
}

var (
	activityStopsNormal = []rgbStop{
		{0.00, 0x3b, 0x59, 0x98}, // #3b5998 deep blue
		{0.25, 0x4c, 0x74, 0xc2}, // #4c74c2 steel blue
		{0.55, 0x89, 0xb4, 0xfa}, // #89b4fa accent blue
		{0.82, 0x7d, 0xcf, 0xff}, // #7dcfff bright cyan
		{1.00, 0xb4, 0xf0, 0xff}, // #b4f0ff ice cyan
	}
	activityStopsSelected = []rgbStop{
		{0.00, 0x4c, 0x9f, 0xd6}, // #4c9fd6
		{0.55, 0x7d, 0xcf, 0xff}, // #7dcfff
		{1.00, 0xd0, 0xf7, 0xff}, // #d0f7ff
	}
	activityStopsTrimmed = []rgbStop{
		{0.00, 0x31, 0x37, 0x4a}, // #31374a
		{1.00, 0x58, 0x63, 0x82}, // #586382
	}
)

var eighthBlocks = [9]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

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

// RenamePrompt holds state for the inline span-rename or add-scene bar prompt.
type RenamePrompt struct {
	Active bool
	Create bool
	Start  time.Duration
	End    time.Duration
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
	FileSize     int64
	RecordedAt   time.Time
	Truncated    bool
	HoverButton  ButtonID
	// Activity holds optional normalized output-activity values in [0, 1],
	// typically one bucket per column of layout.Track.W. Nil or empty is safe.
	Activity []float64
	// Marks holds optional KindMark event markers rendered on the timeline ruler.
	Marks []Mark
	// InfoOpen displays the centered recording-info modal overlay when true.
	InfoOpen bool
}

type styledSeg struct {
	style string
	text  string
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

	renderHeader(&b, layout, st, &hits)
	renderPreviewFrame(&b, layout)
	renderTransport(&b, layout, st, dur, trimIn, trimOut, &hits)
	renderTimeline(&b, layout, st, dur, trimIn, trimOut, viewStart, viewEnd, zoom, spans, &hits)

	if layout.Mode == LayoutCompact && !layout.SpanStrip.Empty() {
		renderSpanStrip(&b, layout, st, spans, &hits)
	}
	if !layout.DetailsPanel.Empty() {
		renderDetailsPanel(&b, layout, st, dur, kept, spans)
	}
	if !layout.SettingsPanel.Empty() {
		renderSettingsPanel(&b, layout, st, &hits)
	}
	if layout.DrawerOpen && !layout.SpansPanel.Empty() {
		excludeHits(&hits, layout.SpansPanel)
	}
	if !layout.SpansPanel.Empty() {
		renderSpansPanel(&b, layout, st, spans, &hits)
	}

	renderFooter(&b, layout, st)
	renderStatus(&b, layout, st)

	if st.HelpOpen {
		renderHelpModal(&b, layout)
	} else if st.InfoOpen {
		renderInfoOverlay(&b, layout, st, dur, kept, trimIn, trimOut, spans)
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
		b.WriteString(bgCanvas)
		b.WriteString(blank)
	}
	msg := fmt.Sprintf("Terminal too small (need >= %dx%d)", MinCompactCols, MinCompactRows)
	msg = ansi.Truncate(msg, layout.Cols, "")
	w := ansi.StringWidth(msg)
	x := max(0, (layout.Cols-w)/2)
	y := layout.Rows / 2
	moveTo(b, x, y)
	b.WriteString(bgCanvas + ansiBold + fgYellow + msg + ansiReset)
}

func renderHeader(b *strings.Builder, layout Layout, st ViewState, hits *HitMap) {
	r := layout.Header
	if r.Empty() {
		return
	}
	dirty := st.Doc != nil && st.Doc.Dirty()
	name := st.FileName
	if name == "" {
		name = "untitled.shot"
	}

	// Clear entire header row with bar surface.
	fillRow(b, r.X, r.Y, r.W, bgBar)

	// Single right-aligned Save / Saved pill button.
	saveLabel := " Saved "
	saveStyle := bgPillGreen + fgGreen
	if dirty {
		saveLabel = " ● Save "
		saveStyle = bgSaveDirty + ansiBold + fgCanvas
	}
	if st.HoverButton == BtnSave {
		saveStyle = bgPillHover + ansiBold + fgWhite
	}
	saveW := ansi.StringWidth(saveLabel)
	saveX := r.X + r.W - saveW - 1
	if saveX < r.X {
		saveX = max(r.X, r.X+r.W-saveW)
	}

	availLeft := max(0, saveX-r.X-1)

	left := []styledSeg{
		{bgBar + ansiBold + fgBlue, " shellshot edit"},
		{bgBar, " "},
		{bgBar + ansiBold + fgBright, name},
	}
	if st.Truncated {
		left = append(left,
			styledSeg{bgBar, " "},
			styledSeg{bgHiddenStrong + ansiBold + fgRed, " TORN "},
		)
	}

	leftW := segsWidth(left)
	if leftW > availLeft {
		tornSeg := []styledSeg{}
		tornW := 0
		if st.Truncated {
			tornSeg = []styledSeg{
				{bgBar, " "},
				{bgHiddenStrong + ansiBold + fgRed, " TORN "},
			}
			tornW = segsWidth(tornSeg)
		}
		nameMax := max(4, availLeft-ansi.StringWidth(" shellshot edit ")-tornW)
		truncName := fitPlain(name, nameMax)
		left = []styledSeg{
			{bgBar + ansiBold + fgBlue, " shellshot edit"},
			{bgBar, " "},
			{bgBar + ansiBold + fgBright, truncName},
		}
		left = append(left, tornSeg...)
	}

	moveTo(b, r.X, r.Y)
	writeSegs(b, left)
	writeW := min(saveW, r.X+r.W-saveX)
	moveTo(b, saveX, r.Y)
	b.WriteString(ansiReset + saveStyle + fitPlain(saveLabel, writeW) + ansiReset)

	addBoundedHit(hits, layout, HitRegion{
		Kind:     HitButton,
		Rect:     Rect{X: saveX, Y: r.Y, W: writeW, H: 1},
		Button:   BtnSave,
		SpanIdx:  -1,
		Priority: hitPriorityButton,
	})
}

func renderPreviewFrame(b *strings.Builder, layout Layout) {
	outer := layout.PreviewOuter
	if outer.Empty() || outer.W < 2 || outer.H < 2 {
		return
	}
	drawBoxBorderOnly(b, outer, "Preview", fgBorder, fgBlue)
}

func renderDetailsPanel(b *strings.Builder, layout Layout, st ViewState, dur, kept time.Duration, spans []SpanItem) {
	p := layout.DetailsPanel
	if p.Empty() || p.W < 4 || p.H < 3 {
		return
	}
	drawBox(b, p, "Details", fgBorder, fgBlue, bgPanel)

	innerX := p.X + 1
	innerY := p.Y + 1
	innerW := p.W - 2
	innerH := p.H - 2

	type detailRow struct {
		label string
		segs  []styledSeg
	}

	keptSegs := []styledSeg{{bgPanel + fgGreen, formatShortDuration(kept)}}
	if dur > 0 && kept < dur {
		cut := dur - kept
		keptSegs = append(keptSegs, styledSeg{bgPanel + fgRed, fmt.Sprintf(" (−%s)", formatShortDuration(cut))})
	}

	rows := []detailRow{
		{"Source", []styledSeg{{bgPanel + fgText, formatSourceSummary(st.SrcCols, st.SrcRows, dur, st.FileSize)}}},
		{"Date  ", []styledSeg{{bgPanel + fgText, formatRecordedAt(st.RecordedAt)}}},
		{"Kept  ", keptSegs},
		{"Counts", []styledSeg{{bgPanel + fgText, formatCounts(spans, st.Marks)}}},
	}

	for i := 0; i < len(rows) && i < innerH; i++ {
		prefix := " " + rows[i].label + "  "
		valBudget := max(0, innerW-ansi.StringWidth(prefix))
		if valBudget <= 0 {
			continue
		}
		moveTo(b, innerX, innerY+i)
		b.WriteString(bgPanel + fgMuted + prefix)
		rem := valBudget
		for _, seg := range rows[i].segs {
			if rem <= 0 {
				break
			}
			txt := fitPlain(seg.text, rem)
			b.WriteString(seg.style + txt)
			rem -= ansi.StringWidth(txt)
		}
		b.WriteString(ansiReset)
	}
}

func renderSettingsPanel(b *strings.Builder, layout Layout, st ViewState, hits *HitMap) {
	p := layout.SettingsPanel
	if p.Empty() || p.W < 4 || p.H < 3 {
		return
	}
	drawBox(b, p, "Settings", fgBorder, fgBlue, bgPanel)

	innerX := p.X + 1
	innerY := p.Y + 1
	innerW := p.W - 2
	innerH := p.H - 2

	// Row 1: Speed selector (segmented control, clickable BtnSpeed cycles speed).
	if innerH >= 1 {
		speed := st.Speed
		if speed <= 0 {
			speed = 1
		}
		speeds := []float64{0.5, 1, 2, 4}
		label := " Speed   "
		labelW := ansi.StringWidth(label)
		if labelW <= innerW {
			moveTo(b, innerX, innerY)
			b.WriteString(bgPanel + fgMuted + label + ansiReset)

			sx := innerX + labelW
			groupStart := sx
			groupW := 0
			for _, sp := range speeds {
				lbl := fmt.Sprintf(" %g× ", sp)
				lw := ansi.StringWidth(lbl)
				if sx+lw > innerX+innerW {
					break
				}
				isCurrent := math.Abs(speed-sp) < 0.01
				style := bgPill + fgMuted
				if isCurrent {
					style = bgPillBlue + ansiBold + fgBlue
				}
				if st.HoverButton == BtnSpeed && isCurrent {
					style = bgPillHover + ansiBold + fgWhite
				}
				b.WriteString(style + lbl + ansiReset)
				sx += lw
				groupW += lw
			}
			if groupW > 0 {
				addBoundedHit(hits, layout, HitRegion{
					Kind:     HitButton,
					Rect:     Rect{X: groupStart, Y: innerY, W: groupW, H: 1},
					Button:   BtnSpeed,
					SpanIdx:  -1,
					Priority: hitPriorityButton,
				})
			}
		}
	}

	// Rows 2-3: Loop and Hidden toggles aligned with Details key/value grid.
	toggles := []struct {
		row     int
		label   string
		id      ButtonID
		on      bool
		onStyle string
	}{
		{1, " Loop    ", BtnLoop, st.Loop, bgPillGreen + ansiBold + fgGreen},
		{2, " Hidden  ", BtnShowHidden, st.ShowHidden, bgHiddenStrong + ansiBold + fgRed},
	}
	for _, tg := range toggles {
		if innerH < tg.row+1 {
			continue
		}
		labelW := ansi.StringWidth(tg.label)
		if labelW > innerW {
			continue
		}
		rowY := innerY + tg.row
		moveTo(b, innerX, rowY)
		b.WriteString(bgPanel + fgMuted + tg.label + ansiReset)

		val := " OFF "
		style := bgPill + fgMuted
		if tg.on {
			val = " ON  "
			style = tg.onStyle
		}
		if st.HoverButton == tg.id {
			style = bgPillHover + ansiBold + fgWhite
		}
		sx := innerX + labelW
		lw := ansi.StringWidth(val)
		if sx+lw > innerX+innerW {
			continue
		}
		b.WriteString(style + val + ansiReset)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: sx, Y: rowY, W: lw, H: 1},
			Button:   tg.id,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
	}
}

func renderTransport(b *strings.Builder, layout Layout, st ViewState, dur, trimIn, trimOut time.Duration, hits *HitMap) {
	r := layout.Transport
	if r.Empty() {
		return
	}
	fillRow(b, r.X, r.Y, r.W, bgBar)

	if layout.Mode == LayoutStandard {
		renderTransportStandard(b, layout, st, dur, trimIn, trimOut, hits)
		return
	}
	renderTransportCompact(b, layout, st, dur, hits)
}

func renderTransportStandard(b *strings.Builder, layout Layout, st ViewState, dur, trimIn, trimOut time.Duration, hits *HitMap) {
	r := layout.Transport
	type pillBtn struct {
		id    ButtonID
		label string
		style string
	}

	playLabel := " ▶ Play  "
	if st.Playing {
		playLabel = " ⏸ Pause "
	}
	playStyle := bgPrimaryBtn + ansiBold + fgCanvas
	if st.HoverButton == BtnPlay {
		playStyle = bgSaveDirty + ansiBold + fgCanvas
	}
	navStyle := func(id ButtonID) string {
		if st.HoverButton == id {
			return bgPillHover + ansiBold + fgWhite
		}
		return bgPill + fgText
	}
	btns := []pillBtn{
		{BtnPrev, " ⏮ ", navStyle(BtnPrev)},
		{BtnStepBack, " ⏴ ", navStyle(BtnStepBack)},
		{BtnPlay, playLabel, playStyle},
		{BtnStepFwd, " ⏵ ", navStyle(BtnStepFwd)},
		{BtnNext, " ⏭ ", navStyle(BtnNext)},
	}

	// Anchored In (left) and Out (right).
	inSegs := []styledSeg{
		{bgBar + fgMuted, "In "},
		{bgBar + fgYellow, formatClock(trimIn)},
	}
	inW := segsWidth(inSegs)
	inX := r.X + 1
	moveTo(b, inX, r.Y)
	writeSegs(b, inSegs)
	b.WriteString(ansiReset)

	effOut := effectiveTrimOut(dur, trimOut)
	outSegs := []styledSeg{
		{bgBar + fgMuted, "Out "},
		{bgBar + fgYellow, formatClock(effOut)},
	}
	outW := segsWidth(outSegs)
	outX := r.X + r.W - 1 - outW
	if outX > inX+inW {
		moveTo(b, outX, r.Y)
		writeSegs(b, outSegs)
		b.WriteString(ansiReset)
	}

	// Centered group: playback buttons + timecode (Sel is placed separately in the
	// trailing gap so toggling selection never shifts the buttons or timecode).
	btnsW := 0
	for i, btn := range btns {
		btnsW += ansi.StringWidth(btn.label)
		if i+1 < len(btns) {
			btnsW++
		}
	}
	playhead := clampDuration(st.Playhead, 0, max(dur, st.Playhead))
	tcSegs := []styledSeg{
		{bgBar + ansiBold + fgBright, formatTimecode(playhead)},
		{bgBar + fgMuted, " / " + formatTimecode(dur)},
	}
	tcW := segsWidth(tcSegs)

	var selSegs []styledSeg
	selW := 0
	if st.Selection.HasSel {
		lo, hi := st.Selection.Normalized()
		selText := fmt.Sprintf(" Sel %s–%s ", formatClock(lo), formatClock(hi))
		selSegs = []styledSeg{{bgPillBlue + fgCyan, selText}}
		selW = ansi.StringWidth(selText)
	}

	centerLeft := inX + inW + 2
	centerRight := outX - 2
	avail := max(0, centerRight-centerLeft)

	groupW := btnsW + 2 + tcW

	gx := centerLeft + max(0, (avail-groupW)/2)
	for _, btn := range btns {
		w := ansi.StringWidth(btn.label)
		if gx+w > centerRight {
			break
		}
		moveTo(b, gx, r.Y)
		b.WriteString(btn.style + btn.label + ansiReset)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: gx, Y: r.Y, W: w, H: 1},
			Button:   btn.id,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
		gx += w + 1
	}

	// Gap after last button (already incremented by 1).
	gx++
	if gx+tcW <= centerRight {
		moveTo(b, gx, r.Y)
		writeSegs(b, tcSegs)
		b.WriteString(ansiReset)
		tcEnd := gx + tcW
		selMinX := tcEnd + 2
		if selW > 0 && selMinX+selW <= centerRight {
			selAvail := centerRight - selMinX
			selX := selMinX + (selAvail-selW)/2
			moveTo(b, selX, r.Y)
			writeSegs(b, selSegs)
			b.WriteString(ansiReset)
		}
	}
}

func renderTransportCompact(b *strings.Builder, layout Layout, st ViewState, dur time.Duration, hits *HitMap) {
	r := layout.Transport
	type pillBtn struct {
		id    ButtonID
		label string
		style string
	}

	playLabel := " ▶ "
	if st.Playing {
		playLabel = " ⏸ "
	}
	playStyle := bgPrimaryBtn + ansiBold + fgCanvas
	if st.HoverButton == BtnPlay {
		playStyle = bgSaveDirty + ansiBold + fgCanvas
	}
	navStyle := func(id ButtonID) string {
		if st.HoverButton == id {
			return bgPillHover + ansiBold + fgWhite
		}
		return bgPill + fgText
	}
	leftBtns := []pillBtn{
		{BtnPrev, " ⏮ ", navStyle(BtnPrev)},
		{BtnStepBack, " ⏴ ", navStyle(BtnStepBack)},
		{BtnPlay, playLabel, playStyle},
		{BtnStepFwd, " ⏵ ", navStyle(BtnStepFwd)},
		{BtnNext, " ⏭ ", navStyle(BtnNext)},
	}

	x := r.X + 1
	for _, btn := range leftBtns {
		w := ansi.StringWidth(btn.label)
		if x+w > r.X+r.W {
			break
		}
		moveTo(b, x, r.Y)
		b.WriteString(btn.style + btn.label + ansiReset)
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
	speedLabel := fmt.Sprintf(" %g× ", speed)
	speedStyle := bgPill + fgText
	if math.Abs(speed-1) > 0.01 {
		speedStyle = bgPillBlue + ansiBold + fgBlue
	}
	if st.HoverButton == BtnSpeed {
		speedStyle = bgPillHover + ansiBold + fgWhite
	}

	loopLabel := " ↻ OFF "
	loopStyle := bgPill + fgMuted
	if st.Loop {
		loopLabel = " ↻ ON  "
		loopStyle = bgPillGreen + ansiBold + fgGreen
	}
	if st.HoverButton == BtnLoop {
		loopStyle = bgPillHover + ansiBold + fgWhite
	}

	hiddenLabel := " 👁 OFF "
	hiddenStyle := bgPill + fgMuted
	if st.ShowHidden {
		hiddenLabel = " 👁 ON  "
		hiddenStyle = bgHiddenStrong + ansiBold + fgRed
	}
	if st.HoverButton == BtnShowHidden {
		hiddenStyle = bgPillHover + ansiBold + fgWhite
	}

	rightControls := []pillBtn{
		{BtnSpeed, speedLabel, speedStyle},
		{BtnLoop, loopLabel, loopStyle},
		{BtnShowHidden, hiddenLabel, hiddenStyle},
	}

	rightTotal := 0
	for i, rc := range rightControls {
		rightTotal += ansi.StringWidth(rc.label)
		if i+1 < len(rightControls) {
			rightTotal++
		}
	}
	rightStart := r.X + r.W - 1 - rightTotal
	if rightStart > x {
		rx := rightStart
		for _, rc := range rightControls {
			w := ansi.StringWidth(rc.label)
			moveTo(b, rx, r.Y)
			b.WriteString(rc.style + rc.label + ansiReset)
			addBoundedHit(hits, layout, HitRegion{
				Kind:     HitButton,
				Rect:     Rect{X: rx, Y: r.Y, W: w, H: 1},
				Button:   rc.id,
				SpanIdx:  -1,
				Priority: hitPriorityButton,
			})
			rx += w + 1
		}
	} else {
		rightStart = r.X + r.W
	}

	avail := rightStart - x - 2
	if avail >= 10 {
		playhead := clampDuration(st.Playhead, 0, max(dur, st.Playhead))
		cur := formatTimecode(playhead)
		tot := " / " + formatTimecode(dur)
		segs := []styledSeg{
			{bgBar + ansiBold + fgBright, cur},
			{bgBar + fgMuted, tot},
		}
		tcW := segsWidth(segs)
		if tcW <= avail {
			tx := x + 1 + max(0, (avail-tcW)/2)
			moveTo(b, tx, r.Y)
			writeSegs(b, segs)
			b.WriteString(ansiReset)
		} else {
			plainTC := fitPlain(cur+tot, avail)
			moveTo(b, x+1, r.Y)
			b.WriteString(bgBar + fgBright + plainTC + ansiReset)
		}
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

	title := fmt.Sprintf("Timeline (zoom %.1f×)", zoom)
	// Always clear every interior row with bgPanel so stale glyphs (e.g. │) never linger.
	drawBox(b, tl, title, fgBorder, fgBlue, bgPanel)

	renderRuler(b, layout.Ruler, viewStart, viewEnd, st.Marks)
	renderTrack(b, layout, st, dur, trimIn, trimOut, viewStart, viewEnd, spans, hits)
	renderSceneLane(b, layout, st, viewStart, viewEnd, spans, hits)
}

func renderRuler(b *strings.Builder, ruler Rect, viewStart, viewEnd time.Duration, marks []Mark) {
	if ruler.Empty() {
		return
	}
	buf := make([]rune, ruler.W)
	isLabel := make([]bool, ruler.W)
	isMajor := make([]bool, ruler.W)
	isMark := make([]bool, ruler.W)
	for i := range buf {
		buf[i] = ' '
	}

	win := viewEnd - viewStart
	if win > 0 && ruler.W > 1 {
		step := chooseTickStep(win, ruler.W)
		minor := step / 2
		firstMinor := viewStart
		if minor > 0 {
			firstMinor = (viewStart / minor) * minor
			if firstMinor < viewStart {
				firstMinor += minor
			}
			for t := firstMinor; t <= viewEnd; {
				col := TimeToCol(t, ruler, viewStart, viewEnd) - ruler.X
				if col >= 0 && col < ruler.W {
					if t%step == 0 {
						buf[col] = '╵'
						isMajor[col] = true
					} else if buf[col] == ' ' {
						buf[col] = '·'
					}
				}
				if viewEnd-t < minor {
					break
				}
				t += minor
			}
		}

		first := (viewStart / step) * step
		if first < viewStart {
			first += step
		}
		lastLabelEnd := -1
		for t := first; t <= viewEnd; {
			col := TimeToCol(t, ruler, viewStart, viewEnd) - ruler.X
			if col >= 0 && col < ruler.W {
				label := formatTick(t, step)
				lrunes := []rune(label)
				if col > lastLabelEnd && col+len(lrunes) <= ruler.W {
					copy(buf[col:], lrunes)
					for k := 0; k < len(lrunes); k++ {
						isLabel[col+k] = true
					}
					lastLabelEnd = col + len(lrunes)
				}
			}
			if viewEnd-t < step {
				break
			}
			t += step
		}

		for _, m := range marks {
			if m.At < viewStart || m.At > viewEnd {
				continue
			}
			col := TimeToCol(m.At, ruler, viewStart, viewEnd) - ruler.X
			if col < 0 || col >= ruler.W || isLabel[col] {
				continue
			}
			buf[col] = '◆'
			isMark[col] = true
		}
	} else {
		for i, r := range []rune("0s") {
			if i < ruler.W {
				buf[i] = r
				isLabel[i] = true
			}
		}
	}

	moveTo(b, ruler.X, ruler.Y)
	curStyle := ""
	for i, ch := range buf {
		var style string
		switch {
		case isMark[i]:
			style = bgPanel + fgCyan
		case isLabel[i]:
			style = bgPanel + fgMuted
		case isMajor[i]:
			style = bgPanel + fgDim
		case ch == '·':
			style = bgPanel + fgSubtle
		default:
			style = bgPanel + fgDim
		}
		if style != curStyle {
			b.WriteString(style)
			curStyle = style
		}
		b.WriteRune(ch)
	}
	b.WriteString(ansiReset)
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

	selLo, selHi := st.Selection.Normalized()
	hasSel := st.Selection.HasSel && selHi > selLo

	// Pre-compute visible hidden span column intervals for styling, badges, and HitMap.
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
			Rect:     Rect{X: c0, Y: track.Y, W: c1 - c0 + 1, H: track.H},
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
			Rect:     Rect{X: grabX, Y: track.Y, W: grabEnd - grabX + 1, H: 1}, // cap row only so track body (even ┃) selects
			SpanIdx:  -1,
			Priority: hitPriorityPlayhead,
		})
	}

	// Pre-compute per-column flags and resampled activity values.
	isHidden := make([]bool, track.W)
	isTrimmed := make([]bool, track.W)
	isSelected := make([]bool, track.W)
	actUnits := make([]int, track.W)

	hasCapRow := track.H >= 4
	graphStartRow := 0
	if hasCapRow {
		graphStartRow = 1
	}
	graphH := track.H - graphStartRow
	maxUnits := graphH * 8

	hasActivity := len(st.Activity) > 0
	for off := 0; off < track.W; off++ {
		col := track.X + off
		t := ColToTime(col, track, viewStart, viewEnd)
		for _, hs := range hiddenCols {
			if col >= hs.startCol && col <= hs.endCol {
				isHidden[off] = true
				break
			}
		}
		isTrimmed[off] = dur > 0 && (t < trimIn || t > trimOut)
		isSelected[off] = hasSel && t >= selLo && t <= selHi
		if hasActivity {
			val := sampleActivity(st.Activity, off, track.W)
			units := int(math.Round(val * float64(maxUnits)))
			if val > 0 && units < 1 {
				units = 1
			}
			actUnits[off] = clampInt(units, 0, maxUnits)
		}
	}

	// Pre-compute optional "HIDDEN" label glyphs for wide hidden spans on the top row.
	hiddenLabel := make([]rune, track.W)
	if track.H >= 3 {
		tag := []rune("HIDDEN")
		for _, hs := range hiddenCols {
			spanW := hs.endCol - hs.startCol + 1
			if spanW >= len(tag)+2 {
				startOff := hs.startCol - track.X + (spanW-len(tag))/2
				for k, r := range tag {
					pos := startOff + k
					if pos >= 0 && pos < track.W {
						hiddenLabel[pos] = r
					}
				}
			}
		}
	}

	// Render EVERY row of layout.Track explicitly (zero stale cells).
	for row := 0; row < track.H; row++ {
		y := track.Y + row
		moveTo(b, track.X, y)
		curStyle := ""
		writeCell := func(style string, ch rune) {
			if style != curStyle {
				if curStyle != "" && (strings.Contains(curStyle, ansiBold) || strings.Contains(curStyle, ansiDim)) {
					b.WriteString(ansiReset)
				}
				b.WriteString(style)
				curStyle = style
			}
			b.WriteRune(ch)
		}

		for off := 0; off < track.W; off++ {
			col := track.X + off
			hid := isHidden[off]
			trim := isTrimmed[off]
			sel := isSelected[off]

			// Base cell background.
			cellBg := bgTrack
			switch {
			case hid:
				if st.ShowHidden {
					cellBg = bgHiddenStrong
				} else {
					cellBg = bgHidden
				}
			case sel:
				cellBg = bgSelTrack
			case trim:
				cellBg = bgTrimOut
			}

			// Playhead takes visual priority across the full track height.
			if col == playCol {
				if row == 0 {
					writeCell(cellBg+ansiBold+fgWhite, '▼')
				} else {
					writeCell(cellBg+ansiBold+fgWhite, '┃')
				}
				continue
			}

			// Full-height half-block yellow trim handles hugging the kept region.
			if col == inCol {
				writeCell(bgTrimOut+fgYellow, '▐')
				continue
			}
			if col == outCol {
				writeCell(bgTrimOut+fgYellow, '▌')
				continue
			}

			// Top cap row when track has room (shows HIDDEN badges cleanly).
			if hasCapRow && row == 0 {
				if hiddenLabel[off] != 0 {
					writeCell(bgHiddenStrong+ansiBold+fgRed, hiddenLabel[off])
				} else if hid {
					hatchFg := fgHiddenHatch
					if st.ShowHidden {
						hatchFg = fgHiddenBright
					}
					writeCell(cellBg+hatchFg, '╱')
				} else {
					writeCell(cellBg+fgSubtle, ' ')
				}
				continue
			}

			// Hidden label on row 0 when track.H == 3 (no separate cap row).
			if !hasCapRow && track.H == 3 && row == 0 && hiddenLabel[off] != 0 {
				writeCell(bgHiddenStrong+ansiBold+fgRed, hiddenLabel[off])
				continue
			}

			// Hidden span diagonal hatching.
			if hid {
				hatchFg := fgHiddenHatch
				if st.ShowHidden {
					hatchFg = fgHiddenBright
				}
				writeCell(cellBg+hatchFg, '╱')
				continue
			}

			// Multi-row eighth-block output activity graph.
			if hasActivity {
				rowFromBottom := track.H - 1 - row
				units := clampInt(actUnits[off]-rowFromBottom*8, 0, 8)
				if units > 0 {
					var frac float64
					if graphH <= 1 {
						frac = float64(units) / 8.0
					} else {
						frac = float64(rowFromBottom*8+units) / float64(maxUnits)
					}
					writeCell(cellBg+activityBarColor(frac, sel, trim), eighthBlocks[units])
				} else if trim {
					writeCell(cellBg+fgTrimHatch, '░')
				} else if row == track.H-1 {
					writeCell(cellBg+fgSubtle, '▁')
				} else {
					writeCell(cellBg, ' ')
				}
				continue
			}

			// Graceful baseline rendering when Activity is nil/empty.
			switch {
			case trim:
				if row == track.H-1 {
					writeCell(cellBg+fgTrimHatch, '▂')
				} else {
					writeCell(cellBg+fgTrimHatch, '░')
				}
			case sel:
				if track.H == 1 || row == track.H-1 {
					writeCell(cellBg+fgCyan, '▆')
				} else if row == track.H-2 && track.H >= 3 {
					writeCell(cellBg+fgBlue, '▂')
				} else {
					writeCell(cellBg, ' ')
				}
			default:
				if track.H == 1 {
					writeCell(cellBg+fgBarMid, '▃')
				} else if row == track.H-1 {
					writeCell(cellBg+fgBarBaseline, '▄')
				} else {
					writeCell(cellBg, ' ')
				}
			}
		}
		b.WriteString(ansiReset)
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
	b.WriteString(bgPanel + fgSubtle + strings.Repeat("─", lane.W) + ansiReset)

	scenePalette := [3]struct {
		bg   string
		bgHi string
		fg   string
	}{
		{bgSceneBlue, bgSceneBlueHi, fgBlue},
		{bgSceneGreen, bgSceneGreenHi, fgGreen},
		{bgScenePurple, bgScenePurpleHi, fgPurple},
	}

	sceneOrd := 0
	for i, s := range spans {
		if s.Type != event.SpanScene {
			continue
		}
		pal := scenePalette[sceneOrd%len(scenePalette)]
		sceneOrd++
		if s.End <= viewStart || s.Start >= viewEnd {
			continue
		}
		c0 := TimeToCol(s.Start, lane, viewStart, viewEnd)
		c1 := TimeToCol(s.End, lane, viewStart, viewEnd)
		if c1 < c0 {
			c1 = c0
		}
		w := c1 - c0 + 1
		selected := i == st.SelectedSpan

		barBg := pal.bg
		labelFg := pal.fg
		if selected {
			barBg = pal.bgHi
			labelFg = ansiBold + fgBright
		}

		moveTo(b, c0, lane.Y)
		if w == 1 {
			b.WriteString(barBg + pal.fg + "▎" + ansiReset)
		} else if w == 2 {
			b.WriteString(barBg + pal.fg + "▎" + fgSubtle + "▕" + ansiReset)
		} else {
			name := s.Name
			if name == "" {
				name = "scene"
			}
			inner := w - 2
			text := name
			if inner >= len("scene: ")+len(name) {
				text = "scene: " + name
			}
			text = fitPlain(text, inner)
			pad := max(0, inner-ansi.StringWidth(text))
			b.WriteString(barBg + pal.fg + "▎" + ansiReset + barBg + labelFg + text + ansiReset + barBg + strings.Repeat(" ", pad) + fgSubtle + "▕" + ansiReset)
		}

		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitSpanScene,
			Rect:     Rect{X: c0, Y: lane.Y, W: w, H: 1},
			SpanIdx:  i,
			Priority: hitPrioritySpanScene,
		})
	}
}

func renderSpanStrip(b *strings.Builder, layout Layout, st ViewState, spans []SpanItem, hits *HitMap) {
	r := layout.SpanStrip
	if r.Empty() {
		return
	}
	fillRow(b, r.X, r.Y, r.W, bgBar)

	btnLabel := fmt.Sprintf(" List (%d) ", len(spans))
	btnW := ansi.StringWidth(btnLabel)
	btnX := max(r.X, r.X+r.W-btnW-1)
	btnStyle := bgPill + fgText
	if layout.DrawerOpen || st.DrawerOpen {
		btnStyle = bgPillBlue + ansiBold + fgBlue
	}
	if st.HoverButton == BtnToggleList {
		btnStyle = bgPillHover + ansiBold + fgWhite
	}
	moveTo(b, btnX, r.Y)
	b.WriteString(btnStyle + fitPlain(btnLabel, r.X+r.W-btnX) + ansiReset)
	addBoundedHit(hits, layout, HitRegion{
		Kind:     HitButton,
		Rect:     Rect{X: btnX, Y: r.Y, W: min(btnW, r.X+r.W-btnX), H: 1},
		Button:   BtnToggleList,
		SpanIdx:  -1,
		Priority: hitPriorityButton,
	})

	avail := max(0, btnX-r.X-2)
	if avail <= 0 {
		return
	}
	moveTo(b, r.X+1, r.Y)
	if st.SelectedSpan >= 0 && st.SelectedSpan < len(spans) {
		s := spans[st.SelectedSpan]
		name := s.Name
		if name == "" {
			name = spanTypeLabel(s.Type)
		}
		badge := " SCENE "
		badgeStyle := bgPillBlue + ansiBold + fgBlue
		if s.Type == event.SpanHidden {
			badge = " HIDDEN "
			badgeStyle = bgHiddenStrong + ansiBold + fgRed
		}
		rest := fmt.Sprintf(" %s %s–%s", name, formatClock(s.Start), formatClock(s.End))
		if 2+ansi.StringWidth(badge)+ansi.StringWidth(rest) <= avail {
			b.WriteString(bgBar + fgMuted + "▸ " + ansiReset + badgeStyle + badge + ansiReset + bgBar + fgBright + rest + ansiReset)
		} else {
			summary := fmt.Sprintf("▸ %s: %s %s–%s", spanTypeLabel(s.Type), name, formatClock(s.Start), formatClock(s.End))
			b.WriteString(bgBar + fgBright + fitPlain(summary, avail) + ansiReset)
		}
	} else if len(spans) == 0 {
		b.WriteString(bgBar + fgMuted + fitPlain("(no spans)", avail) + ansiReset)
	} else {
		b.WriteString(bgBar + fgBright + fitPlain(fmt.Sprintf("Spans: %d", len(spans)), avail) + ansiReset)
	}
}

func renderSpansPanel(b *strings.Builder, layout Layout, st ViewState, spans []SpanItem, hits *HitMap) {
	p := layout.SpansPanel
	if p.Empty() || p.W < 4 || p.H < 3 {
		return
	}
	borderColor := fgBorder
	if st.FocusSpans || layout.DrawerOpen {
		borderColor = fgBlue
	}
	title := fmt.Sprintf("Spans (%d)", len(spans))
	drawBox(b, p, title, borderColor, fgBlue, bgPanel)

	innerX := p.X + 1
	innerY := p.Y + 1
	innerW := p.W - 2
	innerH := p.H - 2

	// Footer action pills inside Spans panel when there is vertical space.
	footerRows := 0
	if innerH >= 8 {
		footerRows = 2 // divider + pill row
	} else if innerH >= 5 {
		footerRows = 1 // pill row only
	}
	listH := innerH - footerRows

	if len(spans) == 0 {
		moveTo(b, innerX, innerY)
		b.WriteString(bgPanel + fgMuted + fitPlain(" (no spans)", innerW) + ansiReset)
	} else {
		// Pre-compute scene accent ordinals and nesting for hidden spans.
		accentOrd := make([]int, len(spans))
		nested := make([]bool, len(spans))
		ord := 0
		for i, s := range spans {
			if s.Type == event.SpanScene {
				accentOrd[i] = ord
				ord++
			} else {
				for _, cand := range spans {
					if cand.Type == event.SpanScene && cand.Start <= s.Start && s.End <= cand.End {
						nested[i] = true
						break
					}
				}
			}
		}

		sceneAccents := [3]struct {
			fg      string
			badgeBg string
		}{
			{fgBlue, bgPillBlue},
			{fgGreen, bgPillGreen},
			{fgPurple, bgPillPurple},
		}

		rowsPerItem := 1
		useGap := false
		if listH >= 6 {
			rowsPerItem = 2
			if len(spans)*3-1 <= listH {
				useGap = true
			}
		}
		stride := rowsPerItem
		if useGap {
			stride = 3
		}
		visible := max(1, (listH+1)/stride)
		startIdx := 0
		if st.SelectedSpan >= 0 && st.SelectedSpan < len(spans) {
			if st.SelectedSpan >= visible {
				startIdx = st.SelectedSpan - visible + 1
			}
		}
		if startIdx+visible > len(spans) {
			startIdx = max(0, len(spans)-visible)
		}

		var dur time.Duration
		if st.Doc != nil {
			dur = max(0, st.Doc.Duration)
		}
		rowY := innerY
		for i := startIdx; i < len(spans) && rowY < innerY+listH; i++ {
			s := spans[i]
			selected := i == st.SelectedSpan
			inPlayhead := (st.Playhead >= s.Start && st.Playhead < s.End) ||
				(dur > 0 && st.Playhead == dur && s.End == dur)
			isHidden := s.Type == event.SpanHidden
			isNested := isHidden && nested[i] && innerW >= 22

			var accentFg, badgeBg, badgeText string
			if isHidden {
				accentFg = fgRed
				badgeBg = bgHiddenStrong
				badgeText = " HIDDEN "
			} else {
				sa := sceneAccents[accentOrd[i]%len(sceneAccents)]
				accentFg = sa.fg
				badgeBg = sa.badgeBg
				badgeText = " SCENE "
			}

			cardBg := bgCard
			leftBar := "▍"
			if selected {
				leftBar = "▌"
				if isHidden {
					cardBg = bgHiddenStrong
				} else {
					cardBg = bgCardActive
				}
			} else if isHidden {
				cardBg = bgHidden
			}

			name := s.Name
			if name == "" {
				name = spanTypeLabel(s.Type)
			}

			indentW := 0
			if isNested {
				indentW = 2
			}
			cardX := innerX + indentW
			cardW := innerW - indentW

			drawIndent := func(y int, last bool) {
				if isNested {
					moveTo(b, innerX, y)
					conn := "│ "
					if last {
						conn = "╰ "
					}
					b.WriteString(bgPanel + fgSubtle + conn + ansiReset)
				}
			}

			spanRows := 1
			if rowsPerItem == 2 && rowY+1 < innerY+listH {
				spanRows = 2

				// Line 1: ▍ [BADGE] 01 · name               ▼
				drawIndent(rowY, false)
				moveTo(b, cardX, rowY)

				rightBadge := ""
				rightStyle := cardBg + fgMuted
				if inPlayhead {
					rightBadge = "▼ "
					rightStyle = cardBg + ansiBold + fgWhite
				}
				rightW := ansi.StringWidth(rightBadge)

				leftW := 1 + 1 + ansi.StringWidth(badgeText) + 1 // ▍ + sp + badge + sp
				nameBudget := max(0, cardW-leftW-rightW)
				idxPrefix := fmt.Sprintf("%02d · ", i+1)
				titleText := idxPrefix + name
				if ansi.StringWidth(titleText) > nameBudget {
					titleText = name
				}
				titleText = fitPlain(titleText, nameBudget)
				titleW := ansi.StringWidth(titleText)
				gap := max(0, cardW-leftW-titleW-rightW)

				titleFg := fgBright
				if !selected && isHidden {
					titleFg = fgText
				}
				b.WriteString(cardBg + accentFg + leftBar +
					cardBg + " " +
					badgeBg + ansiBold + accentFg + badgeText +
					ansiReset + cardBg + " " +
					ansiBold + titleFg + titleText +
					ansiReset + cardBg + strings.Repeat(" ", gap) +
					rightStyle + rightBadge + ansiReset)

				// Line 2: ▍ 00:00.00 → 00:04.20             4.2s
				drawIndent(rowY+1, true)
				moveTo(b, cardX, rowY+1)
				durText := formatShortDuration(s.Duration())
				durStyle := cardBg + fgDim
				if isHidden {
					durText = "−" + durText
					durStyle = cardBg + fgRed
				} else if selected {
					durStyle = cardBg + fgText
				}
				durText += " "
				durW := ansi.StringWidth(durText)
				timeText := fmt.Sprintf("%s → %s", formatTimecode(s.Start), formatTimecode(s.End))
				timeBudget := max(0, cardW-2-durW)
				if ansi.StringWidth(timeText) > timeBudget {
					timeText = fmt.Sprintf("%s–%s", formatClock(s.Start), formatClock(s.End))
				}
				timeText = fitPlain(timeText, timeBudget)
				gap2 := max(0, cardW-2-ansi.StringWidth(timeText)-durW)

				b.WriteString(cardBg + accentFg + leftBar +
					cardBg + " " +
					fgMuted + timeText +
					cardBg + strings.Repeat(" ", gap2) +
					durStyle + durText + ansiReset)
			} else {
				// Compact 1-row card.
				drawIndent(rowY, true)
				moveTo(b, cardX, rowY)
				durText := formatShortDuration(s.Duration()) + " "
				durW := ansi.StringWidth(durText)
				tag := "S"
				if isHidden {
					tag = "H"
				}
				marker := ""
				if selected {
					marker = "▸ "
				}
				rightBadge := ""
				if inPlayhead {
					rightBadge = "▼ "
				}
				rightW := ansi.StringWidth(rightBadge)
				labelBudget := max(0, cardW-2-durW-rightW)
				label := fitPlain(fmt.Sprintf("%s%02d %s %s", marker, i+1, tag, name), labelBudget)
				gap := max(0, cardW-2-ansi.StringWidth(label)-durW-rightW)
				nameFg := fgText
				if selected {
					nameFg = ansiBold + fgBright
				}
				rightOut := ""
				if inPlayhead {
					rightOut = cardBg + ansiBold + fgWhite + rightBadge
				}
				b.WriteString(cardBg + accentFg + leftBar +
					cardBg + " " +
					nameFg + label +
					cardBg + strings.Repeat(" ", gap) +
					ansiReset + cardBg + fgDim + durText +
					rightOut + ansiReset)
			}

			addBoundedHit(hits, layout, HitRegion{
				Kind:     HitSpanRow,
				Rect:     Rect{X: innerX, Y: rowY, W: innerW, H: spanRows},
				SpanIdx:  i,
				Priority: hitPrioritySpanRow,
			})
			rowY += spanRows
			if useGap && rowY < innerY+listH {
				// Subtle spacer row already filled with bgPanel by drawBox.
				rowY++
			}
		}
	}

	// Render Spans panel footer action pills.
	if footerRows > 0 {
		btnY := innerY + innerH - 1
		if footerRows == 2 {
			moveTo(b, innerX, btnY-1)
			b.WriteString(bgPanel + fgBorderSubtle + strings.Repeat("─", innerW) + ansiReset)
		}

		type panelPill struct {
			id    ButtonID
			label string
			style string
		}
		hideStyle := bgPill + fgText
		if st.Selection.HasSel {
			hideStyle = bgHiddenStrong + ansiBold + fgRed
		}
		if st.HoverButton == BtnHideSel {
			hideStyle = bgPillHover + ansiBold + fgWhite
		}
		unhideStyle := bgPill + fgText
		if st.HoverButton == BtnUnhide {
			unhideStyle = bgPillHover + ansiBold + fgWhite
		}
		splitStyle := bgPill + fgText
		if st.HoverButton == BtnSplit {
			splitStyle = bgPillHover + ansiBold + fgWhite
		}
		addStyle := bgPill + fgText
		if st.Selection.HasSel {
			addStyle = bgPillBlue + ansiBold + fgBlue
		}
		if st.HoverButton == BtnAddScene {
			addStyle = bgPillHover + ansiBold + fgWhite
		}
		pills := []panelPill{
			{BtnHideSel, " Hide ", hideStyle},
			{BtnUnhide, " Unhide ", unhideStyle},
			{BtnSplit, " Split ", splitStyle},
			{BtnAddScene, " Add ", addStyle},
		}

		// Keep padded labels when they fit; tighten to compact labels on narrow
		// sidebars (e.g. 100×30 where innerW == 28) so all four pills stay visible.
		const gap = 1
		totalPillsWidth := func(ps []panelPill) int {
			w := 0
			for _, pl := range ps {
				w += ansi.StringWidth(pl.label)
			}
			if len(ps) > 1 {
				w += gap * (len(ps) - 1)
			}
			return w
		}
		if totalPillsWidth(pills) > innerW {
			pills = []panelPill{
				{BtnHideSel, "Hide", hideStyle},
				{BtnUnhide, "Unhide", unhideStyle},
				{BtnSplit, "Split", splitStyle},
				{BtnAddScene, "Add", addStyle},
			}
		}

		px := innerX + 1
		if innerW < 25 || totalPillsWidth(pills)+1 > innerW {
			px = innerX
		}
		for _, pl := range pills {
			pw := ansi.StringWidth(pl.label)
			if px+pw > innerX+innerW {
				break
			}
			moveTo(b, px, btnY)
			b.WriteString(pl.style + pl.label + ansiReset)
			addBoundedHit(hits, layout, HitRegion{
				Kind:     HitButton,
				Rect:     Rect{X: px, Y: btnY, W: pw, H: 1},
				Button:   pl.id,
				SpanIdx:  -1,
				Priority: hitPriorityButton,
			})
			px += pw + gap
		}
	}
}

func renderFooter(b *strings.Builder, layout Layout, st ViewState) {
	r := layout.Footer
	if r.Empty() {
		return
	}
	fillRow(b, r.X, r.Y, r.W, bgCanvas)

	type hintPair struct {
		key   string
		desc  string
		muted bool
	}

	var pairs []hintPair
	switch {
	case st.QuitPrompt:
		pairs = []hintPair{
			{"s", "Save & quit", false},
			{"d", "Discard & quit", false},
			{"Esc/c", "Cancel", false},
		}
	case st.RenamePrompt.Active && st.RenamePrompt.Create:
		pairs = []hintPair{
			{"Enter", "Create scene", false},
			{"Esc", "Cancel", false},
		}
	case st.RenamePrompt.Active:
		pairs = []hintPair{
			{"Enter", "Apply rename", false},
			{"Esc", "Cancel", false},
		}
	case st.HelpOpen:
		pairs = []hintPair{
			{"?", "Close help", false},
			{"Esc", "Close help", false},
		}
	case st.InfoOpen:
		pairs = []hintPair{
			{"Esc", "Close info", false},
			{"Click", "Close info", false},
		}
	case layout.Mode == LayoutCompact:
		if r.W >= 75 {
			pairs = []hintPair{
				{"Spc", "play", false},
				{"[/]", "trim", false},
				{"m", "mark", false},
				{"h", "hide", false},
				{"a", "add", false},
				{"d", "del", false},
				{"L", "list", false},
				{"^S", "save", false},
				{"?", "help", false},
			}
		} else {
			pairs = []hintPair{
				{"Spc", "play", false},
				{"[/]", "trim", false},
				{"h", "hide", false},
				{"L", "list", false},
				{"^S", "save", false},
				{"?", "help", false},
			}
		}
	default:
		if r.W >= 105 {
			pairs = []hintPair{
				{"Space", "play", false},
				{"[/]", "trim", false},
				{"m", "mark", false},
				{"h", "hide", false},
				{"u", "unhide", false},
				{"x", "split", false},
				{"a", "add", false},
				{"d", "del", false},
				{"^Z", "undo", !st.CanUndo},
				{"^S", "save", false},
				{"q", "quit", false},
				{"?", "help", false},
			}
		} else {
			// Omit "q quit" on narrower standard widths (e.g. 100 cols) so
			// m/a/d and "? help" all fit without clipping.
			pairs = []hintPair{
				{"Space", "play", false},
				{"[/]", "trim", false},
				{"m", "mark", false},
				{"h", "hide", false},
				{"u", "unhide", false},
				{"x", "split", false},
				{"a", "add", false},
				{"d", "del", false},
				{"^Z", "undo", !st.CanUndo},
				{"^S", "save", false},
				{"?", "help", false},
			}
		}
	}

	var segs []styledSeg
	used := 1 // leading 1-space margin
	for i, hp := range pairs {
		keyTxt := " " + hp.key + " "
		descTxt := hp.desc
		pairW := ansi.StringWidth(keyTxt) + ansi.StringWidth(descTxt)
		sep := 0
		if i > 0 {
			sep = 1
		}
		if used+sep+pairW > r.W {
			break
		}
		if sep > 0 {
			segs = append(segs, styledSeg{bgCanvas, " "})
			used += sep
		}
		keyStyle := bgPill + fgBright
		descStyle := bgCanvas + fgMuted
		if hp.muted {
			keyStyle = bgBar + fgSubtle
			descStyle = bgCanvas + fgSubtle
		}
		segs = append(segs,
			styledSeg{keyStyle, keyTxt},
			styledSeg{descStyle, descTxt},
		)
		used += pairW
	}

	if len(segs) > 0 {
		moveTo(b, r.X+1, r.Y)
		writeSegs(b, segs)
		b.WriteString(ansiReset)
	}
}

func renderStatus(b *strings.Builder, layout Layout, st ViewState) {
	r := layout.Status
	if r.Empty() {
		return
	}
	switch {
	case st.QuitPrompt:
		fillRow(b, r.X, r.Y, r.W, bgWarn)
		msg := " Unsaved changes — [s] Save & quit  [d] Discard & quit  [Esc/c] Cancel"
		moveTo(b, r.X, r.Y)
		b.WriteString(bgWarn + ansiBold + fgYellow + fitPlain(msg, r.W) + ansiReset)
	case st.RenamePrompt.Active && st.RenamePrompt.Create:
		fillRow(b, r.X, r.Y, r.W, bgPillBlue)
		msg := formatPromptLine(" New scene: ", st.RenamePrompt.Input, "█  [Enter] Create  [Esc] Cancel", r.W)
		moveTo(b, r.X, r.Y)
		b.WriteString(bgPillBlue + ansiBold + fgBright + msg + ansiReset)
	case st.RenamePrompt.Active:
		fillRow(b, r.X, r.Y, r.W, bgPillBlue)
		msg := formatPromptLine(" Rename span: ", st.RenamePrompt.Input, "█  [Enter] Apply  [Esc] Cancel", r.W)
		moveTo(b, r.X, r.Y)
		b.WriteString(bgPillBlue + ansiBold + fgBright + msg + ansiReset)
	case st.StatusToast != "":
		fillRow(b, r.X, r.Y, r.W, bgBar)
		moveTo(b, r.X, r.Y)
		b.WriteString(bgBar + fgBlue + " ● " + fgBright + fitPlain(st.StatusToast, max(0, r.W-3)) + ansiReset)
	default:
		fillRow(b, r.X, r.Y, r.W, bgBar)
		dotFg := fgGreen
		msg := "Ready"
		if st.Truncated {
			dotFg = fgRed
			msg = "Torn tail — use -o to save"
		}
		moveTo(b, r.X, r.Y)
		b.WriteString(bgBar + dotFg + " ● " + fgText + fitPlain(msg, max(0, r.W-3)) + ansiReset)
	}
}

func renderHelpModal(b *strings.Builder, layout Layout) {
	type helpEntry struct {
		key  string
		desc string
	}
	type helpSection struct {
		title   string
		entries []helpEntry
	}

	sections := []helpSection{
		{
			title: "Playback",
			entries: []helpEntry{
				{"Space", "play/pause"},
				{", / .", "step 1 frame"},
				{"← / →", "scrub 250ms"},
				{"Shift+←/→", "scrub 1s"},
				{"Home / End", "trim in/out"},
				{"Shift+Home/End", "start/end"},
				{"Shift+↑/↓", "span start/end"},
				{"p / n", "jump boundary"},
			},
		},
		{
			title: "Selection & Trim",
			entries: []helpEntry{
				{"m", "toggle mark"},
				{"Shift+Click", "select from playhead"},
				{"[ / ]", "set trim in/out"},
				{"{ / }", "clear trim in/out"},
			},
		},
		{
			title: "Spans & Editing",
			entries: []helpEntry{
				{"h", "hide range/span"},
				{"u", "unhide span"},
				{"x", "split at playhead"},
				{"a", "add scene from sel"},
				{"r", "rename span"},
				{"d / Del", "delete scene"},
			},
		},
		{
			title: "Timeline & View",
			entries: []helpEntry{
				{"+ / -", "zoom in/out"},
				{"0", "reset zoom"},
				{"< / > (H/J)", "pan timeline"},
				{"s", "cycle speed"},
				{"o", "toggle loop"},
				{"v", "show hidden"},
			},
		},
		{
			title: "Navigation & Files",
			entries: []helpEntry{
				{"Tab / L", "toggle spans list"},
				{"↑ / ↓ (j/k)", "select span"},
				{"^Z", "undo"},
				{"^Y", "redo"},
				{"^S", "save"},
				{"q", "quit"},
				{"?", "close help"},
			},
		},
		{
			title: "Mouse",
			entries: []helpEntry{
				{"Click preview", "play/pause"},
				{"Dbl-click preview", "info"},
				{"Drag ruler / ▼", "scrub"},
				{"Drag track", "select"},
				{"Drag ▐ / ▌", "trim"},
			},
		},
	}

	writeLine := func(x, y, innerW int, segs []styledSeg) {
		moveTo(b, x, y)
		used := 0
		for _, sg := range segs {
			rem := innerW - used
			if rem <= 0 {
				break
			}
			txt := sg.text
			tw := ansi.StringWidth(txt)
			if tw > rem {
				txt = fitPlain(txt, rem)
				tw = ansi.StringWidth(txt)
			}
			b.WriteString(ansiReset + sg.style + txt)
			used += tw
		}
		if used < innerW {
			b.WriteString(ansiReset + bgPanel + strings.Repeat(" ", innerW-used))
		}
		b.WriteString(ansiReset)
	}

	writeHint := func(x, y, innerW int) {
		hint := "Press ? or Esc to close"
		hw := ansi.StringWidth(hint)
		padL := max(0, (innerW-hw)/2)
		padR := max(0, innerW-hw-padL)
		moveTo(b, x, y)
		b.WriteString(ansiReset + bgPanel + strings.Repeat(" ", padL) + fgDim + fitPlain(hint, innerW) + strings.Repeat(" ", padR) + ansiReset)
	}

	// Build left/right columns for spacious two-column standard view.
	// Left: Playback (9) + gap + Timeline & View (7) + gap + Selection & Trim (5) = 23 rows.
	// Right: Spans & Editing (7) + gap + Navigation & Files (8) + gap + Mouse (6) = 23 rows.
	type colRow struct {
		isTitle bool
		isBlank bool
		title   string
		entry   helpEntry
	}
	buildCol := func(idxs []int) ([]colRow, int) {
		var rows []colRow
		maxKeyW := 0
		for si, idx := range idxs {
			if si > 0 {
				rows = append(rows, colRow{isBlank: true})
			}
			sec := sections[idx]
			rows = append(rows, colRow{isTitle: true, title: sec.title})
			for _, e := range sec.entries {
				rows = append(rows, colRow{entry: e})
				if kw := ansi.StringWidth(" " + e.key + " "); kw > maxKeyW {
					maxKeyW = kw
				}
			}
		}
		return rows, maxKeyW
	}

	leftRows, leftKeyW := buildCol([]int{0, 3, 1})
	rightRows, rightKeyW := buildCol([]int{2, 4, 5})
	colH := max(len(leftRows), len(rightRows))

	// Use spacious two-column layout whenever terminal fits it cleanly.
	if layout.Cols >= 92 && layout.Rows >= colH+5 {
		w := min(layout.Cols-2, 96)
		topPad := 0
		if layout.Rows >= colH+8 {
			topPad = 1
		}
		h := min(layout.Rows-2, colH+topPad+4)
		x := (layout.Cols - w) / 2
		y := (layout.Rows - h) / 2
		box := Rect{X: x, Y: y, W: w, H: h}
		drawBox(b, box, "Keyboard Shortcuts", fgBlue, fgBright, bgPanel)

		innerW := w - 2
		padL, padR := 2, 2
		gutterW := 5 // "  │  "
		colSpace := innerW - padL - padR - gutterW
		leftW := colSpace / 2
		rightW := colSpace - leftW

		formatCol := func(rows []colRow, rowIdx, colW, maxKeyW int) []styledSeg {
			if rowIdx >= len(rows) || rows[rowIdx].isBlank {
				return []styledSeg{{bgPanel, strings.Repeat(" ", colW)}}
			}
			cr := rows[rowIdx]
			if cr.isTitle {
				titleTxt := fitPlain(cr.title, colW)
				tw := ansi.StringWidth(titleTxt)
				ruleW := max(0, colW-tw-1)
				segs := []styledSeg{{bgPanel + ansiBold + fgBlue, titleTxt}}
				if ruleW > 0 {
					segs = append(segs,
						styledSeg{bgPanel, " "},
						styledSeg{bgPanel + fgBorderSubtle, strings.Repeat("─", ruleW)},
					)
				} else if tw < colW {
					segs = append(segs, styledSeg{bgPanel, strings.Repeat(" ", colW-tw)})
				}
				return segs
			}
			pill := " " + cr.entry.key + " "
			pw := ansi.StringWidth(pill)
			gap := max(1, maxKeyW-pw+2)
			descBudget := max(0, colW-pw-gap)
			desc := fitPlain(cr.entry.desc, descBudget)
			dw := ansi.StringWidth(desc)
			tail := max(0, colW-pw-gap-dw)
			segs := []styledSeg{
				{bgPill + fgBright, pill},
				{bgPanel, strings.Repeat(" ", gap)},
				{bgPanel + fgText, desc},
			}
			if tail > 0 {
				segs = append(segs, styledSeg{bgPanel, strings.Repeat(" ", tail)})
			}
			return segs
		}

		for i := 0; i < colH && topPad+i < h-3; i++ {
			segs := []styledSeg{{bgPanel, strings.Repeat(" ", padL)}}
			segs = append(segs, formatCol(leftRows, i, leftW, leftKeyW)...)
			segs = append(segs, styledSeg{bgPanel + fgBorderSubtle, "  │  "})
			segs = append(segs, formatCol(rightRows, i, rightW, rightKeyW)...)
			segs = append(segs, styledSeg{bgPanel, strings.Repeat(" ", padR)})
			writeLine(x+1, y+1+topPad+i, innerW, segs)
		}
		writeHint(x+1, y+h-2, innerW)
		return
	}

	// Single-column wrapped keycap layout for compact / narrow terminals.
	w := min(layout.Cols-2, 78)
	if w < 24 || layout.Rows < 6 {
		return
	}
	innerW := w - 2
	maxContentRows := max(1, layout.Rows-5) // 2 borders + 1 spacer + 1 hint

	wrapEntries := func(entries []helpEntry, leadW, contW int) [][]styledSeg {
		var lines [][]styledSeg
		var cur []styledSeg
		used := 0
		budget := leadW
		for _, e := range entries {
			pill := " " + e.key + " "
			desc := " " + e.desc
			itemW := ansi.StringWidth(pill) + ansi.StringWidth(desc)
			sep := 0
			if len(cur) > 0 {
				sep = 2
			}
			if len(cur) > 0 && used+sep+itemW > budget {
				lines = append(lines, cur)
				cur = nil
				used = 0
				budget = contW
				sep = 0
			}
			if sep > 0 {
				cur = append(cur, styledSeg{bgPanel, "  "})
				used += sep
			}
			cur = append(cur,
				styledSeg{bgPill + fgBright, pill},
				styledSeg{bgPanel + fgText, desc},
			)
			used += itemW
		}
		if len(cur) > 0 {
			lines = append(lines, cur)
		}
		return lines
	}

	// Prefer titled sections (title row + wrapped keycap lines); fall back to
	// inline short section labels on ultra-compact heights (e.g. 60×18).
	var contentLines [][]styledSeg
	for _, sec := range sections {
		contentLines = append(contentLines, []styledSeg{
			{bgPanel, " "},
			{bgPanel + ansiBold + fgBlue, sec.title},
		})
		for _, ln := range wrapEntries(sec.entries, innerW-2, innerW-2) {
			row := append([]styledSeg{{bgPanel, " "}}, ln...)
			contentLines = append(contentLines, row)
		}
	}
	if len(contentLines) > maxContentRows {
		// Ultra-compact inline-label fallback (e.g. 60×18) using concise
		// descriptions so all 6 sections fit inside maxContentRows with
		// intact borders and consistent styled keycaps.
		ultra := []struct {
			label string
			rows  [][]helpEntry
		}{
			{"Playback", [][]helpEntry{
				{{"Space", "play"}, {",/.", "step"}, {"←/→", "scrub"}},
				{{"Home/End", "trim"}, {"p/n", "jump"}, {"Shift+↑/↓", "span"}},
			}},
			{"Select", [][]helpEntry{
				{{"m", "mark"}, {"[/]", "trim"}, {"{/}", "clear"}},
				{{"Shift+Click", "select from playhead"}},
			}},
			{"Edit", [][]helpEntry{
				{{"h", "hide"}, {"u", "unhide"}, {"x", "split"}, {"a", "add"}},
				{{"r", "rename"}, {"d/Del", "delete"}},
			}},
			{"View", [][]helpEntry{
				{{"+/-", "zoom"}, {"0", "reset"}, {"</>(H/J)", "pan"}},
				{{"s", "speed"}, {"o", "loop"}, {"v", "hidden"}},
			}},
			{"Nav", [][]helpEntry{
				{{"Tab/L", "list"}, {"↑/↓", "select"}, {"^Z", "undo"}},
				{{"^Y", "redo"}, {"^S", "save"}, {"q", "quit"}, {"?", "help"}},
			}},
			{"Mouse", [][]helpEntry{
				{{"Click", "play"}, {"Dbl-click", "info"}},
				{{"Drag ▼", "scrub"}, {"Drag track", "sel"}, {"▐/▌", "trim"}},
			}},
		}
		contentLines = nil
		const labelW = 9 // "Playback "
		pad := strings.Repeat(" ", 1+labelW)
		for _, sec := range ultra {
			lbl := fmt.Sprintf(" %-*s", labelW, sec.label)
			for li, entries := range sec.rows {
				var row []styledSeg
				if li == 0 {
					row = append(row, styledSeg{bgPanel + ansiBold + fgBlue, lbl})
				} else {
					row = append(row, styledSeg{bgPanel, pad})
				}
				for ei, e := range entries {
					if ei > 0 {
						row = append(row, styledSeg{bgPanel, "  "})
					}
					row = append(row,
						styledSeg{bgPill + fgBright, " " + e.key + " "},
						styledSeg{bgPanel + fgText, " " + e.desc},
					)
				}
				contentLines = append(contentLines, row)
			}
		}
	}

	shown := min(len(contentLines), maxContentRows)
	hasHint := layout.Rows >= shown+4
	extraH := 2 // borders
	if hasHint {
		extraH = 4 // borders + spacer + hint
	}
	h := min(layout.Rows-2, shown+extraH)
	if h < 6 {
		return
	}
	x := (layout.Cols - w) / 2
	y := (layout.Rows - h) / 2
	box := Rect{X: x, Y: y, W: w, H: h}
	drawBox(b, box, "Keyboard Shortcuts", fgBlue, fgBright, bgPanel)

	availRows := h - extraH
	for i := 0; i < availRows && i < len(contentLines); i++ {
		writeLine(x+1, y+1+i, innerW, contentLines[i])
	}
	if hasHint {
		writeHint(x+1, y+h-2, innerW)
	}
}

func renderInfoOverlay(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	dur, kept, trimIn, trimOut time.Duration,
	spans []SpanItem,
) {
	keptText := formatShortDuration(kept)
	if dur > 0 && kept < dur {
		keptText = fmt.Sprintf("%s (−%s)", keptText, formatShortDuration(dur-kept))
	}
	effOut := effectiveTrimOut(dur, trimOut)
	type infoRow struct {
		label string
		val   string
	}
	rows := []infoRow{
		{"Source", formatSourceSummary(st.SrcCols, st.SrcRows, dur, st.FileSize)},
		{"Date  ", formatRecordedAt(st.RecordedAt)},
		{"Kept  ", keptText},
		{"Trim  ", fmt.Sprintf("%s → %s", formatClock(trimIn), formatClock(effOut))},
		{"Counts", formatCounts(spans, st.Marks)},
	}
	area := layout.PreviewInner
	if area.W < 30 || area.H < len(rows)+4 {
		area = Rect{X: 0, Y: 0, W: layout.Cols, H: layout.Rows}
	}
	w := min(area.W-2, 58)
	h := min(area.H-2, len(rows)+4)
	if w < 24 || h < 6 {
		return
	}
	x := area.X + (area.W-w)/2
	y := area.Y + (area.H-h)/2
	box := Rect{X: x, Y: y, W: w, H: h}
	drawBox(b, box, "Recording Info", fgBlue, fgBright, bgPanel)
	innerW := w - 2
	for i := 0; i < h-4 && i < len(rows); i++ {
		moveTo(b, x+1, y+1+i)
		prefix := " " + rows[i].label + "  "
		valBudget := max(0, innerW-ansi.StringWidth(prefix))
		val := fitPlain(rows[i].val, valBudget)
		pad := max(0, innerW-ansi.StringWidth(prefix)-ansi.StringWidth(val))
		b.WriteString(bgPanel + ansiBold + fgBlue + prefix + ansiReset +
			bgPanel + fgText + val + strings.Repeat(" ", pad) + ansiReset)
	}
	if h >= len(rows)+4 {
		hint := "Esc or click to close"
		hw := ansi.StringWidth(hint)
		padL := max(0, (innerW-hw)/2)
		padR := max(0, innerW-hw-padL)
		moveTo(b, x+1, y+h-2)
		b.WriteString(bgPanel + strings.Repeat(" ", padL) + fgDim + hint + strings.Repeat(" ", padR) + ansiReset)
	}
}

func drawBox(b *strings.Builder, r Rect, title, borderStyle, titleStyle, fillBg string) {
	drawBoxBorderOnlyWithPill(b, r, title, "", borderStyle, titleStyle, "")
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
	drawBoxBorderOnlyWithPill(b, r, title, "", borderStyle, titleStyle, "")
}

func drawBoxBorderOnlyWithPill(b *strings.Builder, r Rect, title, pill, borderStyle, titleStyle, pillStyle string) {
	if r.W < 2 || r.H < 2 {
		return
	}
	innerW := r.W - 2

	pillW := 0
	if pill != "" && innerW >= ansi.StringWidth(pill)+4 {
		pillW = ansi.StringWidth(pill)
	} else {
		pill = ""
	}

	top := borderStyle + "╭"
	used := 0
	if title != "" && innerW-pillW >= 4 {
		availTitle := innerW - 1
		if pillW > 0 {
			availTitle = max(0, innerW-pillW-3)
		}
		t := fitPlain(" "+title+" ", availTitle)
		tw := ansi.StringWidth(t)
		top += "─" + ansiReset + titleStyle + t + ansiReset + borderStyle
		used = 1 + tw
	}

	if pillW > 0 {
		dashCount := max(0, innerW-used-pillW-1)
		top += strings.Repeat("─", dashCount) + ansiReset + pillStyle + pill + ansiReset + borderStyle + "─"
	} else {
		top += strings.Repeat("─", max(0, innerW-used))
	}
	top += "╮" + ansiReset

	moveTo(b, r.X, r.Y)
	b.WriteString(top)

	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		moveTo(b, r.X, y)
		b.WriteString(borderStyle + "│" + ansiReset)
		moveTo(b, r.X+r.W-1, y)
		b.WriteString(borderStyle + "│" + ansiReset)
	}

	moveTo(b, r.X, r.Y+r.H-1)
	b.WriteString(borderStyle + "╰" + strings.Repeat("─", innerW) + "╯" + ansiReset)
}

func fillRow(b *strings.Builder, x, y, w int, bg string) {
	if w <= 0 {
		return
	}
	moveTo(b, x, y)
	b.WriteString(bg + strings.Repeat(" ", w) + ansiReset)
}

func segsWidth(segs []styledSeg) int {
	total := 0
	for _, s := range segs {
		total += ansi.StringWidth(s.text)
	}
	return total
}

func writeSegs(b *strings.Builder, segs []styledSeg) {
	prevStyle := ""
	for _, s := range segs {
		if s.style != prevStyle {
			if prevStyle != "" && (strings.Contains(prevStyle, ansiBold) || strings.Contains(prevStyle, ansiDim) || strings.Contains(prevStyle, ansiReverse)) {
				b.WriteString(ansiReset)
			}
			b.WriteString(s.style)
			prevStyle = s.style
		}
		b.WriteString(s.text)
	}
}

func activityBarColor(frac float64, sel, trim bool) string {
	stops := activityStopsNormal
	switch {
	case sel:
		stops = activityStopsSelected
	case trim:
		stops = activityStopsTrimmed
	}
	if math.IsNaN(frac) || frac <= 0 {
		s := stops[0]
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", s.r, s.g, s.b)
	}
	if frac >= 1 {
		s := stops[len(stops)-1]
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", s.r, s.g, s.b)
	}
	for i := 0; i < len(stops)-1; i++ {
		a, b := stops[i], stops[i+1]
		if frac <= b.pos {
			t := (frac - a.pos) / (b.pos - a.pos)
			r := int(math.Round(float64(a.r) + t*float64(b.r-a.r)))
			g := int(math.Round(float64(a.g) + t*float64(b.g-a.g)))
			bl := int(math.Round(float64(a.b) + t*float64(b.b-a.b)))
			return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, bl)
		}
	}
	s := stops[len(stops)-1]
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", s.r, s.g, s.b)
}

func sampleActivity(activity []float64, col, totalCols int) float64 {
	n := len(activity)
	if n == 0 || totalCols <= 0 {
		return 0
	}
	var v float64
	if n == totalCols {
		v = activity[col]
	} else {
		i0 := (col * n) / totalCols
		i1 := ((col + 1) * n) / totalCols
		if i1 <= i0 {
			i1 = i0 + 1
		}
		if i1 > n {
			i1 = n
		}
		// Max-pool so sharp output bursts stay visible when downsampling.
		for i := i0; i < i1; i++ {
			if activity[i] > v {
				v = activity[i]
			}
		}
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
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

// excludeHits removes or clips hit regions intersecting block so underlying
// controls cannot receive clicks inside an open overlay panel.
func excludeHits(hits *HitMap, block Rect) {
	if block.Empty() || len(hits.Regions) == 0 {
		return
	}
	out := make([]HitRegion, 0, len(hits.Regions))
	bx1 := block.X + block.W
	by1 := block.Y + block.H
	for _, r := range hits.Regions {
		if !r.Rect.Intersects(block) {
			out = append(out, r)
			continue
		}
		rx1 := r.Rect.X + r.Rect.W
		ry1 := r.Rect.Y + r.Rect.H
		if r.Rect.Y < block.Y {
			c := r
			c.Rect = Rect{X: r.Rect.X, Y: r.Rect.Y, W: r.Rect.W, H: block.Y - r.Rect.Y}
			out = append(out, c)
		}
		if ry1 > by1 {
			c := r
			c.Rect = Rect{X: r.Rect.X, Y: by1, W: r.Rect.W, H: ry1 - by1}
			out = append(out, c)
		}
		midY := max(r.Rect.Y, block.Y)
		midH := min(ry1, by1) - midY
		if midH > 0 {
			if r.Rect.X < block.X {
				c := r
				c.Rect = Rect{X: r.Rect.X, Y: midY, W: block.X - r.Rect.X, H: midH}
				out = append(out, c)
			}
			if rx1 > bx1 {
				c := r
				c.Rect = Rect{X: bx1, Y: midY, W: rx1 - bx1, H: midH}
				out = append(out, c)
			}
		}
	}
	hits.Regions = out
}

func formatPromptLine(prefix, input, suffix string, maxW int) string {
	full := prefix + input + suffix
	if maxW <= 0 || ansi.StringWidth(full) <= maxW {
		return fitPlain(full, maxW)
	}
	avail := maxW - ansi.StringWidth(prefix) - ansi.StringWidth(suffix)
	if avail <= 0 {
		return fitPlain(full, maxW)
	}
	const ell = "…"
	if avail == 1 {
		return prefix + ell + suffix
	}
	budget := avail - ansi.StringWidth(ell)
	rs := []rune(input)
	used := 0
	start := len(rs)
	for start > 0 {
		rw := ansi.StringWidth(string(rs[start-1]))
		if used+rw > budget {
			break
		}
		used += rw
		start--
	}
	return prefix + ell + string(rs[start:]) + suffix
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

func spanTypeLabel(t event.SpanType) string {
	if t == event.SpanHidden {
		return "hidden"
	}
	return "scene"
}

func formatFileSize(n int64) string {
	if n <= 0 {
		return ""
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	if n < kb {
		return fmt.Sprintf("%d B", n)
	}
	if n < mb {
		val := float64(n) / kb
		if math.RoundToEven(val*10) < 100 {
			return fmt.Sprintf("%.1f KB", val)
		}
		if rounded := math.RoundToEven(val); rounded < 1024 {
			return fmt.Sprintf("%.0f KB", rounded)
		}
		return "1.0 MB"
	}
	if n < gb {
		val := float64(n) / mb
		if math.RoundToEven(val*10) < 10240 {
			return fmt.Sprintf("%.1f MB", val)
		}
		return "1.0 GB"
	}
	return fmt.Sprintf("%.1f GB", float64(n)/gb)
}

func formatRecordedAt(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func formatSourceSummary(srcCols, srcRows int, dur time.Duration, fileSize int64) string {
	var parts []string
	if srcCols > 0 && srcRows > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", srcCols, srcRows))
	}
	if dur > 0 {
		parts = append(parts, formatShortDuration(dur))
	}
	if sz := formatFileSize(fileSize); sz != "" {
		parts = append(parts, sz)
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " · ")
}

func formatCounts(spans []SpanItem, marks []Mark) string {
	sceneCount, hiddenCount := 0, 0
	for _, s := range spans {
		if s.Type == event.SpanHidden {
			hiddenCount++
		} else {
			sceneCount++
		}
	}
	var parts []string
	if sceneCount == 1 {
		parts = append(parts, "1 scene")
	} else if sceneCount > 1 {
		parts = append(parts, fmt.Sprintf("%d scenes", sceneCount))
	}
	if hiddenCount > 0 {
		parts = append(parts, fmt.Sprintf("%d hidden", hiddenCount))
	}
	if len(marks) == 1 {
		parts = append(parts, "1 mark")
	} else if len(marks) > 1 {
		parts = append(parts, fmt.Sprintf("%d marks", len(marks)))
	}
	if len(parts) == 0 {
		return "0 spans"
	}
	return strings.Join(parts, " · ")
}

func effectiveTrimOut(dur, trimOut time.Duration) time.Duration {
	if trimOut <= 0 || trimOut > dur {
		return dur
	}
	return trimOut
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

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
	bgCardActive    = "\x1b[48;2;30;37;56m"    // #1e2538 active span card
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
	fgBarLow       = "\x1b[38;2;76;116;194m"  // #4c74c2 lower activity bar
	fgBarMid       = "\x1b[38;2;108;154;232m" // #6c9ae8 mid activity bar
	fgBarTrim      = "\x1b[38;2;58;66;88m"    // #3a4258 trimmed activity bar
	fgBarBaseline  = "\x1b[38;2;58;69;98m"    // #3a4562 fallback baseline bar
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
	zoom := st.Zoom
	if zoom <= 0 {
		zoom = 1.0
	}

	// Clear entire header row with bar surface.
	fillRow(b, r.X, r.Y, r.W, bgBar)

	// Right-aligned Save pill button (no literal [ ] brackets).
	saveLabel := " Save ^S "
	saveW := ansi.StringWidth(saveLabel)
	saveX := r.X + r.W - saveW - 1
	if saveX < r.X {
		saveX = max(r.X, r.X+r.W-saveW)
	}
	var saveStyle string
	switch {
	case st.HoverButton == BtnSave:
		saveStyle = bgPillHover + ansiBold + fgWhite
	case dirty:
		saveStyle = bgSaveDirty + ansiBold + fgCanvas
	default:
		saveStyle = bgPill + fgMuted
	}

	// Build progressive right/left chip groups that shed cleanly when narrow.
	availLeft := max(0, saveX-r.X-1)

	left := []styledSeg{
		{bgBar + ansiBold + fgBlue, " shellshot edit"},
		{bgBar, " "},
		{bgBar + ansiBold + fgBright, name},
	}
	if dirty {
		left = append(left, styledSeg{bgBar + ansiBold + fgYellow, " ●"})
	}
	if st.Truncated {
		left = append(left,
			styledSeg{bgBar, " "},
			styledSeg{bgHiddenStrong + ansiBold + fgRed, " TORN "},
		)
	}

	// Right-side tinted chips (dropped from lowest priority upward if tight).
	type chipGroup struct {
		segs []styledSeg
	}
	var chips []chipGroup
	if dirty {
		chips = append(chips, chipGroup{[]styledSeg{
			{bgPillYellow + ansiBold + fgYellow, " ● UNSAVED "},
		}})
	} else {
		chips = append(chips, chipGroup{[]styledSeg{
			{bgPillGreen + fgGreen, " SAVED "},
		}})
	}
	if st.SrcCols > 0 && st.SrcRows > 0 && r.W >= 88 {
		chips = append(chips, chipGroup{[]styledSeg{
			{bgPill + fgMuted, fmt.Sprintf(" %d×%d src ", st.SrcCols, st.SrcRows)},
		}})
	}
	if dur > 0 {
		if kept < dur {
			chips = append(chips, chipGroup{[]styledSeg{
				{bgBar + fgCyan, fmt.Sprintf("%s → %s", formatShortDuration(dur), formatShortDuration(kept))},
			}})
		} else {
			chips = append(chips, chipGroup{[]styledSeg{
				{bgBar + fgCyan, formatShortDuration(dur)},
			}})
		}
	}
	if r.W >= 104 {
		chips = append(chips, chipGroup{[]styledSeg{
			{bgPillPurple + fgPurple, fmt.Sprintf(" ZOOM %.1f× ", zoom)},
		}})
	}
	if r.W >= 95 {
		chips = append(chips, chipGroup{[]styledSeg{
			{bgPill + fgDim, fmt.Sprintf(" %d×%d TTY ", layout.Cols, layout.Rows)},
		}})
	}
	if r.W >= 112 {
		undoStyle := bgBar + fgText
		if !st.CanUndo {
			undoStyle = bgBar + fgSubtle
		}
		redoStyle := bgBar + fgText
		if !st.CanRedo {
			redoStyle = bgBar + fgSubtle
		}
		chips = append(chips, chipGroup{[]styledSeg{
			{undoStyle, "↩"},
			{bgBar, " "},
			{redoStyle, "↪"},
		}})
	}

	leftW := segsWidth(left)
	if leftW > availLeft {
		// Truncate filename safely if terminal is extremely narrow.
		nameMax := max(4, availLeft-ansi.StringWidth(" shellshot edit ")-2)
		truncName := fitPlain(name, nameMax)
		left = []styledSeg{
			{bgBar + ansiBold + fgBlue, " shellshot edit"},
			{bgBar, " "},
			{bgBar + ansiBold + fgBright, truncName},
		}
		if dirty {
			left = append(left, styledSeg{bgBar + ansiBold + fgYellow, " ●"})
		}
		leftW = segsWidth(left)
	}

	// Pack as many chips as fit alongside left content with a 2-col lead gap.
	var fittedChips []styledSeg
	budget := availLeft - leftW - 2
	used := 0
	for _, cg := range chips {
		cw := segsWidth(cg.segs)
		sep := 0
		if used > 0 {
			sep = 1
		}
		if used+sep+cw <= budget {
			if sep > 0 {
				fittedChips = append(fittedChips, styledSeg{bgBar, " "})
				used += sep
			}
			fittedChips = append(fittedChips, cg.segs...)
			used += cw
		}
	}

	moveTo(b, r.X, r.Y)
	writeSegs(b, left)
	gap := max(0, availLeft-leftW-used)
	if gap > 0 {
		b.WriteString(bgBar + strings.Repeat(" ", gap))
	}
	if len(fittedChips) > 0 {
		b.WriteString(ansiReset)
		writeSegs(b, fittedChips)
	}
	// 1-col separator before Save pill when possible.
	if saveX > r.X+availLeft {
		b.WriteString(bgBar + " ")
	}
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

func renderPreviewFrame(b *strings.Builder, layout Layout, st ViewState) {
	outer := layout.PreviewOuter
	if outer.Empty() || outer.W < 2 || outer.H < 2 {
		return
	}
	mode := st.GraphicsMode
	if mode == "" {
		mode = "TEXT"
	}

	// Protocol pill on the right edge of the Preview top border.
	lower := strings.ToLower(mode)
	var pillText, pillStyle string
	switch {
	case strings.Contains(lower, "kitty"):
		pillText = " ● KITTY GFX "
		pillStyle = bgPillGreen + ansiBold + fgGreen
	case strings.Contains(lower, "half"):
		pillText = " ● HALFBLOCK "
		pillStyle = bgPillCyan + ansiBold + fgCyan
	default:
		pillText = " ● TEXT PREVIEW "
		pillStyle = bgPill + fgMuted
	}

	var title string
	if strings.EqualFold(mode, "TEXT") {
		title = "Preview"
	} else if st.SrcCols > 0 && st.SrcRows > 0 {
		title = fmt.Sprintf("Preview (%s · %d×%d → %d×%d cells)",
			mode, st.SrcCols, st.SrcRows, layout.PreviewInner.W, layout.PreviewInner.H)
	} else {
		title = fmt.Sprintf("Preview (%s · %d×%d cells)",
			mode, layout.PreviewInner.W, layout.PreviewInner.H)
	}

	drawBoxBorderOnlyWithPill(b, outer, title, pillText, fgBorder, fgBlue, pillStyle)
}

func renderTransport(b *strings.Builder, layout Layout, st ViewState, dur, kept time.Duration, hits *HitMap) {
	r := layout.Transport
	if r.Empty() {
		return
	}
	compact := r.W < 96

	fillRow(b, r.X, r.Y, r.W, bgBar)

	type pillBtn struct {
		id     ButtonID
		label  string
		style  string
		active bool
	}

	playLabel := " ▶ Play "
	if st.Playing {
		playLabel = " ⏸ Pause "
	}
	if compact {
		if st.Playing {
			playLabel = " ⏸ "
		} else {
			playLabel = " ▶ "
		}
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
		{BtnPrev, " ⏮ ", navStyle(BtnPrev), false},
		{BtnStepBack, " ⏴ ", navStyle(BtnStepBack), false},
		{BtnPlay, playLabel, playStyle, st.Playing},
		{BtnStepFwd, " ⏵ ", navStyle(BtnStepFwd), false},
		{BtnNext, " ⏭ ", navStyle(BtnNext), false},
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

	// Build right-side control pills (speed group, loop pill, show-hidden pill).
	speed := st.Speed
	if speed <= 0 {
		speed = 1
	}

	var speedSegs []styledSeg
	var speedW int
	if !compact {
		speeds := []float64{0.5, 1, 2, 4}
		speedSegs = append(speedSegs, styledSeg{bgPanel, " "})
		for i, sp := range speeds {
			lbl := fmt.Sprintf("%g×", sp)
			if i > 0 {
				speedSegs = append(speedSegs, styledSeg{bgPanel, " "})
			}
			isCurrent := math.Abs(speed-sp) < 0.01
			style := bgPanel + fgDim
			if isCurrent {
				style = bgPillBlue + ansiBold + fgBlue
			}
			if st.HoverButton == BtnSpeed && isCurrent {
				style = bgPillHover + ansiBold + fgWhite
			}
			speedSegs = append(speedSegs, styledSeg{style, lbl})
		}
		speedSegs = append(speedSegs, styledSeg{bgPanel, " "})
		speedW = segsWidth(speedSegs)
	} else {
		lbl := fmt.Sprintf(" %g× ", speed)
		style := bgPill + fgText
		if math.Abs(speed-1) > 0.01 {
			style = bgPillBlue + ansiBold + fgBlue
		}
		if st.HoverButton == BtnSpeed {
			style = bgPillHover + ansiBold + fgWhite
		}
		speedSegs = []styledSeg{{style, lbl}}
		speedW = ansi.StringWidth(lbl)
	}

	loopLabel := " ↻ Loop OFF "
	loopStyle := bgPill + fgMuted
	if st.Loop {
		loopLabel = " ↻ Loop ON "
		loopStyle = bgPillGreen + ansiBold + fgGreen
	}
	if compact {
		if st.Loop {
			loopLabel = " ↻ ON "
		} else {
			loopLabel = " ↻ OFF "
		}
	}
	if st.HoverButton == BtnLoop {
		loopStyle = bgPillHover + ansiBold + fgWhite
	}

	hiddenLabel := " Show Hidden: OFF "
	hiddenStyle := bgPill + fgMuted
	if st.ShowHidden {
		hiddenLabel = " Show Hidden: ON "
		hiddenStyle = bgHiddenStrong + ansiBold + fgRed
	}
	if compact {
		if st.ShowHidden {
			hiddenLabel = " 👁 ON "
		} else {
			hiddenLabel = " 👁 OFF "
		}
	}
	if st.HoverButton == BtnShowHidden {
		hiddenStyle = bgPillHover + ansiBold + fgWhite
	}

	rightControls := []struct {
		id    ButtonID
		segs  []styledSeg
		width int
	}{
		{BtnSpeed, speedSegs, speedW},
		{BtnLoop, []styledSeg{{loopStyle, loopLabel}}, ansi.StringWidth(loopLabel)},
		{BtnShowHidden, []styledSeg{{hiddenStyle, hiddenLabel}}, ansi.StringWidth(hiddenLabel)},
	}

	rightTotal := 0
	for i, rc := range rightControls {
		rightTotal += rc.width
		if i+1 < len(rightControls) {
			rightTotal++
		}
	}
	rightStart := r.X + r.W - 1 - rightTotal
	if rightStart > x {
		rx := rightStart
		for _, rc := range rightControls {
			moveTo(b, rx, r.Y)
			writeSegs(b, rc.segs)
			b.WriteString(ansiReset)
			addBoundedHit(hits, layout, HitRegion{
				Kind:     HitButton,
				Rect:     Rect{X: rx, Y: r.Y, W: rc.width, H: 1},
				Button:   rc.id,
				SpanIdx:  -1,
				Priority: hitPriorityButton,
			})
			rx += rc.width + 1
		}
	} else {
		rightStart = r.X + r.W
	}

	// Middle timecode + kept pill.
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
		if !compact && kept > 0 {
			keptPill := fmt.Sprintf(" kept: %s ", formatShortDuration(kept))
			kw := ansi.StringWidth(keptPill)
			if tcW+2+kw <= avail {
				segs = append(segs,
					styledSeg{bgBar, "  "},
					styledSeg{bgPillGreen + fgGreen, keptPill},
				)
				tcW += 2 + kw
			}
		}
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

	title := fmt.Sprintf("Timeline (zoom %.1fx)", zoom)
	if tl.W >= 86 {
		title = fmt.Sprintf("Timeline (zoom %.1fx · drag ruler=scrub · drag [ ]=trim · drag bar=select)", zoom)
	}
	// Always clear every interior row with bgPanel so stale glyphs (e.g. │) never linger.
	drawBox(b, tl, title, fgBorder, fgBlue, bgPanel)

	renderRuler(b, layout.Ruler, viewStart, viewEnd, st.Marks)
	renderTrack(b, layout, st, dur, trimIn, trimOut, viewStart, viewEnd, spans, hits)
	renderSceneLane(b, layout, st, viewStart, viewEnd, spans, hits)
	renderActionStrip(b, layout, st, trimIn, trimOut, spans, hits)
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
			Rect:     Rect{X: grabX, Y: track.Y, W: grabEnd - grabX + 1, H: track.H},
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
				if hasCapRow && row == 0 {
					writeCell(cellBg+ansiBold+fgWhite, '▼')
				} else {
					writeCell(cellBg+ansiBold+fgWhite, '┃')
				}
				continue
			}

			// Full-height yellow trim handles.
			if col == inCol {
				ch := '['
				if track.H >= 3 && row == 0 {
					ch = '┌'
				} else if track.H >= 3 && row == track.H-1 {
					ch = '└'
				}
				writeCell(bgPillYellow+ansiBold+fgYellow, ch)
				continue
			}
			if col == outCol {
				ch := ']'
				if track.H >= 3 && row == 0 {
					ch = '┐'
				} else if track.H >= 3 && row == track.H-1 {
					ch = '┘'
				}
				writeCell(bgPillYellow+ansiBold+fgYellow, ch)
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
					var barFg string
					switch {
					case sel:
						barFg = fgCyan
					case trim:
						barFg = fgBarTrim
					case rowFromBottom >= graphH-1 && graphH >= 3:
						barFg = fgCyan
					case rowFromBottom >= graphH/2 && graphH >= 2:
						barFg = fgBlue
					default:
						barFg = fgBarLow
					}
					if units == 8 && rowFromBottom == 0 && graphH == 1 {
						barFg = fgBlue
						if sel {
							barFg = fgCyan
						} else if trim {
							barFg = fgBarTrim
						}
					}
					writeCell(cellBg+barFg, eighthBlocks[units])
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

func renderActionStrip(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	trimIn, trimOut time.Duration,
	spans []SpanItem,
	hits *HitMap,
) {
	strip := layout.ActionStrip
	if strip.Empty() {
		return
	}
	fillRow(b, strip.X, strip.Y, strip.W, bgPanel)

	// Keep exact lowercase [h] / [u] hint labels in padded pills.
	hideLabel := " [h] Hide sel "
	unhideLabel := " [u] Unhide "
	hideW := ansi.StringWidth(hideLabel)
	unhideW := ansi.StringWidth(unhideLabel)

	unhideX := strip.X + strip.W - unhideW
	hideX := unhideX - 1 - hideW

	leftBudget := max(0, hideX-strip.X-1)
	if leftBudget > 0 {
		var segs []styledSeg
		addPill := func(style, text string) {
			curW := segsWidth(segs)
			sep := 0
			if curW > 0 {
				sep = 1
			}
			tw := ansi.StringWidth(text)
			if curW+sep+tw <= leftBudget {
				if sep > 0 {
					segs = append(segs, styledSeg{bgPanel, " "})
				}
				segs = append(segs, styledSeg{style, text})
			}
		}

		addPill(bgPillYellow+fgYellow, fmt.Sprintf(" In %s ", formatClock(trimIn)))
		addPill(bgPillYellow+fgYellow, fmt.Sprintf(" Out %s ", formatClock(trimOut)))

		if st.Selection.HasSel {
			lo, hi := st.Selection.Normalized()
			addPill(bgPillBlue+fgCyan, fmt.Sprintf(" Sel %s–%s ", formatClock(lo), formatClock(hi)))
		}

		hiddenCount := 0
		var hiddenDur time.Duration
		for _, s := range spans {
			if s.Type == event.SpanHidden {
				hiddenCount++
				hiddenDur += s.Duration()
			}
		}
		if hiddenCount > 0 {
			addPill(bgHidden+fgRed, fmt.Sprintf(" Hidden: %d (−%s) ", hiddenCount, formatShortDuration(hiddenDur)))
		}

		if len(segs) > 0 {
			moveTo(b, strip.X, strip.Y)
			writeSegs(b, segs)
			b.WriteString(ansiReset)
		}
	}

	if hideX >= strip.X {
		hideStyle := bgPill + fgText
		if st.Selection.HasSel {
			hideStyle = bgHiddenStrong + ansiBold + fgRed
		}
		if st.HoverButton == BtnHideSel {
			hideStyle = bgPillHover + ansiBold + fgWhite
		}
		moveTo(b, hideX, strip.Y)
		b.WriteString(hideStyle + hideLabel + ansiReset)
		addBoundedHit(hits, layout, HitRegion{
			Kind:     HitButton,
			Rect:     Rect{X: hideX, Y: strip.Y, W: hideW, H: 1},
			Button:   BtnHideSel,
			SpanIdx:  -1,
			Priority: hitPriorityButton,
		})
	}
	if unhideX >= strip.X {
		unhideStyle := bgPill + fgText
		if st.HoverButton == BtnUnhide {
			unhideStyle = bgPillHover + ansiBold + fgWhite
		}
		moveTo(b, unhideX, strip.Y)
		b.WriteString(unhideStyle + unhideLabel + ansiReset)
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
	fillRow(b, r.X, r.Y, r.W, bgBar)

	btnLabel := fmt.Sprintf(" [L] list (%d) ", len(spans))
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
	rightPill := ""
	rightPillStyle := bgPanel + fgDim
	if p.W >= 30 {
		rightPill = " [Tab] focus "
		if st.FocusSpans {
			rightPillStyle = bgPillBlue + fgBlue
		}
	}
	drawBox(b, p, title, borderColor, fgBlue, bgPanel)
	if rightPill != "" && p.W >= 30 {
		pw := ansi.StringWidth(rightPill)
		px := p.X + p.W - 2 - pw
		if px > p.X+len(title)+5 {
			moveTo(b, px, p.Y)
			b.WriteString(rightPillStyle + rightPill + ansiReset)
		}
	}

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

		rowY := innerY
		for i := startIdx; i < len(spans) && rowY < innerY+listH; i++ {
			s := spans[i]
			selected := i == st.SelectedSpan
			inPlayhead := st.Playhead >= s.Start && st.Playhead < s.End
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
			if selected {
				cardBg = bgCardActive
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

				// Line 1: ▍ [BADGE] 01 · name          ● ACTIVE
				drawIndent(rowY, false)
				moveTo(b, cardX, rowY)

				rightBadge := ""
				rightStyle := cardBg + fgMuted
				if selected {
					rightBadge = "● ACTIVE "
					rightStyle = cardBg + ansiBold + fgBlue
				} else if inPlayhead {
					rightBadge = "● "
					rightStyle = cardBg + fgGreen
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
				b.WriteString(cardBg + accentFg + "▍" +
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

				b.WriteString(cardBg + accentFg + "▍" +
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
					marker = "● "
				}
				labelBudget := max(0, cardW-2-durW)
				label := fitPlain(fmt.Sprintf("%s%02d %s %s", marker, i+1, tag, name), labelBudget)
				gap := max(0, cardW-2-ansi.StringWidth(label)-durW)
				nameFg := fgText
				if selected {
					nameFg = ansiBold + fgBright
				}
				b.WriteString(cardBg + accentFg + "▍" +
					cardBg + " " +
					nameFg + label +
					cardBg + strings.Repeat(" ", gap) +
					ansiReset + cardBg + fgDim + durText + ansiReset)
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
		pills := []panelPill{
			{BtnHideSel, " h Hide ", hideStyle},
			{BtnUnhide, " u Unhide ", unhideStyle},
			{BtnNone, "x Split", bgPanel + fgDim},
		}

		px := innerX + 1
		for _, pl := range pills {
			pw := ansi.StringWidth(pl.label)
			if px+pw > innerX+innerW {
				break
			}
			moveTo(b, px, btnY)
			b.WriteString(pl.style + pl.label + ansiReset)
			if pl.id != BtnNone {
				addBoundedHit(hits, layout, HitRegion{
					Kind:     HitButton,
					Rect:     Rect{X: px, Y: btnY, W: pw, H: 1},
					Button:   pl.id,
					SpanIdx:  -1,
					Priority: hitPriorityButton,
				})
			}
			px += pw + 1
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
		pairs = []hintPair{
			{"Spc", "play", false},
			{"[/]", "trim", false},
			{"h", "hide", false},
			{"u", "unhide", false},
			{"L", "list", false},
			{"^S", "save", false},
			{"?", "help", false},
			{"q", "quit", false},
		}
	default:
		pairs = []hintPair{
			{"Space", "play", false},
			{",/.", "step", false},
			{"[/]", "trim", false},
			{"←/→", "scrub", false},
			{"h", "hide", false},
			{"u", "unhide", false},
			{"n/p", "jump", false},
			{"+/-", "zoom", false},
			{"^Z", "undo", !st.CanUndo},
			{"^Y", "redo", !st.CanRedo},
			{"^S", "save", false},
			{"q", "quit", false},
			{"?", "help", false},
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

func renderStatus(b *strings.Builder, layout Layout, st ViewState, zoom float64, kept time.Duration) {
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
	case st.RenamePrompt.Active:
		fillRow(b, r.X, r.Y, r.W, bgPillBlue)
		msg := fmt.Sprintf(" Rename span: %s█  [Enter] Apply  [Esc] Cancel", st.RenamePrompt.Input)
		moveTo(b, r.X, r.Y)
		b.WriteString(bgPillBlue + ansiBold + fgBright + fitPlain(msg, r.W) + ansiReset)
	case st.StatusToast != "":
		fillRow(b, r.X, r.Y, r.W, bgBar)
		moveTo(b, r.X, r.Y)
		b.WriteString(bgBar + fgBlue + " ● " + fgBright + fitPlain(st.StatusToast, max(0, r.W-3)) + ansiReset)
	default:
		fillRow(b, r.X, r.Y, r.W, bgBar)
		dotFg := fgGreen
		state := "Ready"
		if st.Doc != nil && st.Doc.Dirty() {
			dotFg = fgYellow
			state = "Modified"
		}
		meta := fmt.Sprintf(" · zoom %.1f× · kept %s", zoom, formatShortDuration(kept))
		if st.Truncated {
			meta += " · torn tail (use -o to save)"
		}
		right := fmt.Sprintf("%d×%d %s ", layout.Cols, layout.Rows, layout.Mode.String())
		rightW := ansi.StringWidth(right)
		leftMax := max(0, r.W-rightW-1)
		leftSegs := []styledSeg{
			{bgBar + dotFg, " ● "},
			{bgBar + fgText, state},
			{bgBar + fgMuted, fitPlain(meta, max(0, leftMax-3-ansi.StringWidth(state)))},
		}
		moveTo(b, r.X, r.Y)
		writeSegs(b, leftSegs)
		if rightW < r.W {
			moveTo(b, r.X+r.W-rightW, r.Y)
			b.WriteString(bgBar + fgDim + right)
		}
		b.WriteString(ansiReset)
	}
}

func renderHelpModal(b *strings.Builder, layout Layout) {
	type helpRow struct {
		cat  string
		body string
	}
	rows := []helpRow{
		{"Playback", "Space play/pause  ,/. step  ←/→ scrub  Home/End trim"},
		{"Trim    ", "[ / ] set in/out  { / } clear  p / n jump boundary"},
		{"Edit    ", "h hide sel  u unhide  x split  r rename  m mark sel"},
		{"Options ", "s speed  o loop  v show hidden  +/- zoom  0 reset"},
		{"List    ", "Tab / L toggle spans  ↑/↓ or j/k select span"},
		{"History ", "^Z undo  ^Y redo  ^S save  q quit"},
	}
	w := min(layout.Cols-2, 68)
	h := min(layout.Rows-2, len(rows)+4)
	if w < 24 || h < 6 {
		return
	}
	x := (layout.Cols - w) / 2
	y := (layout.Rows - h) / 2
	box := Rect{X: x, Y: y, W: w, H: h}
	drawBox(b, box, "Keyboard Shortcuts", fgBlue, fgBright, bgPanel)
	innerW := w - 2
	for i := 0; i < h-4 && i < len(rows); i++ {
		moveTo(b, x+1, y+1+i)
		prefix := " " + rows[i].cat + "  "
		bodyBudget := max(0, innerW-ansi.StringWidth(prefix))
		body := fitPlain(rows[i].body, bodyBudget)
		pad := max(0, innerW-ansi.StringWidth(prefix)-ansi.StringWidth(body))
		b.WriteString(bgPanel + ansiBold + fgBlue + prefix + ansiReset +
			bgPanel + fgText + body + strings.Repeat(" ", pad) + ansiReset)
	}
	if h >= len(rows)+4 {
		hint := "Press ? or Esc to close"
		hw := ansi.StringWidth(hint)
		padL := max(0, (innerW-hw)/2)
		padR := max(0, innerW-hw-padL)
		moveTo(b, x+1, y+h-2)
		b.WriteString(bgPanel + strings.Repeat(" ", padL) + fgDim + hint + strings.Repeat(" ", padR) + ansiReset)
	}
}

func renderInfoOverlay(
	b *strings.Builder,
	layout Layout,
	st ViewState,
	dur, kept, trimIn, trimOut time.Duration,
	spans []SpanItem,
) {
	fileName := st.FileName
	if fileName == "" {
		fileName = "untitled.shot"
	}
	dims := "—"
	if st.SrcCols > 0 && st.SrcRows > 0 {
		dims = fmt.Sprintf("%d×%d", st.SrcCols, st.SrcRows)
	}
	mode := st.GraphicsMode
	if mode == "" {
		mode = "text"
	}
	sceneCount, hiddenCount := 0, 0
	for _, s := range spans {
		if s.Type == event.SpanHidden {
			hiddenCount++
		} else {
			sceneCount++
		}
	}
	type infoRow struct {
		label string
		val   string
	}
	rows := []infoRow{
		{"File    ", fileName},
		{"Duration", fmt.Sprintf("%s (kept %s)", formatShortDuration(dur), formatShortDuration(kept))},
		{"Size    ", dims},
		{"Graphics", mode},
		{"Trim    ", fmt.Sprintf("%s → %s", formatClock(trimIn), formatClock(trimOut))},
		{"Counts  ", fmt.Sprintf("%d scenes · %d hidden · %d marks", sceneCount, hiddenCount, len(st.Marks))},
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

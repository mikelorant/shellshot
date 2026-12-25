package edit

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/render/fontchain"
	"github.com/mikelorant/shellshot/internal/render/raster"
	"github.com/mikelorant/shellshot/internal/render/theme"
	"github.com/mikelorant/shellshot/internal/tty"
)

const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
	hideCursor     = "\x1b[?25l"
	showCursor     = "\x1b[?25h"
	enableMouse    = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	disableMouse   = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"

	defaultEditorFPS          = 30
	defaultHistoryMax         = DefaultMaxHistory
	dragRenderInterval        = 33 * time.Millisecond
	probeTimeout              = 150 * time.Millisecond
	doubleClickWindow         = 400 * time.Millisecond
	viewportDoubleClickWindow = 400 * time.Millisecond
	scrubStep                 = 250 * time.Millisecond
	scrubShiftStep            = time.Second
	snapGridStep              = 50 * time.Millisecond
	minZoom                   = 1.0
	maxZoom                   = 16.0
)

var speedCycle = []float64{0.5, 1.0, 2.0, 4.0}

// Options configures an interactive editing session.
type Options struct {
	SrcPath   string
	OutPath   string
	Graphics  GraphicsMode
	ThemeName string
	FPS       int
}

// Editor is the headless-testable state machine driving shellshot edit.
type Editor struct {
	opts Options
	idx  *Index
	doc  *Doc
	hist *History

	fps        int
	playhead   time.Duration
	playing    bool
	speedIdx   int
	loop       bool
	showHidden bool

	zoom      float64
	viewStart time.Duration
	viewEnd   time.Duration

	sel          Selection
	markActive   bool
	selectedSpan int
	focusSpans   bool
	drawerOpen   bool
	quitPrompt   bool
	helpOpen     bool
	infoOpen     bool
	renamePrompt RenamePrompt
	statusToast  string
	hoverButton  ButtonID
	quit         bool

	drag              DragState
	lastClickSpan     int
	lastClickAt       time.Time
	lastViewportClick time.Time

	layout     Layout
	hitRegions []HitRegion
	cell       CellPixels

	graphicsMode GraphicsMode
	kitty        *KittyViewport
	kittyDirty   bool
	kittyHidden  bool
	screenDirty  bool

	worker            *RenderWorker
	lastImg           *image.RGBA
	lastSeq           uint64
	committedSeq      uint64
	lastRenderAt      time.Time
	pendingDragRender bool
	renderedSnapAt    time.Duration
	hasRenderedSnap   bool

	now func() time.Time
}

// NewEditor builds an Editor over idx using opts. Call SetRenderWorker to
// enable off-thread rasterization for Kitty and half-block preview output.
func NewEditor(idx *Index, opts Options) *Editor {
	fps := opts.FPS
	if fps <= 0 {
		fps = defaultEditorFPS
	}
	var doc *Doc
	if idx != nil && idx.Doc != nil {
		doc = idx.Doc
	} else {
		doc = NewDoc(0, nil, Trim{}, nil)
	}
	mode := opts.Graphics
	if mode == GraphicsAuto {
		mode = GraphicsText
	}
	selected := -1
	e := &Editor{
		opts:          opts,
		idx:           idx,
		doc:           doc,
		hist:          NewHistory(defaultHistoryMax),
		fps:           fps,
		speedIdx:      1, // 1x
		zoom:          1.0,
		viewStart:     0,
		viewEnd:       doc.Duration,
		selectedSpan:  selected,
		cell:          CellPixels{W: defaultCellPxW, H: defaultCellPxH},
		graphicsMode:  mode,
		kitty:         NewKittyViewport(false),
		lastClickSpan: -1,
		now:           time.Now,
	}
	e.layout = ComputeLayout(120, 36, false)
	if doc.Duration > 0 && idx != nil {
		if vis, ok := idx.NextVisibleTime(doc.Trim.In, doc, false); ok {
			e.playhead = vis
		}
	}
	for i, s := range doc.Spans {
		if !e.showHidden && s.Type == event.SpanHidden {
			continue
		}
		if e.playhead >= s.Start && e.playhead < s.End {
			e.selectedSpan = i
			break
		}
	}
	if e.selectedSpan < 0 {
		for i, s := range doc.Spans {
			if e.showHidden || s.Type != event.SpanHidden {
				e.selectedSpan = i
				break
			}
		}
	}
	return e
}

func (e *Editor) usesRasterWorker() bool {
	return e.graphicsMode == GraphicsKitty || e.graphicsMode == GraphicsHalfBlock
}

// SetRenderWorker attaches an optional off-thread RenderWorker for Kitty and
// half-block modes.
func (e *Editor) SetRenderWorker(w *RenderWorker) {
	e.worker = w
	if w != nil && e.usesRasterWorker() {
		e.requestRender(true)
	}
}

// SetGraphicsMode sets the resolved viewport graphics mode and tmux flag.
func (e *Editor) SetGraphicsMode(mode GraphicsMode, inTmux bool) {
	e.graphicsMode = mode
	e.kitty = NewKittyViewport(inTmux)
	e.kittyDirty = true
	e.kittyHidden = false
	e.hasRenderedSnap = false
	if e.usesRasterWorker() {
		e.requestRender(true)
	}
}

// Doc returns the active document model.
func (e *Editor) Doc() *Doc { return e.doc }

// History returns the undo/redo stack.
func (e *Editor) History() *History { return e.hist }

// Playhead returns the current playhead timestamp.
func (e *Editor) Playhead() time.Duration { return e.playhead }

// Playing reports whether playback is active.
func (e *Editor) Playing() bool { return e.playing }

// Speed returns the current playback speed multiplier.
func (e *Editor) Speed() float64 { return speedCycle[e.speedIdx] }

// Loop reports whether loop playback is enabled.
func (e *Editor) Loop() bool { return e.loop }

// ShowHidden reports whether hidden spans are shown during preview/playback.
func (e *Editor) ShowHidden() bool { return e.showHidden }

// Zoom returns the current timeline zoom factor.
func (e *Editor) Zoom() float64 { return e.zoom }

// Selection returns the active timeline selection.
func (e *Editor) Selection() Selection { return e.sel }

// SelectedSpan returns the currently selected span index, or -1.
func (e *Editor) SelectedSpan() int { return e.selectedSpan }

// StatusToast returns the current status bar toast message.
func (e *Editor) StatusToast() string { return e.statusToast }

// QuitRequested reports whether the user requested to exit the editor.
func (e *Editor) QuitRequested() bool { return e.quit }

// QuitPromptOpen reports whether the unsaved-changes quit prompt is visible.
func (e *Editor) QuitPromptOpen() bool { return e.quitPrompt }

// HelpOpen reports whether the keyboard shortcuts overlay is visible.
func (e *Editor) HelpOpen() bool { return e.helpOpen }

// InfoOpen reports whether the recording info overlay is visible.
func (e *Editor) InfoOpen() bool { return e.infoOpen }

// Dirty reports whether the document has unsaved edits.
func (e *Editor) Dirty() bool { return e.doc.Dirty() }

// Layout returns the most recently computed screen layout.
func (e *Editor) Layout() Layout { return e.layout }

// ViewState snapshots the editor state for RenderChrome.
func (e *Editor) ViewState() ViewState {
	srcCols, srcRows := 0, 0
	var fileSize int64
	var recordedAt time.Time
	truncated := false
	var activity []float64
	var marks []Mark
	if e.idx != nil {
		srcCols = int(e.idx.Head.Cols)
		srcRows = int(e.idx.Head.Rows)
		fileSize = e.idx.FileSize
		if e.idx.Head.StartedUnixNS > 0 {
			recordedAt = time.Unix(0, e.idx.Head.StartedUnixNS)
		}
		truncated = e.idx.Truncated()
		marks = e.idx.Marks
		if trackW := e.layout.Track.W; trackW > 0 {
			dur := max(0, e.doc.Duration)
			vs, ve := normalizeViewWindow(dur, e.viewStart, e.viewEnd)
			activity = e.idx.ActivityBuckets(trackW, vs, ve)
		}
	}
	fileName := filepath.Base(e.opts.SrcPath)
	if e.opts.SrcPath == "" {
		fileName = "untitled.shot"
	}
	modeLabel := "text"
	switch e.graphicsMode {
	case GraphicsKitty:
		modeLabel = "kitty"
	case GraphicsHalfBlock:
		modeLabel = "halfblock"
	}
	return ViewState{
		FileName:     fileName,
		Doc:          e.doc,
		Playhead:     e.playhead,
		Playing:      e.playing,
		Speed:        e.Speed(),
		Loop:         e.loop,
		ShowHidden:   e.showHidden,
		Zoom:         e.zoom,
		ViewStart:    e.viewStart,
		ViewEnd:      e.viewEnd,
		Selection:    e.sel,
		SelectedSpan: e.selectedSpan,
		FocusSpans:   e.focusSpans,
		DrawerOpen:   e.drawerOpen,
		QuitPrompt:   e.quitPrompt,
		HelpOpen:     e.helpOpen,
		InfoOpen:     e.infoOpen,
		RenamePrompt: e.renamePrompt,
		GraphicsMode: modeLabel,
		StatusToast:  e.statusToast,
		CanUndo:      e.hist.CanUndo(),
		CanRedo:      e.hist.CanRedo(),
		SrcCols:      srcCols,
		SrcRows:      srcRows,
		FileSize:     fileSize,
		RecordedAt:   recordedAt,
		Truncated:    truncated,
		HoverButton:  e.hoverButton,
		Activity:     activity,
		Marks:        marks,
	}
}

// Resize updates terminal cell dimensions and cell pixel size, recomputes the
// layout, and schedules a fresh Kitty render if applicable.
func (e *Editor) Resize(cols, rows int, cell CellPixels) {
	if cell.W > 0 {
		e.cell.W = cell.W
	}
	if cell.H > 0 {
		e.cell.H = cell.H
	}
	e.layout = ComputeLayout(cols, rows, e.drawerOpen)
	if e.layout.Mode == LayoutStandard {
		e.drawerOpen = false
	}
	e.kittyDirty = true
	e.screenDirty = true
	e.hasRenderedSnap = false
	if e.usesRasterWorker() && !e.overlayCoversViewport() && e.layout.Mode != LayoutTooSmall {
		e.requestRender(true)
	}
}

// Render produces one complete terminal frame (chrome + viewport preview).
func (e *Editor) Render() string {
	clearAll := e.screenDirty
	e.screenDirty = false

	chrome, hits := RenderChrome(e.layout, e.ViewState())
	e.hitRegions = hits

	var b strings.Builder
	if clearAll {
		chrome = strings.TrimPrefix(chrome, syncBegin)
		chrome = strings.TrimSuffix(chrome, syncEnd)
		b.WriteString(syncBegin)
		b.WriteString(bgCanvas)
		b.WriteString("\x1b[2J")
	}
	b.WriteString(chrome)
	e.writePreview(&b, clearAll)
	if clearAll {
		b.WriteString(syncEnd)
	}
	return b.String()
}

func (e *Editor) writePreview(b *strings.Builder, clearAll bool) {
	if e.layout.Mode == LayoutTooSmall || e.overlayCoversViewport() {
		if e.graphicsMode == GraphicsKitty && e.kitty != nil && !e.kittyHidden {
			b.WriteString(e.kitty.Hide())
			e.kittyHidden = true
		}
		return
	}

	if clearAll {
		b.WriteString(clearPreviewInner(e.layout.PreviewInner))
	}

	clearIfNeeded := func() {
		if !clearAll {
			b.WriteString(clearPreviewInner(e.layout.PreviewInner))
		}
	}

	switch e.graphicsMode {
	case GraphicsText:
		if e.idx == nil {
			clearIfNeeded()
			return
		}
		frame, ok := e.idx.FrameAt(e.playhead)
		if !ok {
			clearIfNeeded()
			return
		}
		b.WriteString(RenderTextPreview(frame.Snap, e.layout.PreviewInner))
	case GraphicsHalfBlock:
		if e.lastImg == nil {
			clearIfNeeded()
			return
		}
		e.kittyDirty = false
		e.kittyHidden = false
		b.WriteString(RenderHalfBlockPreview(e.lastImg, e.layout.PreviewInner, e.cell))
	default:
		if e.kitty != nil && e.lastImg != nil && (e.kittyDirty || e.kittyHidden) {
			seq, err := e.kitty.RenderFrame(e.lastImg, e.layout.PreviewInner, e.cell)
			if err != nil {
				e.statusToast = fmt.Sprintf("Kitty error: %v", err)
				return
			}
			e.kittyDirty = false
			e.kittyHidden = false
			b.WriteString(seq)
			return
		}
		if e.lastImg == nil && e.kittyDirty {
			e.kittyDirty = false
			clearIfNeeded()
		}
	}
}

func clearPreviewInner(inner Rect) string {
	if inner.Empty() {
		return ""
	}
	var b strings.Builder
	for y := inner.Y; y < inner.Y+inner.H; y++ {
		fillRow(&b, inner.X, y, inner.W, bgCanvas)
	}
	return b.String()
}

// HandleRenderResult applies a completed off-thread render if it is not stale.
func (e *Editor) HandleRenderResult(res RenderResult) {
	if res.Seq < e.lastSeq {
		return
	}
	if res.Err != nil {
		if res.Err != context.Canceled {
			e.statusToast = fmt.Sprintf("Render error: %v", res.Err)
		}
		return
	}
	if res.Img == nil {
		return
	}
	e.lastImg = res.Img
	e.committedSeq = res.Seq
	e.kittyDirty = true
}

// playbackBounds returns the first and last visible timestamps within
// [trimIn, trimOut] for playback. When showHidden is false, end stops before
// any hidden span reaching trimOut instead of landing on trimOut itself.
// hasVisible is false when the trimmed range is empty or entirely hidden.
func (e *Editor) playbackBounds(trimIn, trimOut time.Duration) (first, end time.Duration, hasVisible bool) {
	if trimIn >= trimOut {
		return 0, 0, false
	}
	if e.showHidden || e.idx == nil {
		return trimIn, trimOut, true
	}
	first, ok := e.idx.NextVisibleTime(trimIn, e.doc, false)
	if !ok || first > trimOut {
		return 0, 0, false
	}
	last, ok := e.idx.PrevVisibleTime(trimOut, e.doc, false)
	if !ok || last < trimIn {
		return 0, 0, false
	}
	// PrevVisibleTime treats trimOut < dur as the start of an exclusive trim skip
	// and returns trimOut-1 when no hidden span covers the tail. Keep trimOut
	// exact in that case, and stop at last when a hidden span reaches trimOut.
	if last < trimOut-1 {
		return first, last, true
	}
	return first, trimOut, true
}

// Tick advances the playback clock by dt and flushes any throttled drag render.
func (e *Editor) Tick(dt time.Duration) {
	if e.pendingDragRender && e.now().Sub(e.lastRenderAt) >= dragRenderInterval {
		e.pendingDragRender = false
		e.requestRender(true)
	}
	if !e.playing || dt <= 0 || e.doc.Duration <= 0 {
		return
	}
	dur := e.doc.Duration
	trimIn := e.doc.Trim.In
	trimOut := e.doc.Trim.EffectiveOut(dur)
	step := time.Duration(float64(dt) * e.Speed())
	if step <= 0 {
		return
	}
	first, end, hasVisible := e.playbackBounds(trimIn, trimOut)
	if !hasVisible {
		e.playing = false
		return
	}
	next := e.playhead + step
	if !e.showHidden && e.idx != nil {
		if vis, ok := e.idx.NextVisibleTime(next, e.doc, false); ok && vis <= end {
			next = vis
		} else {
			next = end
		}
	}
	if next >= end {
		if e.loop {
			e.setPlayhead(first, false)
			return
		}
		e.playing = false
		e.setPlayhead(end, false)
		return
	}
	e.setPlayhead(next, false)
}

// HandleKey processes one decoded keyboard event.
func (e *Editor) HandleKey(ev InputEvent) {
	if ev.Kind != InputKey {
		return
	}
	if e.quitPrompt {
		e.handleQuitPromptKey(ev)
		return
	}
	if e.renamePrompt.Active {
		e.handleRenamePromptKey(ev)
		return
	}
	if e.helpOpen {
		if ev.Key == KeyEsc || (ev.Key == KeyRune && (ev.Rune == '?' || ev.Rune == 'q')) {
			e.helpOpen = false
			e.kittyDirty = true
			return
		}
		if ev.Key == KeyCtrlC {
			e.helpOpen = false
			e.kittyDirty = true
			e.requestQuit()
		}
		return
	}
	if e.infoOpen {
		if ev.Key == KeyEsc {
			e.infoOpen = false
			e.kittyDirty = true
			return
		}
		if ev.Key == KeyCtrlC {
			e.infoOpen = false
			e.kittyDirty = true
			e.requestQuit()
		}
		return
	}

	switch ev.Key {
	case KeyCtrlC:
		e.requestQuit()
	case KeyCtrlS:
		e.saveAndToast()
	case KeyCtrlZ:
		e.undo()
	case KeyCtrlY:
		e.redo()
	case KeyTab, KeyShiftTab:
		e.toggleSpansFocus()
	case KeyLeft:
		e.playing = false
		delta := scrubStep
		if ev.Shift {
			delta = scrubShiftStep
		}
		e.setPlayhead(e.playhead-delta, false)
	case KeyRight:
		e.playing = false
		delta := scrubStep
		if ev.Shift {
			delta = scrubShiftStep
		}
		e.setPlayhead(e.playhead+delta, false)
	case KeyHome:
		e.playing = false
		if ev.Shift {
			e.setPlayhead(0, false)
		} else {
			e.setPlayhead(e.doc.Trim.In, false)
		}
	case KeyEnd:
		e.playing = false
		if ev.Shift {
			e.setPlayhead(e.doc.Duration, false)
		} else {
			e.setPlayhead(e.doc.Trim.EffectiveOut(e.doc.Duration), false)
		}
	case KeyUp:
		if ev.Shift {
			e.seekSelectedSpanEdge(false)
		} else {
			e.moveSelectedSpan(-1)
		}
	case KeyDown:
		if ev.Shift {
			e.seekSelectedSpanEdge(true)
		} else {
			e.moveSelectedSpan(1)
		}
	case KeyDelete:
		e.deleteSelectedScene()
	case KeyRune:
		e.handleRune(ev)
	}
}

func (e *Editor) handleQuitPromptKey(ev InputEvent) {
	if ev.Key == KeyEsc {
		e.quitPrompt = false
		e.statusToast = "Quit cancelled"
		return
	}
	if ev.Key != KeyRune {
		return
	}
	switch ev.Rune {
	case 's', 'S', 'y', 'Y':
		e.quitPrompt = false
		if err := e.Save(); err != nil {
			e.statusToast = fmt.Sprintf("Save failed: %v", err)
			return
		}
		e.quit = true
	case 'd', 'D', 'n', 'N':
		e.quitPrompt = false
		e.quit = true
	case 'c', 'C':
		e.quitPrompt = false
		e.statusToast = "Quit cancelled"
	}
}

func (e *Editor) handleRenamePromptKey(ev InputEvent) {
	switch ev.Key {
	case KeyCtrlC:
		e.renamePrompt = RenamePrompt{}
		e.requestQuit()
	case KeyEsc:
		create := e.renamePrompt.Create
		e.renamePrompt = RenamePrompt{}
		if create {
			e.statusToast = "Add scene cancelled"
		} else {
			e.statusToast = "Rename cancelled"
		}
	case KeyEnter:
		p := e.renamePrompt
		e.renamePrompt = RenamePrompt{}
		if p.Create {
			name := strings.TrimSpace(p.Input)
			before := e.doc.Snapshot()
			created, err := e.doc.AddScene(p.Start, p.End, name)
			if err != nil {
				e.statusToast = fmt.Sprintf("Add scene failed: %v", err)
				return
			}
			e.markActive = false
			e.sel = Selection{}
			for i, s := range e.doc.Spans {
				if s.ID == created.ID {
					e.selectedSpan = i
					break
				}
			}
			if e.hist.Commit(e.doc, fmt.Sprintf("add scene %q", created.Name), before) {
				e.statusToast = fmt.Sprintf("Added scene %s", created.Name)
			}
			return
		}
		name := p.Input
		if e.selectedSpan < 0 || e.selectedSpan >= len(e.doc.Spans) {
			return
		}
		id := e.doc.Spans[e.selectedSpan].ID
		before := e.doc.Snapshot()
		if err := e.doc.Rename(id, name); err != nil {
			e.statusToast = fmt.Sprintf("Rename failed: %v", err)
			return
		}
		if e.hist.Commit(e.doc, "rename span", before) {
			e.statusToast = fmt.Sprintf("Renamed span to %q", name)
		} else {
			e.statusToast = "Name unchanged"
		}
	case KeyBackspace:
		if e.renamePrompt.Input != "" {
			_, size := utf8.DecodeLastRuneInString(e.renamePrompt.Input)
			e.renamePrompt.Input = e.renamePrompt.Input[:len(e.renamePrompt.Input)-size]
		}
	case KeyRune:
		if ev.Alt {
			return
		}
		if len(e.renamePrompt.Input)+utf8.RuneLen(ev.Rune) <= event.MaxSpanName {
			e.renamePrompt.Input += string(ev.Rune)
		}
	}
}

func (e *Editor) handleRune(ev InputEvent) {
	if ev.Alt {
		return
	}
	switch ev.Rune {
	case ' ':
		e.togglePlay()
	case ',':
		e.stepFrame(-1)
	case '.':
		e.stepFrame(1)
	case 'p':
		e.jumpBoundary(-1)
	case 'n':
		e.jumpBoundary(1)
	case 's':
		e.cycleSpeed()
	case 'o':
		e.toggleLoop()
	case 'v':
		e.toggleShowHidden()
	case 'm':
		e.toggleMark()
	case 'h':
		e.hideActive()
	case 'u':
		e.unhideActive()
	case '[':
		e.setTrimInAtPlayhead()
	case ']':
		e.setTrimOutAtPlayhead()
	case '{':
		e.clearTrimIn()
	case '}':
		e.clearTrimOut()
	case 'x':
		e.splitAtPlayhead()
	case 'r':
		e.openRenamePrompt()
	case 'a':
		e.openAddScenePrompt()
	case 'd':
		e.deleteSelectedScene()
	case 'q':
		e.requestQuit()
	case '?':
		e.helpOpen = !e.helpOpen
		if !e.helpOpen {
			e.kittyDirty = true
		}
	case 'L', 'l':
		e.toggleSpansFocus()
	case 'k':
		e.moveSelectedSpan(-1)
	case 'j':
		e.moveSelectedSpan(1)
	case '+', '=':
		e.zoomAt(2.0, e.playhead)
	case '-':
		e.zoomAt(0.5, e.playhead)
	case '0':
		e.resetZoom()
	case 'H', '<':
		e.panTimeline(-0.25)
	case 'J', '>':
		e.panTimeline(0.25)
	}
}

// HandleMouse processes one decoded SGR 1006 mouse event.
func (e *Editor) HandleMouse(ev MouseEvent) {
	switch ev.Action {
	case MouseWheelUp, MouseWheelDown, MouseWheelLeft, MouseWheelRight:
		e.handleWheel(ev)
		return
	case MouseMove:
		e.updateHover(ev.X, ev.Y)
		return
	case MouseDrag:
		e.handleMouseDrag(ev)
		return
	case MouseRelease:
		e.handleMouseRelease(ev)
		return
	case MousePress:
		e.handleMousePress(ev)
	}
}

func (e *Editor) handleWheel(ev MouseEvent) {
	if !e.layout.SpansPanel.Empty() && e.layout.SpansPanel.Contains(ev.X, ev.Y) {
		switch ev.Action {
		case MouseWheelUp:
			e.moveSelectedSpan(-1)
		case MouseWheelDown:
			e.moveSelectedSpan(1)
		}
		return
	}
	inTimeline := e.layout.Timeline.Contains(ev.X, ev.Y) || e.layout.Ruler.Contains(ev.X, ev.Y) ||
		e.layout.Track.Contains(ev.X, ev.Y) || e.layout.SceneLane.Contains(ev.X, ev.Y)
	if !inTimeline {
		return
	}
	anchor := ColToTime(ev.X, e.layout.Track, e.viewStart, e.viewEnd)
	switch ev.Action {
	case MouseWheelUp:
		if ev.Shift {
			e.panTimeline(-0.25)
		} else {
			e.zoomAt(2.0, anchor)
		}
	case MouseWheelDown:
		if ev.Shift {
			e.panTimeline(0.25)
		} else {
			e.zoomAt(0.5, anchor)
		}
	case MouseWheelLeft:
		e.panTimeline(-0.25)
	case MouseWheelRight:
		e.panTimeline(0.25)
	}
}

func (e *Editor) updateHover(x, y int) {
	hit, ok := e.hitTest(x, y)
	if ok && hit.Kind == HitButton {
		e.hoverButton = hit.Button
		return
	}
	e.hoverButton = BtnNone
}

func (e *Editor) handleMousePress(ev MouseEvent) {
	if ev.Button != MouseButtonLeft {
		return
	}
	if e.helpOpen {
		e.helpOpen = false
		e.kittyDirty = true
		return
	}
	if e.infoOpen {
		e.infoOpen = false
		e.lastViewportClick = time.Time{}
		e.kittyDirty = true
		return
	}
	if e.quitPrompt || e.renamePrompt.Active {
		return
	}

	hit, ok := e.hitTest(ev.X, ev.Y)
	if !ok {
		e.lastViewportClick = time.Time{}
		return
	}
	if hit.Kind != HitViewport {
		e.lastViewportClick = time.Time{}
	}
	switch hit.Kind {
	case HitButton:
		e.fireButton(hit.Button)
	case HitTrimIn:
		e.playing = false
		e.drag.Begin(DragTrimIn, ev, e.doc.Trim.In, e.doc, "trim in")
	case HitTrimOut:
		e.playing = false
		e.drag.Begin(DragTrimOut, ev, e.doc.Trim.EffectiveOut(e.doc.Duration), e.doc, "trim out")
	case HitPlayhead:
		if ev.Shift {
			e.beginShiftSelect(ev)
			return
		}
		e.playing = false
		e.drag.Begin(DragPlayhead, ev, e.playhead, nil, "")
	case HitRuler:
		if ev.Shift {
			e.beginShiftSelect(ev)
			return
		}
		e.playing = false
		t := ColToTime(ev.X, e.layout.Track, e.viewStart, e.viewEnd)
		e.setPlayhead(t, false)
		e.drag.Begin(DragPlayhead, ev, t, nil, "")
	case HitSpanHidden, HitSpanScene:
		e.selectSpanClick(hit.SpanIdx)
	case HitTrack:
		if ev.Shift {
			e.beginShiftSelect(ev)
			return
		}
		e.playing = false
		anchor := ColToTime(ev.X, e.layout.Track, e.viewStart, e.viewEnd)
		e.markActive = false
		e.sel = Selection{HasSel: true, SelStart: anchor, SelEnd: anchor}
		e.drag.Begin(DragSelect, ev, anchor, nil, "")
	case HitSpanRow:
		e.selectSpan(hit.SpanIdx, true)
	case HitViewport:
		now := e.now()
		if !e.lastViewportClick.IsZero() && now.Sub(e.lastViewportClick) <= viewportDoubleClickWindow {
			e.lastViewportClick = time.Time{}
			e.infoOpen = !e.infoOpen
			if !e.infoOpen {
				e.kittyDirty = true
			}
			return
		}
		e.lastViewportClick = now
		e.togglePlay()
	}
}

func (e *Editor) beginShiftSelect(ev MouseEvent) {
	t := ColToTime(ev.X, e.layout.Track, e.viewStart, e.viewEnd)
	e.playing = false
	e.markActive = false
	e.sel = Selection{HasSel: true, SelStart: e.playhead, SelEnd: t}
	e.drag.Begin(DragSelect, ev, e.playhead, nil, "")
}

func (e *Editor) handleMouseDrag(ev MouseEvent) {
	if !e.drag.Active() {
		return
	}
	e.drag.Update(ev)
	t := ColToTime(ev.X, e.layout.Track, e.viewStart, e.viewEnd)
	switch e.drag.Kind {
	case DragPlayhead:
		e.setPlayhead(t, true)
	case DragTrimIn:
		t = e.snapTime(t)
		minGap := e.frameDuration()
		limit := e.doc.Trim.EffectiveOut(e.doc.Duration) - minGap
		if limit < 0 {
			limit = 0
		}
		e.doc.SetTrimIn(clampDuration(t, 0, limit))
		e.setPlayhead(e.doc.Trim.In, true)
	case DragTrimOut:
		t = e.snapTime(t)
		if t >= e.doc.Duration {
			e.doc.SetTrimOut(e.doc.Duration)
			e.setPlayhead(e.doc.Duration, true)
		} else {
			minGap := e.frameDuration()
			lo := e.doc.Trim.In + minGap
			if lo > e.doc.Duration {
				lo = e.doc.Duration
			}
			e.doc.SetTrimOut(clampDuration(t, lo, e.doc.Duration))
			e.setPlayhead(e.doc.Trim.EffectiveOut(e.doc.Duration), true)
		}
	case DragSelect:
		e.sel = Selection{HasSel: true, SelStart: e.drag.Anchor, SelEnd: t}
	}
}

func (e *Editor) handleMouseRelease(ev MouseEvent) {
	if !e.drag.Active() {
		return
	}
	anchor := e.drag.Anchor
	committed, label, prevKind := e.drag.End(ev, e.doc, e.hist)
	if committed {
		e.statusToast = fmt.Sprintf("Updated %s", label)
	}
	if prevKind == DragSelect {
		lo, hi := e.sel.Normalized()
		if hi <= lo {
			e.sel = Selection{}
			e.setPlayhead(anchor, false)
		}
	}
	if e.pendingDragRender || prevKind == DragPlayhead || prevKind == DragTrimIn || prevKind == DragTrimOut {
		e.pendingDragRender = false
		e.requestRender(true)
	}
}

func (e *Editor) fireButton(btn ButtonID) {
	switch btn {
	case BtnPrev:
		e.jumpBoundary(-1)
	case BtnStepBack:
		e.stepFrame(-1)
	case BtnPlay:
		e.togglePlay()
	case BtnStepFwd:
		e.stepFrame(1)
	case BtnNext:
		e.jumpBoundary(1)
	case BtnSpeed:
		e.cycleSpeed()
	case BtnLoop:
		e.toggleLoop()
	case BtnShowHidden:
		e.toggleShowHidden()
	case BtnSave:
		e.saveAndToast()
	case BtnHideSel:
		e.hideActive()
	case BtnUnhide:
		e.unhideActive()
	case BtnSplit:
		e.splitAtPlayhead()
	case BtnAddScene:
		e.openAddScenePrompt()
	case BtnToggleList:
		e.toggleSpansFocus()
	}
}

func (e *Editor) selectSpanClick(idx int) {
	now := e.now()
	double := idx == e.lastClickSpan && now.Sub(e.lastClickAt) <= doubleClickWindow
	e.lastClickSpan = idx
	e.lastClickAt = now
	e.selectSpan(idx, double)
}

func (e *Editor) selectSpan(idx int, seek bool) {
	if idx < 0 || idx >= len(e.doc.Spans) {
		return
	}
	e.selectedSpan = idx
	if seek {
		e.playing = false
		e.setPlayhead(e.doc.Spans[idx].Start, false)
	}
}

func (e *Editor) moveSelectedSpan(dir int) {
	if len(e.doc.Spans) == 0 {
		e.selectedSpan = -1
		return
	}
	if e.showHidden {
		if e.selectedSpan < 0 {
			e.selectedSpan = 0
		} else {
			e.selectedSpan = clampInt(e.selectedSpan+dir, 0, len(e.doc.Spans)-1)
		}
		e.playing = false
		e.setPlayhead(e.doc.Spans[e.selectedSpan].Start, false)
		return
	}
	if e.selectedSpan < 0 {
		for i, s := range e.doc.Spans {
			if s.Type != event.SpanHidden {
				e.selectedSpan = i
				e.playing = false
				e.setPlayhead(s.Start, false)
				return
			}
		}
		return
	}
	if dir == 0 {
		return
	}
	for i := e.selectedSpan + dir; i >= 0 && i < len(e.doc.Spans); i += dir {
		if e.doc.Spans[i].Type != event.SpanHidden {
			e.selectedSpan = i
			e.playing = false
			e.setPlayhead(e.doc.Spans[i].Start, false)
			return
		}
	}
}

func (e *Editor) seekSelectedSpanEdge(end bool) {
	if e.selectedSpan < 0 || e.selectedSpan >= len(e.doc.Spans) {
		return
	}
	e.playing = false
	s := e.doc.Spans[e.selectedSpan]
	target := s.Start
	if end {
		target = s.End
	}
	e.setPlayhead(target, false)
}

func (e *Editor) togglePlay() {
	if e.doc.Duration <= 0 {
		return
	}
	if e.playing {
		e.playing = false
		return
	}
	trimIn := e.doc.Trim.In
	trimOut := e.doc.Trim.EffectiveOut(e.doc.Duration)
	first, end, hasVisible := e.playbackBounds(trimIn, trimOut)
	if !hasVisible {
		return
	}
	if e.playhead >= end {
		e.setPlayhead(first, false)
	}
	e.playing = true
}

func (e *Editor) stepFrame(dir int) {
	e.playing = false
	delta := e.frameDuration() * time.Duration(dir)
	e.setPlayhead(e.playhead+delta, false)
}

func (e *Editor) jumpBoundary(dir int) {
	e.playing = false
	pts := e.boundaries()
	if len(pts) == 0 {
		return
	}
	if dir < 0 {
		target := pts[0]
		for _, p := range pts {
			if p < e.playhead {
				target = p
			} else {
				break
			}
		}
		e.setPlayhead(target, false)
		return
	}
	target := pts[len(pts)-1]
	for _, p := range pts {
		if p > e.playhead {
			target = p
			break
		}
	}
	e.setPlayhead(target, false)
}

func (e *Editor) boundaries() []time.Duration {
	pts := make([]time.Duration, 0, len(e.doc.Spans)*2+4)
	pts = append(pts, 0, e.doc.Duration)
	if e.doc.Trim.In > 0 {
		pts = append(pts, e.doc.Trim.In)
	}
	if e.doc.Trim.Out > 0 {
		pts = append(pts, e.doc.Trim.Out)
	}
	for _, s := range e.doc.Spans {
		pts = append(pts, s.Start, s.End)
	}
	slices.Sort(pts)
	return slices.Compact(pts)
}

func (e *Editor) cycleSpeed() {
	e.speedIdx = (e.speedIdx + 1) % len(speedCycle)
	e.statusToast = fmt.Sprintf("Speed %gx", e.Speed())
}

func (e *Editor) toggleLoop() {
	e.loop = !e.loop
	if e.loop {
		e.statusToast = "Loop on"
	} else {
		e.statusToast = "Loop off"
	}
}

func (e *Editor) toggleShowHidden() {
	e.showHidden = !e.showHidden
	if e.showHidden {
		e.statusToast = "Showing hidden spans"
	} else {
		e.statusToast = "Skipping hidden spans"
	}
	e.requestRender(true)
}

func (e *Editor) toggleMark() {
	if e.markActive {
		e.markActive = false
		e.sel = Selection{}
		e.statusToast = "Selection cleared"
		return
	}
	e.markActive = true
	e.sel = Selection{HasSel: true, SelStart: e.playhead, SelEnd: e.playhead}
	e.statusToast = fmt.Sprintf("Mark set at %s", formatClock(e.playhead))
}

func (e *Editor) hideActive() {
	var lo, hi time.Duration
	switch {
	case e.sel.HasSel:
		lo, hi = e.sel.Normalized()
	case e.selectedSpan >= 0 && e.selectedSpan < len(e.doc.Spans):
		s := e.doc.Spans[e.selectedSpan]
		lo, hi = s.Start, s.End
	default:
		for _, s := range e.doc.Spans {
			if e.playhead >= s.Start && e.playhead < s.End {
				lo, hi = s.Start, s.End
				break
			}
		}
	}
	if hi <= lo {
		e.statusToast = "Select a range or span to hide"
		return
	}
	before := e.doc.Snapshot()
	if err := e.doc.HideRange(lo, hi); err != nil {
		e.statusToast = fmt.Sprintf("Hide failed: %v", err)
		return
	}
	e.markActive = false
	e.sel = Selection{}
	e.clampSelectedSpan()
	if e.hist.Commit(e.doc, fmt.Sprintf("hide %s–%s", formatClock(lo), formatClock(hi)), before) {
		e.statusToast = fmt.Sprintf("Hidden %s–%s", formatClock(lo), formatClock(hi))
	}
}

func (e *Editor) unhideActive() {
	var lo, hi time.Duration
	found := false
	if e.selectedSpan >= 0 && e.selectedSpan < len(e.doc.Spans) && e.doc.Spans[e.selectedSpan].Type == event.SpanHidden {
		s := e.doc.Spans[e.selectedSpan]
		lo, hi = s.Start, s.End
		found = true
	} else {
		for _, s := range e.doc.Spans {
			if s.Type == event.SpanHidden && e.playhead >= s.Start && e.playhead <= s.End {
				lo, hi = s.Start, s.End
				found = true
				break
			}
		}
	}
	if !found && e.sel.HasSel {
		lo, hi = e.sel.Normalized()
		found = hi > lo
	}
	if !found || hi <= lo {
		e.statusToast = "No hidden span selected or under playhead"
		return
	}
	before := e.doc.Snapshot()
	if err := e.doc.Unhide(lo, hi); err != nil {
		e.statusToast = fmt.Sprintf("Unhide failed: %v", err)
		return
	}
	e.markActive = false
	e.sel = Selection{}
	e.clampSelectedSpan()
	if e.hist.Commit(e.doc, fmt.Sprintf("unhide %s–%s", formatClock(lo), formatClock(hi)), before) {
		e.statusToast = fmt.Sprintf("Unhidden %s–%s", formatClock(lo), formatClock(hi))
	} else {
		e.statusToast = "Nothing to unhide"
	}
}

func (e *Editor) setTrimInAtPlayhead() {
	effectiveOut := e.doc.Trim.EffectiveOut(e.doc.Duration)
	if e.doc.Duration > 0 && e.playhead >= effectiveOut {
		e.statusToast = "Trim In must be before Trim Out"
		return
	}
	minGap := e.frameDuration()
	limit := effectiveOut - minGap
	if limit < 0 {
		limit = 0
	}
	before := e.doc.Snapshot()
	e.doc.SetTrimIn(clampDuration(e.playhead, 0, limit))
	if e.hist.Commit(e.doc, "trim in", before) {
		e.statusToast = fmt.Sprintf("Trim In set to %s", formatClock(e.doc.Trim.In))
	}
}

func (e *Editor) setTrimOutAtPlayhead() {
	if e.playhead >= e.doc.Duration {
		before := e.doc.Snapshot()
		e.doc.SetTrimOut(e.doc.Duration)
		if e.hist.Commit(e.doc, "trim out", before) {
			e.statusToast = fmt.Sprintf("Trim Out set to %s", formatClock(e.doc.Trim.EffectiveOut(e.doc.Duration)))
		}
		return
	}
	if e.playhead <= e.doc.Trim.In {
		e.statusToast = "Trim Out must be after Trim In"
		return
	}
	minGap := e.frameDuration()
	lo := e.doc.Trim.In + minGap
	t := e.playhead
	if t < lo {
		if lo >= e.doc.Duration {
			t = e.doc.Duration
		} else {
			t = lo
		}
	}
	before := e.doc.Snapshot()
	e.doc.SetTrimOut(t)
	if e.hist.Commit(e.doc, "trim out", before) {
		e.statusToast = fmt.Sprintf("Trim Out set to %s", formatClock(e.doc.Trim.EffectiveOut(e.doc.Duration)))
	}
}

func (e *Editor) clearTrimIn() {
	before := e.doc.Snapshot()
	e.doc.Trim.In = 0
	e.doc.Normalize()
	if e.hist.Commit(e.doc, "clear trim in", before) {
		e.statusToast = "Trim In cleared"
	}
}

func (e *Editor) clearTrimOut() {
	before := e.doc.Snapshot()
	e.doc.Trim.Out = 0
	e.doc.Normalize()
	if e.hist.Commit(e.doc, "clear trim out", before) {
		e.statusToast = "Trim Out cleared"
	}
}

func (e *Editor) splitAtPlayhead() {
	before := e.doc.Snapshot()
	if err := e.doc.SplitAt(e.playhead); err != nil {
		e.statusToast = fmt.Sprintf("Split failed: %v", err)
		return
	}
	e.clampSelectedSpan()
	if e.hist.Commit(e.doc, fmt.Sprintf("split at %s", formatClock(e.playhead)), before) {
		e.statusToast = fmt.Sprintf("Split at %s", formatClock(e.playhead))
	}
}

func (e *Editor) openRenamePrompt() {
	if e.selectedSpan < 0 || e.selectedSpan >= len(e.doc.Spans) {
		e.statusToast = "No span selected"
		return
	}
	e.renamePrompt = RenamePrompt{
		Active: true,
		Input:  e.doc.Spans[e.selectedSpan].Name,
	}
}

func (e *Editor) openAddScenePrompt() {
	if !e.sel.HasSel {
		e.statusToast = "Select a range first to add a scene"
		return
	}
	lo, hi := e.sel.Normalized()
	lo = clampDuration(lo, 0, e.doc.Duration)
	hi = clampDuration(hi, 0, e.doc.Duration)
	if hi <= lo {
		e.statusToast = "Select a range first to add a scene"
		return
	}
	if e.doc.sceneOverlaps(lo, hi) {
		e.statusToast = "Selection overlaps an existing scene"
		return
	}
	e.renamePrompt = RenamePrompt{
		Active: true,
		Create: true,
		Start:  lo,
		End:    hi,
	}
}

func (e *Editor) deleteSelectedScene() {
	if e.selectedSpan < 0 || e.selectedSpan >= len(e.doc.Spans) {
		e.statusToast = "No span selected"
		return
	}
	s := e.doc.Spans[e.selectedSpan]
	if s.Type == event.SpanHidden {
		e.statusToast = "Use u to unhide a hidden span"
		return
	}
	name := s.Name
	if name == "" {
		name = "scene"
	}
	before := e.doc.Snapshot()
	if err := e.doc.DeleteScene(s.ID); err != nil {
		e.statusToast = fmt.Sprintf("Delete scene failed: %v", err)
		return
	}
	e.clampSelectedSpan()
	if e.hist.Commit(e.doc, fmt.Sprintf("delete scene %s", name), before) {
		e.statusToast = fmt.Sprintf("Deleted scene %s", name)
	}
}

func (e *Editor) undo() {
	label, ok := e.hist.Undo(e.doc)
	if !ok {
		e.statusToast = "Nothing to undo"
		return
	}
	e.clampSelectedSpan()
	e.statusToast = "Undo: " + label
}

func (e *Editor) redo() {
	label, ok := e.hist.Redo(e.doc)
	if !ok {
		e.statusToast = "Nothing to redo"
		return
	}
	e.clampSelectedSpan()
	e.statusToast = "Redo: " + label
}

// Save writes the document atomically to OutPath if set, otherwise SrcPath.
func (e *Editor) Save() error {
	dst := e.opts.OutPath
	if dst == "" {
		dst = e.opts.SrcPath
	}
	if e.idx != nil && e.idx.Truncated() && e.opts.OutPath == "" {
		return fmt.Errorf("recording has a torn tail; pass -o <out.shot> to avoid overwriting")
	}
	if err := Save(e.opts.SrcPath, dst, e.doc); err != nil {
		return err
	}
	if e.idx != nil && sameFile(dst, e.opts.SrcPath) {
		if fi, err := os.Stat(dst); err == nil {
			e.idx.FileSize = fi.Size()
		}
	}
	return nil
}

func (e *Editor) saveAndToast() {
	dst := e.opts.OutPath
	if dst == "" {
		dst = e.opts.SrcPath
	}
	if err := e.Save(); err != nil {
		e.statusToast = fmt.Sprintf("Save failed: %v", err)
		return
	}
	e.statusToast = fmt.Sprintf("Saved %s (%d spans, %s kept)", filepath.Base(dst), len(e.doc.Spans), formatShortDuration(e.doc.KeptDuration()))
}

func (e *Editor) requestQuit() {
	if e.doc.Dirty() {
		e.quitPrompt = true
		return
	}
	e.quit = true
}

func (e *Editor) toggleSpansFocus() {
	if e.layout.Mode == LayoutCompact {
		e.drawerOpen = !e.drawerOpen
		e.focusSpans = e.drawerOpen
		e.layout = ComputeLayout(e.layout.Cols, e.layout.Rows, e.drawerOpen)
		if !e.drawerOpen {
			e.kittyDirty = true
		}
		return
	}
	e.focusSpans = !e.focusSpans
}

func (e *Editor) zoomAt(factor float64, anchor time.Duration) {
	dur := e.doc.Duration
	if dur <= 0 || factor <= 0 {
		return
	}
	newZoom := math.Max(minZoom, math.Min(maxZoom, e.zoom*factor))
	if newZoom <= minZoom {
		e.resetZoom()
		return
	}
	oldStart, oldEnd := normalizeViewWindow(dur, e.viewStart, e.viewEnd)
	oldWin := oldEnd - oldStart
	frac := 0.5
	if oldWin > 0 {
		frac = float64(clampDuration(anchor, oldStart, oldEnd)-oldStart) / float64(oldWin)
	}
	newWin := time.Duration(float64(dur) / newZoom)
	if newWin <= 0 {
		newWin = time.Millisecond
	}
	start := anchor - time.Duration(float64(newWin)*frac)
	if start < 0 {
		start = 0
	}
	end := start + newWin
	if end > dur {
		end = dur
		start = max(0, end-newWin)
	}
	e.zoom = newZoom
	e.viewStart = start
	e.viewEnd = end
}

func (e *Editor) resetZoom() {
	e.zoom = 1.0
	e.viewStart = 0
	e.viewEnd = e.doc.Duration
}

func (e *Editor) panTimeline(fraction float64) {
	dur := e.doc.Duration
	if dur <= 0 || e.zoom <= minZoom {
		return
	}
	start, end := normalizeViewWindow(dur, e.viewStart, e.viewEnd)
	win := end - start
	shift := time.Duration(float64(win) * fraction)
	start += shift
	if start < 0 {
		start = 0
	}
	end = start + win
	if end > dur {
		end = dur
		start = max(0, end-win)
	}
	e.viewStart = start
	e.viewEnd = end
}

func (e *Editor) setPlayhead(t time.Duration, dragging bool) {
	e.playhead = clampDuration(t, 0, e.doc.Duration)
	if e.markActive {
		e.sel = Selection{HasSel: true, SelStart: e.sel.SelStart, SelEnd: e.playhead}
	}
	if e.zoom > minZoom && e.doc.Duration > 0 {
		start, end := normalizeViewWindow(e.doc.Duration, e.viewStart, e.viewEnd)
		win := end - start
		if e.playhead < start {
			e.viewStart = e.playhead
			e.viewEnd = min(e.doc.Duration, e.viewStart+win)
		} else if e.playhead > end {
			e.viewEnd = e.playhead
			e.viewStart = max(0, e.viewEnd-win)
		}
	}
	if dragging {
		e.requestDragRender()
	} else {
		e.requestRender(false)
	}
}

func (e *Editor) requestDragRender() {
	if !e.usesRasterWorker() || e.worker == nil {
		return
	}
	if e.now().Sub(e.lastRenderAt) >= dragRenderInterval {
		e.pendingDragRender = false
		e.requestRender(true)
		return
	}
	e.pendingDragRender = true
}

func (e *Editor) requestRender(force bool) {
	if !e.usesRasterWorker() || e.worker == nil || e.idx == nil {
		return
	}
	if e.overlayCoversViewport() || e.layout.Mode == LayoutTooSmall {
		return
	}
	frame, ok := e.idx.FrameAt(e.playhead)
	if !ok {
		return
	}
	if !force && e.hasRenderedSnap && frame.At == e.renderedSnapAt {
		return
	}
	e.lastSeq++
	e.renderedSnapAt = frame.At
	e.hasRenderedSnap = true
	e.lastRenderAt = e.now()
	e.worker.Submit(RenderRequest{
		Seq:  e.lastSeq,
		At:   frame.At,
		Snap: frame.Snap,
	})
}

func (e *Editor) snapTime(t time.Duration) time.Duration {
	// Snap magnetically to nearby scene/span boundaries within 1 cell.
	if e.layout.Track.W > 0 {
		start, end := normalizeViewWindow(e.doc.Duration, e.viewStart, e.viewEnd)
		cellDur := (end - start) / time.Duration(e.layout.Track.W)
		if cellDur > 0 {
			for _, p := range e.boundaries() {
				if diff := t - p; diff >= -cellDur && diff <= cellDur {
					return p
				}
			}
		}
	}
	if snapGridStep > 0 {
		rounded := ((t + snapGridStep/2) / snapGridStep) * snapGridStep
		return clampDuration(rounded, 0, e.doc.Duration)
	}
	return clampDuration(t, 0, e.doc.Duration)
}

func (e *Editor) frameDuration() time.Duration {
	if e.fps <= 0 {
		return time.Second / defaultEditorFPS
	}
	return time.Second / time.Duration(e.fps)
}

func (e *Editor) overlayCoversViewport() bool {
	return e.helpOpen || e.infoOpen || e.layout.DrawerOpen
}

func (e *Editor) clampSelectedSpan() {
	if len(e.doc.Spans) == 0 {
		e.selectedSpan = -1
		return
	}
	if e.selectedSpan < 0 {
		e.selectedSpan = 0
		return
	}
	if e.selectedSpan >= len(e.doc.Spans) {
		e.selectedSpan = len(e.doc.Spans) - 1
	}
}

func (e *Editor) hitTest(x, y int) (HitRegion, bool) {
	return HitMap{Regions: e.hitRegions}.HitTest(x, y)
}

func resolveEditorTheme(name string) (theme.Theme, error) {
	if name == "" {
		return theme.Default(), nil
	}
	if th, ok := theme.Lookup(name); ok {
		return th, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return theme.Theme{}, fmt.Errorf("unknown theme %q: %w", name, err)
	}
	defer f.Close()
	return theme.Load(f)
}

func defaultSizeFunc(out io.Writer) func() (int, int, CellPixels, error) {
	return func() (int, int, CellPixels, error) {
		if f, ok := out.(*os.File); ok {
			if cols, rows, cell, ok := queryWinsizePixels(f); ok {
				return cols, rows, cell, nil
			}
			if cols, rows, err := tty.Size(f); err == nil && cols > 0 && rows > 0 {
				return cols, rows, CellPixels{W: defaultCellPxW, H: defaultCellPxH}, nil
			}
		}
		return 120, 36, CellPixels{W: defaultCellPxW, H: defaultCellPxH}, nil
	}
}

// Run opens opts.SrcPath, enters terminal raw mode/alt-screen/SGR 1006 mouse
// tracking, runs the interactive editor event loop until quit or ctx
// cancellation, and always restores terminal state on exit or panic.
//
// Callers supplying a blocking non-tty io.Reader must close in after Run
// returns if they want the input reader goroutine to exit promptly.
func Run(ctx context.Context, in io.Reader, out io.Writer, sizeFunc func() (cols, rows int, cell CellPixels, err error), opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if opts.FPS <= 0 {
		opts.FPS = defaultEditorFPS
	}
	if sizeFunc == nil {
		sizeFunc = defaultSizeFunc(out)
	}

	idx, err := LoadIndex(opts.SrcPath, opts.FPS)
	if err != nil {
		return err
	}

	th, err := resolveEditorTheme(opts.ThemeName)
	if err != nil {
		return err
	}

	editor := NewEditor(idx, opts)

	var inFile *os.File
	if f, ok := in.(*os.File); ok && tty.IsTerminal(f) {
		inFile = f
		restore, err := tty.MakeRaw(f)
		if err != nil {
			return fmt.Errorf("edit: enter raw mode: %w", err)
		}
		defer func() { _ = restore() }()
	}

	// Enable alt screen, hide cursor, and SGR 1006 mouse tracking; restore in
	// strict reverse order inside defer (safe even on panic).
	_, _ = io.WriteString(out, enterAltScreen+hideCursor+enableMouse)
	defer func() {
		if editor.graphicsMode == GraphicsKitty && editor.kitty != nil {
			_, _ = io.WriteString(out, editor.kitty.ClearAll())
		}
		_, _ = io.WriteString(out, disableMouse+showCursor+leaveAltScreen)
	}()

	// Single reader goroutine shared by optional capability probe and input loop.
	// Closing rawCh on exit guarantees buffered bytes read alongside io.EOF are
	// delivered before the loop observes closure. A blocking non-tty reader will
	// stay parked in in.Read until the caller closes in.
	rawCh := make(chan []byte, 16)
	go func() {
		defer close(rawCh)
		buf := make([]byte, 4096)
		for {
			n, rerr := in.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				select {
				case rawCh <- chunk:
				case <-runCtx.Done():
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	dec := NewInputDecoder(DefaultEscTimeout)

	// Resolve graphics mode once after entering raw mode.
	likelyKitty, inTmux := EnvHintsKitty(os.Getenv)
	fallback := resolveAutoFallback(os.Getenv)
	resolved := opts.Graphics
	if resolved == GraphicsAuto {
		if inFile != nil && (likelyKitty || inTmux) {
			if _, err := io.WriteString(out, ProbeSequence(inTmux)); err == nil {
				supported, leftover := awaitProbeResponse(runCtx, rawCh, probeTimeout)
				if supported {
					resolved = GraphicsKitty
				} else {
					resolved = fallback
					if inTmux {
						editor.statusToast = "Kitty blocked by tmux (set -g allow-passthrough on)"
					}
				}
				if len(leftover) > 0 {
					for _, ev := range dec.Feed(leftover) {
						dispatchEvent(editor, ev)
					}
				}
			} else {
				resolved = fallback
			}
		} else {
			resolved = fallback
		}
	}
	editor.SetGraphicsMode(resolved, inTmux)

	// Build raster render worker when Kitty or half-block graphics mode is active.
	var workerResults <-chan RenderResult
	if resolved == GraphicsKitty || resolved == GraphicsHalfBlock {
		fonts, err := fontchain.New(fontchain.Options{System: true})
		if err == nil {
			renderer, rerr := raster.New(fonts, raster.Options{Theme: th, Scale: 1})
			if rerr == nil {
				worker := NewRenderWorker(RasterRenderFunc(renderer))
				defer worker.Close()
				editor.SetRenderWorker(worker)
				workerResults = worker.Results()
			} else {
				editor.SetGraphicsMode(GraphicsText, inTmux)
				editor.statusToast = fmt.Sprintf("Raster init failed (text fallback): %v", rerr)
			}
		} else {
			editor.SetGraphicsMode(GraphicsText, inTmux)
			editor.statusToast = fmt.Sprintf("Font init failed (text fallback): %v", err)
		}
	}

	cols, rows, cell, err := sizeFunc()
	if err != nil || cols <= 0 || rows <= 0 {
		cols, rows, cell = 120, 36, CellPixels{W: defaultCellPxW, H: defaultCellPxH}
	}
	editor.Resize(cols, rows, cell)

	resizeCh := make(chan os.Signal, 1)
	stopResize := notifyResize(resizeCh)
	defer stopResize()

	tickRate := min(opts.FPS, 30)
	if tickRate <= 0 {
		tickRate = 30
	}
	tickInterval := time.Second / time.Duration(tickRate)
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	var escTimer *time.Timer
	var escCh <-chan time.Time
	stopEscTimer := func() {
		if escTimer != nil {
			if !escTimer.Stop() {
				select {
				case <-escTimer.C:
				default:
				}
			}
			escCh = nil
		}
	}
	defer stopEscTimer()
	resetEscTimer := func() {
		stopEscTimer()
		if escTimer == nil {
			escTimer = time.NewTimer(dec.EscTimeout())
		} else {
			escTimer.Reset(dec.EscTimeout())
		}
		escCh = escTimer.C
	}

	draw := func() error {
		frame := editor.Render()
		_, werr := io.WriteString(out, frame)
		return werr
	}

	if err := draw(); err != nil {
		return err
	}

	for !editor.QuitRequested() {
		select {
		case <-runCtx.Done():
			return nil
		case chunk, ok := <-rawCh:
			if !ok {
				return nil
			}
			for _, ev := range dec.Feed(chunk) {
				dispatchEvent(editor, ev)
			}
			if dec.HasPending() {
				resetEscTimer()
			} else {
				stopEscTimer()
			}
			if editor.QuitRequested() {
				return nil
			}
			if err := draw(); err != nil {
				return err
			}
		case <-escCh:
			escCh = nil
			for _, ev := range dec.Flush() {
				dispatchEvent(editor, ev)
			}
			if editor.QuitRequested() {
				return nil
			}
			if err := draw(); err != nil {
				return err
			}
		case <-resizeCh:
			if c, r, cp, serr := sizeFunc(); serr == nil && c > 0 && r > 0 {
				editor.Resize(c, r, cp)
				if err := draw(); err != nil {
					return err
				}
			}
		case res := <-workerResults:
			editor.HandleRenderResult(res)
			if err := draw(); err != nil {
				return err
			}
		case <-ticker.C:
			wasPlaying := editor.playing
			wasPending := editor.pendingDragRender
			editor.Tick(tickInterval)
			if wasPlaying || wasPending {
				if err := draw(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func dispatchEvent(editor *Editor, ev InputEvent) {
	if ev.Kind == InputMouse {
		editor.HandleMouse(ev.Mouse)
		return
	}
	editor.HandleKey(ev)
}

func awaitProbeResponse(ctx context.Context, rawCh <-chan []byte, timeout time.Duration) (supported bool, leftover []byte) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var buf []byte
	for {
		select {
		case <-ctx.Done():
			return ParseProbeResponse(buf), nil
		case <-timer.C:
			return ParseProbeResponse(buf), nil
		case chunk, ok := <-rawCh:
			if !ok {
				return ParseProbeResponse(buf), nil
			}
			buf = append(buf, chunk...)
			if idx := bytes.Index(buf, []byte("\x1b[?")); idx >= 0 {
				if end := bytes.IndexByte(buf[idx:], 'c'); end >= 0 {
					endIdx := idx + end + 1
					return ParseProbeResponse(buf[:endIdx]), buf[endIdx:]
				}
			}
			if ParseProbeResponse(buf) && bytes.Index(buf, []byte("\x1b\\")) >= 0 {
				// Wait briefly for DA1 sentinel so it doesn't linger in stdin.
				continue
			}
		}
	}
}

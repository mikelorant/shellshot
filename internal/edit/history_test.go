package edit

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

func TestHistoryUndoRedoTrimAndSpans(t *testing.T) {
	t.Parallel()
	d := NewDoc(10*time.Second, nil, Trim{}, []spans.Span{
		{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 5 * time.Second},
	})
	h := NewHistory(0)

	if d.Dirty() {
		t.Fatal("fresh doc should not be dirty")
	}
	if _, ok := h.Undo(d); ok {
		t.Fatal("empty history Undo should return false")
	}
	if _, ok := h.Redo(d); ok {
		t.Fatal("empty history Redo should return false")
	}

	s0 := d.Snapshot()

	// Edit 1: trim in.
	before := d.Snapshot()
	d.SetTrimIn(2 * time.Second)
	if !h.Commit(d, "trim in", before) {
		t.Fatal("expected Commit to return true for trim in")
	}
	s1 := d.Snapshot()
	if !d.Dirty() {
		t.Fatal("doc should be dirty after trim in")
	}

	// Edit 2: hide range (and mutate caller's before slice to ensure history clones).
	before2 := d.Snapshot()
	if err := d.HideRange(3*time.Second, 6*time.Second); err != nil {
		t.Fatalf("HideRange: %v", err)
	}
	if !h.Commit(d, "hide", before2) {
		t.Fatal("expected Commit to return true for hide")
	}
	before2.Spans[0].Name = "mutated"
	s2 := d.Snapshot()

	// Undo edit 2 -> back to s1, still dirty.
	label, ok := h.Undo(d)
	if !ok || label != "hide" {
		t.Fatalf("Undo = (%q, %v), want (\"hide\", true)", label, ok)
	}
	if !d.Snapshot().Equal(s1) || !d.Dirty() {
		t.Fatalf("after undo hide: state=%+v dirty=%v", d.Snapshot(), d.Dirty())
	}

	// Undo edit 1 -> back to s0, clean again.
	label, ok = h.Undo(d)
	if !ok || label != "trim in" {
		t.Fatalf("Undo = (%q, %v), want (\"trim in\", true)", label, ok)
	}
	if !d.Snapshot().Equal(s0) {
		t.Fatalf("after undo trim: state=%+v want=%+v", d.Snapshot(), s0)
	}
	if d.Dirty() {
		t.Fatal("undoing back to SavedRev should clear Dirty()")
	}

	// Redo both -> back to s2, dirty.
	if label, ok = h.Redo(d); !ok || label != "trim in" || !d.Snapshot().Equal(s1) || !d.Dirty() {
		t.Fatalf("first Redo failed: label=%q ok=%v dirty=%v", label, ok, d.Dirty())
	}
	if label, ok = h.Redo(d); !ok || label != "hide" || !d.Snapshot().Equal(s2) || !d.Dirty() {
		t.Fatalf("second Redo failed: label=%q ok=%v dirty=%v", label, ok, d.Dirty())
	}
}

func TestHistoryCoalescedDragAndNoopCommit(t *testing.T) {
	t.Parallel()
	d := NewDoc(10*time.Second, nil, Trim{}, nil)
	h := NewHistory(DefaultMaxHistory)

	// Continuous drag ending at a new position commits exactly one undo entry.
	before := d.Snapshot()
	for _, step := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second} {
		d.SetTrimIn(step)
	}
	if !h.Commit(d, "drag trim in", before) {
		t.Fatal("expected Commit true")
	}
	if h.UndoLen() != 1 {
		t.Fatalf("UndoLen = %d, want 1", h.UndoLen())
	}

	// Drag that returns to start is a no-op and does not push or mark dirty.
	d.MarkSaved()
	beforeNoop := d.Snapshot()
	d.SetTrimIn(5 * time.Second)
	d.SetTrimIn(3 * time.Second)
	if h.Commit(d, "noop drag", beforeNoop) {
		t.Fatal("expected no-op Commit to return false")
	}
	if h.UndoLen() != 1 || d.Dirty() {
		t.Fatalf("after noop: UndoLen=%d Dirty=%v", h.UndoLen(), d.Dirty())
	}
}

func TestHistoryDivergeAfterSaveStaysDirty(t *testing.T) {
	t.Parallel()
	d := NewDoc(10*time.Second, nil, Trim{}, nil)
	h := NewHistory(DefaultMaxHistory)

	// Edit A -> Save.
	b0 := d.Snapshot()
	d.SetTrimIn(2 * time.Second)
	h.Commit(d, "edit A", b0)
	d.MarkSaved()
	if d.Dirty() {
		t.Fatal("expected clean after MarkSaved")
	}

	// Undo back to initial state (dirty because SavedRev is Edit A).
	h.Undo(d)
	if !d.Dirty() {
		t.Fatal("expected dirty after undoing saved edit")
	}

	// Diverge with Edit B: must NOT collide with SavedRev.
	b1 := d.Snapshot()
	d.SetTrimOut(7 * time.Second)
	h.Commit(d, "edit B", b1)
	if !d.Dirty() {
		t.Fatal("diverged edit after save must remain dirty")
	}
	if h.CanRedo() {
		t.Fatal("new commit should clear redo stack")
	}
}

func TestHistoryBoundedToMax100(t *testing.T) {
	t.Parallel()
	d := NewDoc(200*time.Second, nil, Trim{}, nil)
	h := NewHistory(0) // DefaultMaxHistory == 100

	for i := 1; i <= 125; i++ {
		before := d.Snapshot()
		d.SetTrimIn(time.Duration(i) * time.Second)
		if !h.Commit(d, fmt.Sprintf("trim %d", i), before) {
			t.Fatalf("commit %d returned false", i)
		}
	}
	if h.UndoLen() != DefaultMaxHistory {
		t.Fatalf("UndoLen = %d, want %d", h.UndoLen(), DefaultMaxHistory)
	}

	// Undo all 100 retained entries; should land at trim=25s, not 0s.
	var labels []string
	for h.CanUndo() {
		l, ok := h.Undo(d)
		if !ok {
			t.Fatal("CanUndo true but Undo returned false")
		}
		labels = append(labels, l)
	}
	if len(labels) != DefaultMaxHistory {
		t.Fatalf("undid %d entries, want %d", len(labels), DefaultMaxHistory)
	}
	if d.Trim.In != 25*time.Second {
		t.Fatalf("oldest retained Trim.In = %v, want 25s", d.Trim.In)
	}
	if !d.Dirty() {
		t.Fatal("should remain dirty because SavedRev (0) fell off the bounded stack")
	}
	if !slices.Equal(labels[:2], []string{"trim 125", "trim 124"}) {
		t.Fatalf("unexpected undo order: %v", labels[:2])
	}
}

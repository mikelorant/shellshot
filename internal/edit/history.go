package edit

import "slices"

// DefaultMaxHistory is the default maximum number of entries retained in the
// undo stack.
const DefaultMaxHistory = 100

// Entry records one committed edit step snapshotting both Trim and Spans along
// with its before/after document revision numbers.
type Entry struct {
	Label     string
	Before    State
	After     State
	BeforeRev int
	AfterRev  int
}

// History is a bounded undo/redo stack for Doc edits. It allocates
// monotonically increasing revision numbers so that diverging after a save
// cannot accidentally match Doc.SavedRev.
type History struct {
	maxEntries int
	nextRev    int
	undo       []Entry
	redo       []Entry
}

// NewHistory returns a History bounded to maxEntries undo entries. Values
// <= 0 select DefaultMaxHistory.
func NewHistory(maxEntries int) *History {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxHistory
	}
	return &History{
		maxEntries: maxEntries,
		nextRev:    1,
	}
}

// CanUndo reports whether at least one edit can be undone.
func (h *History) CanUndo() bool { return len(h.undo) > 0 }

// CanRedo reports whether at least one undone edit can be redone.
func (h *History) CanRedo() bool { return len(h.redo) > 0 }

// UndoLen returns the number of entries currently on the undo stack.
func (h *History) UndoLen() int { return len(h.undo) }

// RedoLen returns the number of entries currently on the redo stack.
func (h *History) RedoLen() int { return len(h.redo) }

// Clear drops all undo and redo entries without changing doc or nextRev.
func (h *History) Clear() {
	h.undo = nil
	h.redo = nil
}

// Commit records the transition from before (captured via doc.Snapshot before
// a single edit or continuous drag gesture) to doc's current state as one undo
// entry. It returns false without modifying history or doc.Rev when before and
// the current state are equal.
func (h *History) Commit(doc *Doc, label string, before State) bool {
	after := doc.Snapshot()
	if before.Equal(after) {
		return false
	}
	if h.nextRev <= doc.Rev {
		h.nextRev = doc.Rev + 1
	}
	afterRev := h.nextRev
	h.nextRev++

	entry := Entry{
		Label:     label,
		Before:    cloneState(before),
		After:     cloneState(after),
		BeforeRev: doc.Rev,
		AfterRev:  afterRev,
	}
	h.undo = append(h.undo, entry)
	if len(h.undo) > h.maxEntries {
		// Shift left in place so backing array stays bounded.
		drop := len(h.undo) - h.maxEntries
		copy(h.undo, h.undo[drop:])
		clear(h.undo[len(h.undo)-drop:])
		h.undo = h.undo[:h.maxEntries]
	}
	h.redo = nil
	doc.Rev = afterRev
	return true
}

// Undo restores doc to the state before the latest committed edit.
func (h *History) Undo(doc *Doc) (string, bool) {
	if len(h.undo) == 0 {
		return "", false
	}
	i := len(h.undo) - 1
	entry := h.undo[i]
	h.undo[i] = Entry{}
	h.undo = h.undo[:i]
	h.redo = append(h.redo, entry)
	doc.Restore(entry.Before)
	doc.Rev = entry.BeforeRev
	return entry.Label, true
}

// Redo re-applies the most recently undone edit to doc.
func (h *History) Redo(doc *Doc) (string, bool) {
	if len(h.redo) == 0 {
		return "", false
	}
	i := len(h.redo) - 1
	entry := h.redo[i]
	h.redo[i] = Entry{}
	h.redo = h.redo[:i]
	h.undo = append(h.undo, entry)
	doc.Restore(entry.After)
	doc.Rev = entry.AfterRev
	return entry.Label, true
}

func cloneState(s State) State {
	return State{
		Trim:  s.Trim,
		Spans: slices.Clone(s.Spans),
	}
}

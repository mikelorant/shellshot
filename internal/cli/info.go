package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

// newInfoCmd builds "shellshot info", which prints the header and statistics
// of a recording.
func newInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "info FILE",
		Short: "Show the header and statistics of a recording",
		Long: `Show the header and statistics of a recording.

The file is scanned event by event but never replayed through a terminal, so
this is fast even for large recordings.

Recordings made from scripts also list their scenes (id, name, start, length,
export hints; "(open)" for a scene that was never closed) and a summary of
their hidden spans (named hidden spans are listed with their start and length).

The status line is one of:
  complete      the recording ends at a chunk boundary after the exit event
  interrupted   no exit event: the recorder was killed or crashed; everything
                up to its last flushed block is intact
  truncated (N bytes valid)
                the file has a torn tail after its last valid chunk
  damaged: ...  the file is corrupt (exit status 1)`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInfo(cmd, args[0])
		},
	}
}

// recordingStats are the counts gathered by scanning a recording's events.
type recordingStats struct {
	events       [5]uint64 // indexed by event.Kind for the five defined kinds
	otherEvents  uint64    // ancillary kinds
	outBytes     uint64
	payloadBytes uint64 // data bytes of all events
	last         time.Duration
}

func (s *recordingStats) total() uint64 {
	n := s.otherEvents
	for _, c := range s.events {
		n += c
	}
	return n
}

// The status values of a recording that is not damaged or truncated.
const (
	// statusComplete: the file ends at a chunk boundary after an EXIT event.
	statusComplete = "complete"
	// statusInterrupted: the file ends at a chunk boundary but has no EXIT
	// event, so the recorder was killed or crashed.
	statusInterrupted = "interrupted"
)

// runInfo prints the report for the recording at path. A torn tail or a
// missing EXIT event is reported as the status, not as an error; a corrupt
// file is reported in the status and then fails the command.
//
// An EXIT event anywhere counts: the recorder can log a keystroke after the
// child's exit, so EXIT is not always the last event.
func runInfo(cmd *cobra.Command, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("info: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("info: %w", err)
	}
	r, err := bin.OpenAt(f, fi.Size(), bin.ReaderOptions{})
	if err != nil {
		return fmt.Errorf("info: %w", openError(path, err))
	}

	var st recordingStats
	var scanErr error
	tally := func() (bin.Event, error) {
		ev, err := r.Next()
		if err != nil {
			if err != io.EOF {
				scanErr = err
			}
			return ev, err
		}
		st.last = ev.At
		st.payloadBytes += uint64(len(ev.Data))
		if int(ev.Kind) < len(st.events) {
			st.events[ev.Kind]++
		} else {
			st.otherEvents++
		}
		if ev.Kind == event.KindOut {
			st.outBytes += uint64(len(ev.Data))
		}
		return ev, nil
	}
	found, spanErr := spans.Scan(tallySource(tally))
	if errors.Is(spanErr, event.ErrMalformedSpan) {
		// A bad SPAN payload ends the span list but not the statistics: keep
		// counting events and report the spans found so far.
		for {
			if _, err := tally(); err != nil {
				break
			}
		}
	}

	status := statusComplete
	switch {
	case errors.Is(scanErr, bin.ErrTruncated):
		status = fmt.Sprintf("truncated (%d bytes valid)", r.ValidBytes())
		scanErr = nil
	case scanErr != nil:
		status = fmt.Sprintf("damaged: %v", scanErr)
	case st.events[event.KindExit] == 0:
		status = statusInterrupted
	}
	writeInfo(cmd.OutOrStdout(), path, r, st, found, fi.Size(), status)
	if scanErr != nil {
		return fmt.Errorf("info: %s: %w", path, scanErr)
	}
	return nil
}

// writeInfo prints the report. The layout is fixed: one "label  value" line
// per fact, labels padded to a common width.
func writeInfo(w io.Writer, path string, r *bin.Reader, st recordingStats, found []spans.Span, fileBytes int64, status string) {
	h := r.Head()
	line := func(label string, format string, args ...any) {
		fmt.Fprintf(w, "%-14s%s\n", label, fmt.Sprintf(format, args...))
	}

	line("file", "%s", path)
	line("size", "%dx%d", h.Cols, h.Rows)
	line("started", "%s", startedText(h))
	line("duration", "%s", st.last)
	if trimIn, trimOut := head.ParseTrimMeta(r.Meta()); trimIn > 0 || trimOut > 0 {
		if tt := trimText(trimIn, trimOut, st.last); tt != "" {
			line("trim", "%s", tt)
		}
	}
	line("recorder", "%s", orDash(h.Recorder))
	line("engine", "%s", engineText(h.Engine))
	line("command", "%s", orDash(strings.Join(h.Argv, " ")))
	if h.Flags&head.FlagInputRecorded != 0 {
		line("input", "recorded")
	} else {
		line("input", "not recorded")
	}
	line("blocks", "%d", r.Blocks())
	line("events", "%d", st.total())
	line("  OUT", "%d", st.events[event.KindOut])
	line("  IN", "%d", st.events[event.KindIn])
	line("  RESIZE", "%d", st.events[event.KindResize])
	line("  MARK", "%d", st.events[event.KindMark])
	line("  EXIT", "%d", st.events[event.KindExit])
	line("  other", "%d", st.otherEvents)
	writeSpans(w, found)
	line("out bytes", "%d", st.outBytes)
	line("payload bytes", "%d", st.payloadBytes)
	line("file bytes", "%d", fileBytes)
	if st.payloadBytes > 0 {
		line("file/payload", "%.2f", float64(fileBytes)/float64(st.payloadBytes))
	} else {
		line("file/payload", "-")
	}
	line("status", "%s", status)
}

// tallySource adapts a function to spans.Source.
type tallySource func() (bin.Event, error)

func (f tallySource) Next() (bin.Event, error) { return f() }

// writeSpans prints the scenes and hidden spans of a recording; it prints
// nothing when there are none.
//
//	scenes        2
//	  1 install    0:02.3 +15.6s  speed 8x idle 2s hold 1s
//	hidden        2 spans, 4.4s
//	  3 setup  0:01.0 +2.0s
//
// Only named hidden spans get a line of their own.
func writeSpans(w io.Writer, found []spans.Span) {
	var scenes []spans.Span
	var hiddenN int
	var named []spans.Span
	var hiddenTotal time.Duration
	for _, s := range found {
		switch s.Type {
		case event.SpanScene:
			scenes = append(scenes, s)
		case event.SpanHidden:
			hiddenN++
			hiddenTotal += s.Duration()
			if s.Name != "" {
				named = append(named, s)
			}
		}
	}
	if len(scenes) > 0 {
		fmt.Fprintf(w, "%-14s%d\n", "scenes", len(scenes))
		for _, s := range scenes {
			text := fmt.Sprintf("  %d %s  %s +%s", s.ID, orDash(s.Name), clockText(s.Start), secondsText(s.Duration()))
			if h := hintsText(s.Hints); h != "" {
				text += "  " + h
			}
			fmt.Fprintln(w, spanLine(s, text))
		}
	}
	if hiddenN > 0 {
		noun := "spans"
		if hiddenN == 1 {
			noun = "span"
		}
		fmt.Fprintf(w, "%-14s%d %s, %s\n", "hidden", hiddenN, noun, secondsText(hiddenTotal))
		for _, s := range named {
			fmt.Fprintln(w, spanLine(s, fmt.Sprintf("  %d %s  %s +%s", s.ID, s.Name, clockText(s.Start), secondsText(s.Duration()))))
		}
	}
}

// spanLine marks text, the listing of s, as open when s has no end event.
func spanLine(s spans.Span, text string) string {
	if s.Open {
		text += "  (open)"
	}
	return text
}

// clockText formats d as m:ss.t.
func clockText(d time.Duration) string {
	d = d.Round(100 * time.Millisecond)
	return fmt.Sprintf("%d:%04.1f", int(d/time.Minute), (d % time.Minute).Seconds())
}

// secondsText formats d as seconds with one decimal.
func secondsText(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

func trimText(in, out, dur time.Duration) string {
	if (in == 0 && out == 0) || dur <= 0 {
		return ""
	}
	effIn := min(max(in, 0), dur)
	effOut := dur
	if out > 0 && out < dur {
		effOut = out
	}
	if effIn == dur && effIn > 0 && (out == 0 || out > effIn) {
		return fmt.Sprintf("%s .. %s (kept %s)", secondsText(effIn), secondsText(effOut), secondsText(0))
	}
	if effIn >= effOut || (effIn == 0 && effOut == dur) {
		return ""
	}
	return fmt.Sprintf("%s .. %s (kept %s)", secondsText(effIn), secondsText(effOut), secondsText(effOut-effIn))
}

func hintsText(h event.SpanHints) string {
	var parts []string
	if h.Speed != 0 {
		parts = append(parts, "speed "+strconv.FormatFloat(float64(h.Speed)/1000, 'f', -1, 64)+"x")
	}
	if h.Idle != 0 {
		parts = append(parts, "idle "+h.Idle.String())
	}
	if h.Hold != 0 {
		parts = append(parts, "hold "+h.Hold.String())
	}
	return strings.Join(parts, " ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// startedText formats the recording start in the recorder's time zone.
func startedText(h head.Head) string {
	if h.StartedUnixNS == 0 && h.TZOffsetS == 0 {
		return "-"
	}
	zone := time.FixedZone("", int(h.TZOffsetS))
	return time.Unix(0, h.StartedUnixNS).In(zone).Format(time.RFC3339)
}

func engineText(e head.Engine) string {
	return orDash(strings.TrimSpace(e.Name + " " + e.Commit))
}

package cvt_test

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/vt"
	"github.com/mikelorant/shellshot/internal/vt/cvt"
)

// withTimeout fails the test if f does not return in time: a reply pipe that
// nobody reads blocks Write forever.
func withTimeout(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("blocked: replies are not being read")
	}
}

func TestPlainTerminalNeverBlocksOnQueries(t *testing.T) {
	term := newTerminal(t, 20, 4)
	withTimeout(t, func() {
		write(t, term, strings.Repeat("\x1b[6n\x1b[c\x1b]11;?\x1b\\", 500))
		write(t, term, "ok")
	})
	wantLines(t, snap(t, term), 4, "ok")
}

func TestAnsweringRepliesArriveBeforeWriteReturns(t *testing.T) {
	var mu sync.Mutex
	var got bytes.Buffer
	term, err := cvt.NewAnswering(func(p []byte) {
		mu.Lock()
		got.Write(p)
		mu.Unlock()
	})(40, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	withTimeout(t, func() {
		for i := 1; i <= 200; i++ {
			row := i%10 + 1
			write(t, term, fmt.Sprintf("\x1b[%d;%dH\x1b[6n", row, i%40+1))
			mu.Lock()
			want := fmt.Sprintf("\x1b[%d;%dR", row, i%40+1)
			if got.String() != want {
				mu.Unlock()
				t.Errorf("after write %d replies = %q, want %q", i, got.String(), want)
				return
			}
			got.Reset()
			mu.Unlock()
		}
	})
}

func TestAnsweringKeepsReplyOrderWithinOneWrite(t *testing.T) {
	var got bytes.Buffer
	term, err := cvt.NewAnswering(func(p []byte) { got.Write(p) })(40, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	write(t, term, "\x1b[2;3H\x1b[6n\x1b[5;7H\x1b[6n\x1b[9;1H\x1b[6n")
	if want := "\x1b[2;3R\x1b[5;7R\x1b[9;1R"; got.String() != want {
		t.Errorf("replies = %q, want %q", got.String(), want)
	}
}

func TestAnsweringRepliesNeedNoReadingByCaller(t *testing.T) {
	var n int
	var factory vt.Factory = cvt.NewAnswering(func(p []byte) { n += len(p) })
	term, err := factory(20, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	withTimeout(t, func() { write(t, term, strings.Repeat("\x1b[c", 1000)) })
	if want := 1000 * len("\x1b[?62;1;4;22;28c"); n != want {
		t.Errorf("reply bytes = %d, want %d", n, want)
	}
}

func TestAnsweringResizeThenQuery(t *testing.T) {
	var got bytes.Buffer
	term, err := cvt.NewAnswering(func(p []byte) { got.Write(p) })(20, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	if err := term.Resize(10, 3); err != nil {
		t.Fatal(err)
	}
	write(t, term, "\x1b[3;10H\x1b[6n")
	if want := "\x1b[3;10R"; got.String() != want {
		t.Errorf("replies = %q, want %q", got.String(), want)
	}
}

func TestCloseWhileAnsweringReturns(t *testing.T) {
	term, err := cvt.NewAnswering(func([]byte) {})(20, 4)
	if err != nil {
		t.Fatal(err)
	}
	write(t, term, "\x1b[6n")
	withTimeout(t, func() {
		if err := term.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}

package edit

import (
	"context"
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/snapshot"
)

func testSnap(label string) snapshot.Snapshot {
	return snapshot.Snapshot{Cols: 10, Rows: 1, Lines: []string{label}}
}

func waitResult(t *testing.T, ch <-chan RenderResult) RenderResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for render result")
		return RenderResult{}
	}
}

func TestRenderWorkerCoalescesRapidSubmitsAndCancelsStale(t *testing.T) {
	t.Parallel()

	started1 := make(chan struct{})
	cancelled1 := make(chan struct{})
	release1 := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(release1) }) }
	var calls atomic.Int32

	w := NewRenderWorker(func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		n := calls.Add(1)
		if snap.Text() == "seq1" {
			close(started1)
			<-ctx.Done()
			close(cancelled1)
			// Keep seq1 in flight until the full burst submit finishes so the
			// worker cannot wake up and execute an intermediate request early.
			<-release1
			return nil, ctx.Err()
		}
		if n < 2 {
			t.Errorf("unexpected call count %d for %q", n, snap.Text())
		}
		return image.NewRGBA(image.Rect(0, 0, len(snap.Text()), 1)), nil
	})
	defer w.Close()
	defer release()

	// Start seq1 and wait until it is actively in flight.
	w.Submit(RenderRequest{Seq: 1, At: 1 * time.Second, Snap: testSnap("seq1")})
	select {
	case <-started1:
	case <-time.After(2 * time.Second):
		t.Fatal("seq1 never started")
	}

	// Burst submit seq2..seq20 while seq1 is blocked. They must cancel seq1 and
	// coalesce to seq20.
	for seq := uint64(2); seq <= 20; seq++ {
		label := "seq"
		if seq == 20 {
			label = "seq20"
		}
		w.Submit(RenderRequest{Seq: seq, At: time.Duration(seq) * time.Second, Snap: testSnap(label)})
	}

	select {
	case <-cancelled1:
	case <-time.After(2 * time.Second):
		t.Fatal("seq1 context was not cancelled")
	}
	release()

	res := waitResult(t, w.Results())
	if res.Err != nil {
		t.Fatalf("final result Err = %v, want nil", res.Err)
	}
	if res.Seq != 20 || res.At != 20*time.Second {
		t.Errorf("final result = {Seq:%d At:%v}, want {Seq:20 At:20s}", res.Seq, res.At)
	}
	if res.Img == nil || res.Img.Bounds().Dx() != len("seq20") {
		t.Errorf("unexpected image bounds: %v", res.Img)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("render calls = %d, want 2 (seq1 cancelled + coalesced seq20)", got)
	}
	// No stale result should linger in the channel.
	select {
	case extra := <-w.Results():
		t.Errorf("unexpected extra result: %+v", extra)
	default:
	}
}

func TestRenderWorkerReplacesUnreadResultNonBlockingly(t *testing.T) {
	t.Parallel()

	rendered := make(chan uint64, 4)
	w := NewRenderWorker(func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		var seq uint64
		if snap.Text() == "one" {
			seq = 1
		} else {
			seq = 2
		}
		rendered <- seq
		return image.NewRGBA(image.Rect(0, 0, int(seq), 1)), nil
	})
	defer w.Close()

	// Submit seq1 and wait until it completes, without reading Results().
	w.Submit(RenderRequest{Seq: 1, At: 100 * time.Millisecond, Snap: testSnap("one")})
	select {
	case <-rendered:
	case <-time.After(2 * time.Second):
		t.Fatal("seq1 did not render")
	}
	// Give worker a moment to publish seq1 into the size-1 channel.
	time.Sleep(20 * time.Millisecond)

	// Submit seq2 while seq1 is still unread; publish must replace seq1 without blocking.
	w.Submit(RenderRequest{Seq: 2, At: 200 * time.Millisecond, Snap: testSnap("two")})
	select {
	case <-rendered:
	case <-time.After(2 * time.Second):
		t.Fatal("seq2 did not render")
	}

	// Eventually the channel holds seq2 (replacing unread seq1).
	deadline := time.Now().Add(2 * time.Second)
	for {
		res := waitResult(t, w.Results())
		if res.Seq == 2 {
			if res.At != 200*time.Millisecond || res.Img == nil || res.Img.Bounds().Dx() != 2 {
				t.Errorf("unexpected seq2 result: %+v", res)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not observe seq2 replacement, got seq%d", res.Seq)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRenderWorkerDropsResultIfCancelledRightAfterReturn(t *testing.T) {
	t.Parallel()

	inFlight := make(chan struct{})
	release := make(chan struct{})
	var firstDone atomic.Bool

	w := NewRenderWorker(func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		if snap.Text() == "stale" {
			close(inFlight)
			<-release
			firstDone.Store(true)
			// Return a non-error image even though ctx was cancelled while running.
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
		}
		return image.NewRGBA(image.Rect(0, 0, 9, 9)), nil
	})
	defer w.Close()

	w.Submit(RenderRequest{Seq: 1, At: 1 * time.Second, Snap: testSnap("stale")})
	<-inFlight
	w.Submit(RenderRequest{Seq: 2, At: 2 * time.Second, Snap: testSnap("fresh")})
	close(release)

	res := waitResult(t, w.Results())
	if !firstDone.Load() {
		t.Error("expected stale render to have returned before fresh")
	}
	if res.Seq != 2 || res.Img == nil || res.Img.Bounds().Dx() != 9 {
		t.Errorf("got result %+v, want seq=2 9x9 image", res)
	}
}

func TestRenderWorkerPropagatesRenderError(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("boom")
	w := NewRenderWorker(func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		return nil, wantErr
	})
	defer w.Close()

	w.Submit(RenderRequest{Seq: 1, At: 0, Snap: testSnap("err")})
	res := waitResult(t, w.Results())
	if !errors.Is(res.Err, wantErr) {
		t.Errorf("Err = %v, want %v", res.Err, wantErr)
	}
}

func TestRenderWorkerCloseCancelsInFlightAndIsIdempotent(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	cancelled := make(chan struct{})

	w := NewRenderWorker(func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	})

	w.Submit(RenderRequest{Seq: 1, At: 0, Snap: testSnap("hang")})
	<-started

	w.Close()
	w.Close() // idempotent

	select {
	case <-cancelled:
	default:
		t.Fatal("expected in-flight render to be cancelled before Close returned")
	}
	// Submits after Close are safely ignored.
	w.Submit(RenderRequest{Seq: 2, At: 0, Snap: testSnap("after-close")})
	select {
	case res := <-w.Results():
		t.Errorf("unexpected result after Close: %+v", res)
	default:
	}
}

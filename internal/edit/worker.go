package edit

import (
	"context"
	"image"
	"sync"
	"time"

	"github.com/mikelorant/shellshot/internal/render/raster"
	"github.com/mikelorant/shellshot/internal/snapshot"
)

// RenderRequest asks a RenderWorker to rasterize Snap at timestamp At.
// Seq identifies the request so callers can discard stale results.
type RenderRequest struct {
	Seq  uint64
	At   time.Duration
	Snap snapshot.Snapshot
}

// RenderResult carries the outcome of one RenderRequest.
type RenderResult struct {
	Seq uint64
	At  time.Duration
	Img *image.RGBA
	Err error
}

// RenderFunc rasterizes one snapshot into an RGBA image. It receives a context
// that is cancelled whenever a newer request supersedes the in-flight render
// or when RenderWorker.Close is called.
type RenderFunc func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error)

// RasterRenderFunc adapts a *raster.Renderer for use inside a single
// RenderWorker. Because raster.Renderer is not safe for concurrent use, it
// must not be shared across workers or called directly while owned by one.
func RasterRenderFunc(r *raster.Renderer) RenderFunc {
	if r == nil {
		panic("edit: nil raster renderer")
	}
	return func(ctx context.Context, snap snapshot.Snapshot) (*image.RGBA, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img, err := r.Render(snap)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return img, nil
	}
}

// RenderWorker executes snapshot renders on a single background goroutine.
// Rapid calls to Submit coalesce to the newest pending request and cancel any
// stale in-flight render context. Completed results are delivered on a
// size-1 buffered channel using non-blocking replacement so neither the UI
// thread nor the worker can deadlock.
type RenderWorker struct {
	render  RenderFunc
	wake    chan struct{}
	results chan RenderResult
	done    chan struct{}

	mu           sync.Mutex
	closed       bool
	hasPending   bool
	pending      RenderRequest
	latestSeq    uint64
	activeCancel context.CancelFunc
}

// NewRenderWorker starts a RenderWorker using fn and returns it immediately.
// Call Close when finished to stop the background goroutine and wait for it
// to exit.
func NewRenderWorker(fn RenderFunc) *RenderWorker {
	if fn == nil {
		panic("edit: nil RenderFunc")
	}
	w := &RenderWorker{
		render:  fn,
		wake:    make(chan struct{}, 1),
		results: make(chan RenderResult, 1),
		done:    make(chan struct{}),
	}
	go w.run()
	return w
}

// Submit schedules req for rendering without blocking. If another request is
// queued it is overwritten; if a render is currently in flight its context is
// cancelled. Calls after Close are ignored.
func (w *RenderWorker) Submit(req RenderRequest) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.pending = req
	w.hasPending = true
	w.latestSeq = req.Seq
	cancel := w.activeCancel
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Results returns the channel delivering the most recent completed RenderResult.
// Unread older results are replaced non-blockingly when a newer result arrives.
// The channel is never closed so consumers can safely select on it around Close.
func (w *RenderWorker) Results() <-chan RenderResult {
	return w.results
}

// Close cancels any in-flight render, discards any pending request, and waits
// for the worker goroutine to exit. Close is idempotent.
func (w *RenderWorker) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		<-w.done
		return
	}
	w.closed = true
	w.hasPending = false
	cancel := w.activeCancel
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	<-w.done
}

func (w *RenderWorker) run() {
	defer close(w.done)
	for {
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			return
		}
		if !w.hasPending {
			w.mu.Unlock()
			<-w.wake
			continue
		}
		req := w.pending
		w.hasPending = false
		ctx, cancel := context.WithCancel(context.Background())
		w.activeCancel = cancel
		w.mu.Unlock()

		img, err := w.render(ctx, req.Snap)

		w.mu.Lock()
		w.activeCancel = nil
		drop := w.closed || ctx.Err() != nil || w.hasPending || req.Seq != w.latestSeq
		w.mu.Unlock()
		cancel()
		if drop {
			continue
		}
		w.publish(RenderResult{
			Seq: req.Seq,
			At:  req.At,
			Img: img,
			Err: err,
		})
	}
}

func (w *RenderWorker) publish(res RenderResult) {
	for {
		select {
		case w.results <- res:
			return
		default:
			select {
			case <-w.results:
			default:
			}
		}
	}
}

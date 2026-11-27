package rtsp2hls

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Run keeps the stream alive until ctx is cancelled. If the source exits, Run
// retries with exponential backoff from one second up to thirty seconds.
func (s *Stream) Run(ctx context.Context) error {
	return s.run(ctx, time.Second, 30*time.Second)
}

func (s *Stream) run(ctx context.Context, initialDelay, maxDelay time.Duration) error {
	if ctx.Err() != nil {
		return nil
	}
	for delay := initialDelay; ; {
		err := s.Start(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			err = errors.New("rtsp2hls: RTSP stream ended")
		}
		if s.cfg.OnError != nil {
			s.cfg.OnError(err)
		}
		if s.cfg.Logger != nil {
			s.cfg.Logger.Warn("RTSP stream stopped; retrying", "error", s.redact(err.Error()), "delay", delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-timer.C:
		}
		if delay < maxDelay {
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
}

// Serve runs the RTSP stream and an HTTP server on addr together, serving HLS
// output at the root ("/index.m3u8"). If handler is nil, Handler is used; a
// non-nil handler replaces it entirely (e.g. to wrap it with CORS).
//
// Serve blocks until ctx is cancelled (returns nil) or the server fails.
// RTSP connection errors are retried by Run.
func (s *Stream) Serve(ctx context.Context, addr string, handler http.Handler) error {
	if handler == nil {
		handler = s.Handler()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 2)
	go func() { errc <- s.Run(ctx) }()
	go func() {
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()

	// First result decides the outcome. Run only returns nil on cancellation.
	first := <-errc
	cancel()

	shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	_ = srv.Shutdown(shutdownCtx)
	<-errc // wait for the other goroutine
	return first
}

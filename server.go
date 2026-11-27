package rtsp2hls

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"time"
)

// Run keeps the stream alive until ctx is cancelled. If ffmpeg exits, Run
// retries with exponential backoff from one second up to thirty seconds.
// A missing ffmpeg binary is reported immediately.
func (s *Stream) Run(ctx context.Context) error {
	return s.run(ctx, time.Second, 30*time.Second)
}

func (s *Stream) run(ctx context.Context, initialDelay, maxDelay time.Duration) error {
	if ctx.Err() != nil {
		return nil
	}
	if _, err := exec.LookPath(s.cfg.FFmpegPath); err != nil {
		return fmt.Errorf("rtsp2hls: ffmpeg: %w", err)
	}
	for delay := initialDelay; ; {
		err := s.Start(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if s.cfg.OnError != nil {
			if err == nil {
				err = errors.New("rtsp2hls: ffmpeg exited")
			}
			s.cfg.OnError(err)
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

// Serve runs ffmpeg and an HTTP server on addr together, serving the HLS
// output at the root ("/index.m3u8"). If handler is nil, Handler is used; a
// non-nil handler replaces it entirely (e.g. to wrap it with CORS).
//
// Serve blocks until ctx is cancelled (returns nil), ffmpeg is unavailable,
// or the server fails. Transient ffmpeg exits are retried by Run.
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

package rtsp2hls

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunRetriesUntilCancelled(t *testing.T) {
	t.Setenv("FAKE_FFMPEG", "fail")
	countFile := filepath.Join(t.TempDir(), "attempts")
	t.Setenv("FAKE_FFMPEG_COUNT_FILE", countFile)
	retryErrors := make(chan error, 10)
	s := newTestStream(t, func(c *Config) {
		c.OnError = func(err error) { retryErrors <- err }
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, 20*time.Millisecond, 40*time.Millisecond) }()

	for {
		data, err := os.ReadFile(countFile)
		if err == nil && len(data) >= 2 {
			cancel()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Run stopped before retrying: %v", err)
		case <-ctx.Done():
			t.Fatal("Run did not retry before timeout")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := <-done; err != nil {
		t.Fatalf("Run after cancellation: %v", err)
	}
	select {
	case err := <-retryErrors:
		if err == nil {
			t.Fatal("retry callback received nil error")
		}
	default:
		t.Fatal("retry callback was not called")
	}
}

func TestRunMissingBinary(t *testing.T) {
	s := newTestStream(t, func(c *Config) { c.FFmpegPath = filepath.Join(t.TempDir(), "missing") })
	if err := s.Run(context.Background()); err == nil {
		t.Fatal("expected error for missing ffmpeg")
	}
}

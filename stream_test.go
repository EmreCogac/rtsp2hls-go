package rtsp2hls

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStream(t *testing.T, mutate func(*Config)) *Stream {
	t.Helper()
	cfg := Config{RTSPURL: "rtsp://127.0.0.1:554/live", OutputDir: filepath.Join(t.TempDir(), "hls"), SegmentSeconds: 1}
	if mutate != nil {
		mutate(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewValidation(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []Config{
		{OutputDir: dir},
		{RTSPURL: "rtsp://host/live"},
		{RTSPURL: "http://host/live", OutputDir: dir},
		{RTSPURL: "rtsp:///live", OutputDir: dir},
		{RTSPURL: "rtsp://host/live", OutputDir: dir, SegmentSeconds: -1},
		{RTSPURL: "rtsp://host/live", OutputDir: dir, Transport: "udp"},
	} {
		if _, err := New(tc); err == nil {
			t.Fatalf("expected validation error for %+v", tc)
		}
	}
}

func TestRunRetriesAndCancels(t *testing.T) {
	retries := make(chan error, 10)
	s := newTestStream(t, func(c *Config) {
		c.RTSPURL = "rtsp://127.0.0.1:1/live"
		c.OnError = func(err error) { retries <- err }
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, 20*time.Millisecond, 40*time.Millisecond) }()
	for i := 0; i < 2; i++ {
		select {
		case err := <-retries:
			if err == nil {
				t.Fatal("nil retry error")
			}
		case <-ctx.Done():
			t.Fatal("Run did not retry")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run after cancellation: %v", err)
	}
}

func TestPasswordRedaction(t *testing.T) {
	s := newTestStream(t, func(c *Config) {
		c.RTSPURL = "rtsp://admin:url%40secret@127.0.0.1:1/live"
		c.Password = "other secret"
	})
	message := s.redact("url@secret url%40secret other secret other%20secret")
	for _, secret := range []string{"url@secret", "url%40secret", "other secret", "other%20secret"} {
		if strings.Contains(message, secret) {
			t.Fatalf("password leaked: %q", message)
		}
	}
	err := s.Start(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unexpected Start error: %v", err)
	}
}

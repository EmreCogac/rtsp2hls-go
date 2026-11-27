package rtsp2hls

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary double as a fake ffmpeg: when
// FAKE_FFMPEG is set it behaves as instructed instead of running tests.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_FFMPEG") {
	case "":
		os.Exit(m.Run())
	case "ok":
		os.Exit(0)
	case "fail":
		if p := os.Getenv("FAKE_FFMPEG_COUNT_FILE"); p != "" {
			f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				os.Exit(4)
			}
			_, _ = f.WriteString("x")
			_ = f.Close()
		}
		os.Exit(3)
	case "block":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}

func newTestStream(t *testing.T, mutate func(*Config)) *Stream {
	t.Helper()
	cfg := Config{
		RTSPURL:    "rtsp://cam.local/stream",
		OutputDir:  filepath.Join(t.TempDir(), "hls"),
		FFmpegPath: os.Args[0],
	}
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
	tests := []struct {
		name string
		cfg  Config
	}{
		{"missing url", Config{OutputDir: dir}},
		{"missing dir", Config{RTSPURL: "rtsp://h/s"}},
		{"wrong scheme", Config{RTSPURL: "http://h/s", OutputDir: dir}},
		{"no host", Config{RTSPURL: "rtsp:///s", OutputDir: dir}},
		{"negative segment", Config{RTSPURL: "rtsp://h/s", OutputDir: dir, SegmentSeconds: -1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := New(tt.cfg); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestNewCreatesOutputDir(t *testing.T) {
	s := newTestStream(t, nil)
	if fi, err := os.Stat(s.Dir()); err != nil || !fi.IsDir() {
		t.Fatalf("output dir not created: %v", err)
	}
}

func TestArgsDefaults(t *testing.T) {
	s := newTestStream(t, func(c *Config) { c.OutputDir = "out" })
	want := []string{
		"-rtsp_transport", "tcp",
		"-i", "rtsp://cam.local/stream",
		"-c:v", "libx264",
		"-force_key_frames", "expr:gte(t,n_forced*4)",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_start_number_source", "epoch",
		"-hls_list_size", "6",
		"-hls_flags", "delete_segments+append_list",
		filepath.Join("out", "index.m3u8"),
	}
	t.Cleanup(func() { os.RemoveAll("out") })
	if got := s.args(); !reflect.DeepEqual(got, want) {
		t.Fatalf("args =\n%v\nwant\n%v", got, want)
	}
}

func TestArgsOptions(t *testing.T) {
	s := newTestStream(t, func(c *Config) {
		c.VideoCodec = "copy"
		c.Transport = "udp"
		c.SegmentSeconds = 2
		c.ListSize = -1
		c.ExtraArgs = []string{"-an"}
	})
	args := strings.Join(s.args(), " ")
	for _, want := range []string{
		"-rtsp_transport udp", "-c:v copy -an -f hls", "-hls_time 2", "-hls_list_size 0", "-hls_flags append_list",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q missing %q", args, want)
		}
	}
	if strings.Contains(args, "delete_segments") {
		t.Errorf("unbounded playlist must not delete segments: %q", args)
	}
	if strings.Contains(args, "force_key_frames") {
		t.Errorf("copy mode cannot force keyframes: %q", args)
	}
}

func TestCredentials(t *testing.T) {
	s := newTestStream(t, func(c *Config) {
		c.Username = "admin"
		c.Password = "p@ss word"
	})
	got := s.sourceURL()
	if got != "rtsp://admin:p%40ss%20word@cam.local/stream" {
		t.Fatalf("sourceURL = %q", got)
	}

	msg := s.redact("dial " + got + " failed; raw p@ss word")
	if strings.Contains(msg, "p@ss") || strings.Contains(msg, "p%40ss") {
		t.Fatalf("password leaked: %q", msg)
	}
}

func TestStart(t *testing.T) {
	tests := []struct {
		mode    string
		wantErr bool
	}{
		{"ok", false},
		{"fail", true},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			t.Setenv("FAKE_FFMPEG", tt.mode)
			err := newTestStream(t, nil).Start(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestStartMissingBinary(t *testing.T) {
	s := newTestStream(t, func(c *Config) { c.FFmpegPath = filepath.Join(t.TempDir(), "nope") })
	if err := s.Start(context.Background()); err == nil {
		t.Fatal("expected error for missing ffmpeg")
	}
}

func TestStartContextCancel(t *testing.T) {
	t.Setenv("FAKE_FFMPEG", "block")
	s := newTestStream(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()

	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancel should yield nil, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Start did not return after cancel")
	}
}

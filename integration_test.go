package rtsp2hls

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRTSPToHLS runs against a live RTSP source when RTSP_TEST_URL is set.
// It requires ffmpeg on PATH and checks that a playable HLS segment is written.
func TestRTSPToHLS(t *testing.T) {
	source := os.Getenv("RTSP_TEST_URL")
	if source == "" {
		t.Skip("set RTSP_TEST_URL to a live RTSP source")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not on PATH")
	}
	s, err := New(Config{
		RTSPURL:        source,
		OutputDir:      t.TempDir(),
		SegmentSeconds: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()

	for {
		playlist, err := os.ReadFile(filepath.Join(s.Dir(), PlaylistName))
		if err == nil {
			for _, line := range strings.Split(string(playlist), "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasSuffix(line, ".ts") {
					continue
				}
				segment, err := os.Stat(filepath.Join(s.Dir(), line))
				if err == nil && segment.Size() > 0 {
					if _, err := exec.LookPath("ffprobe"); err == nil {
						output, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name", "-of", "default=noprint_wrappers=1", filepath.Join(s.Dir(), line)).Output()
						if err != nil || !strings.Contains(string(output), "codec_name=h264") {
							continue
						}
					}
					for _, name := range []string{PlaylistName, line} {
						response := httptest.NewRecorder()
						s.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/"+name, nil))
						if response.Code != http.StatusOK {
							t.Fatalf("GET /%s: status %d", name, response.Code)
						}
					}
					cancel()
					if err := <-done; err != nil {
						t.Fatal(err)
					}
					return
				}
			}
		}
		select {
		case err := <-done:
			t.Fatalf("ffmpeg exited before creating HLS: %v", err)
		case <-ctx.Done():
			t.Fatal("no HLS segment produced before timeout")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

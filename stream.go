package rtsp2hls

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Stream converts a single RTSP source to HLS. Create one with New.
type Stream struct {
	cfg Config
}

// New validates cfg, applies defaults and creates cfg.OutputDir.
func New(cfg Config) (*Stream, error) {
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("rtsp2hls: create output dir: %w", err)
	}
	return &Stream{cfg: cfg}, nil
}

// Dir returns the directory the playlist and segments are written to.
func (s *Stream) Dir() string { return s.cfg.OutputDir }

// Start runs ffmpeg and blocks until it exits or ctx is cancelled. It
// returns nil when ctx was cancelled, otherwise the ffmpeg error. ffmpeg is
// not restarted; callers that want that should call Start in a loop.
func (s *Stream) Start(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, s.cfg.FFmpegPath, s.args()...)
	cmd.Stdout = s.cfg.Stdout
	cmd.Stderr = s.cfg.Stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return fmt.Errorf("rtsp2hls: ffmpeg: %s", s.redact(err.Error()))
	}
	return nil
}

// args builds the ffmpeg command line.
func (s *Stream) args() []string {
	c := s.cfg
	a := []string{
		"-rtsp_transport", c.Transport,
		"-i", s.sourceURL(),
		"-c:v", c.VideoCodec,
	}
	if c.VideoCodec != "copy" {
		// HLS can only cut segments on keyframes. Encoders default to a
		// keyframe every ~250 frames, which would stretch segments to many
		// seconds regardless of -hls_time, so force one per segment.
		a = append(a, "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", c.SegmentSeconds))
	}
	a = append(a, c.ExtraArgs...)
	a = append(a,
		"-f", "hls",
		"-hls_time", strconv.Itoa(c.SegmentSeconds),
		"-hls_start_number_source", "epoch",
	)
	if c.ListSize > 0 {
		a = append(a,
			"-hls_list_size", strconv.Itoa(c.ListSize),
			"-hls_flags", "delete_segments+append_list",
		)
	} else {
		a = append(a, "-hls_list_size", "0", "-hls_flags", "append_list")
	}
	return append(a, filepath.Join(c.OutputDir, PlaylistName))
}

// sourceURL returns RTSPURL with Username/Password injected.
func (s *Stream) sourceURL() string {
	c := s.cfg
	if c.Username == "" && c.Password == "" {
		return c.RTSPURL
	}
	u, err := url.Parse(c.RTSPURL)
	if err != nil { // already checked by validate
		return c.RTSPURL
	}
	if c.Password != "" {
		u.User = url.UserPassword(c.Username, c.Password)
	} else {
		u.User = url.User(c.Username)
	}
	return u.String()
}

// redact masks the configured password, in both raw and URL-escaped form.
func (s *Stream) redact(msg string) string {
	p := s.cfg.Password
	if p == "" {
		return msg
	}
	// Replace the escaped form first: it is what appears inside URLs, and
	// replacing the raw form first could leave a partial match behind.
	escaped := strings.TrimPrefix(url.UserPassword("", p).String(), ":")
	msg = strings.ReplaceAll(msg, escaped, "***")
	return strings.ReplaceAll(msg, p, "***")
}

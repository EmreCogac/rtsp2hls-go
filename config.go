package rtsp2hls

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
)

// PlaylistName is the file name of the HLS playlist written to Config.OutputDir.
const PlaylistName = "index.m3u8"

// Config describes one RTSP to HLS conversion.
type Config struct {
	// RTSPURL is the source stream, e.g. "rtsp://192.168.1.10/stream1".
	// Required. It may already contain credentials.
	RTSPURL string

	// Username and Password, when set, are injected into RTSPURL and
	// override any credentials already present in it.
	Username string
	Password string

	// OutputDir receives the playlist and segments. Required; created if
	// it does not exist.
	OutputDir string

	// Transport currently accepts only "tcp" (the default).
	Transport string

	// SegmentSeconds is the HLS segment length. Default 4.
	SegmentSeconds int

	// ListSize is the number of segments kept in the playlist; older
	// segments are deleted. 0 selects the default (6), a negative value
	// keeps every segment (unbounded playlist).
	ListSize int

	// Logger receives diagnostic messages. Nil disables logging. Credentials
	// are removed from messages before they are logged.
	Logger *slog.Logger

	// OnError is called when Run retries after a stream error. Nil is allowed.
	OnError func(error)
}

const (
	defaultTransport = "tcp"
	defaultSegment   = 4
	defaultListSize  = 6
)

func (c *Config) applyDefaults() {
	if c.Transport == "" {
		c.Transport = defaultTransport
	}
	if c.SegmentSeconds == 0 {
		c.SegmentSeconds = defaultSegment
	}
	if c.ListSize == 0 {
		c.ListSize = defaultListSize
	}
}

func (c Config) validate() error {
	if c.RTSPURL == "" {
		return errors.New("rtsp2hls: RTSPURL is required")
	}
	if c.OutputDir == "" {
		return errors.New("rtsp2hls: OutputDir is required")
	}
	if c.SegmentSeconds < 0 {
		return fmt.Errorf("rtsp2hls: SegmentSeconds must be positive, got %d", c.SegmentSeconds)
	}
	if c.Transport != "tcp" {
		return fmt.Errorf("rtsp2hls: unsupported Transport %q (only tcp is supported)", c.Transport)
	}
	u, err := url.Parse(c.RTSPURL)
	if err != nil {
		return fmt.Errorf("rtsp2hls: invalid RTSPURL: %w", errors.Unwrap(err))
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		return fmt.Errorf("rtsp2hls: RTSPURL scheme must be rtsp or rtsps, got %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("rtsp2hls: RTSPURL has no host")
	}
	return nil
}

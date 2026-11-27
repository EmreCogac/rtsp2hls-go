package rtsp2hls

import (
	"errors"
	"fmt"
	"io"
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

	// FFmpegPath is the ffmpeg binary. Default "ffmpeg".
	FFmpegPath string

	// Transport is the RTSP transport passed to -rtsp_transport.
	// Default "tcp".
	Transport string

	// VideoCodec is passed to -c:v. Default "libx264"; use "copy" to
	// remux without re-encoding.
	VideoCodec string

	// SegmentSeconds is the HLS segment length. Default 4.
	SegmentSeconds int

	// ListSize is the number of segments kept in the playlist; older
	// segments are deleted. 0 selects the default (6), a negative value
	// keeps every segment (unbounded playlist).
	ListSize int

	// ExtraArgs are additional ffmpeg arguments, inserted after the
	// input and codec options and before the HLS output options.
	ExtraArgs []string

	// Stdout and Stderr receive ffmpeg's output. Nil discards it. Note
	// that ffmpeg may print the input URL, including credentials.
	Stdout io.Writer
	Stderr io.Writer

	// OnError is called when Run retries after ffmpeg exits. Errors from
	// this package have the configured password masked. Nil is allowed.
	OnError func(error)
}

const (
	defaultFFmpeg    = "ffmpeg"
	defaultTransport = "tcp"
	defaultCodec     = "libx264"
	defaultSegment   = 4
	defaultListSize  = 6
)

func (c *Config) applyDefaults() {
	if c.FFmpegPath == "" {
		c.FFmpegPath = defaultFFmpeg
	}
	if c.Transport == "" {
		c.Transport = defaultTransport
	}
	if c.VideoCodec == "" {
		c.VideoCodec = defaultCodec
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

package rtsp2hls

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/hls"
	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/rtph264"
	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/rtsp"
)

// Stream converts one H.264 RTSP source to HLS. Create one with New.
type Stream struct {
	cfg       Config
	segmenter *hls.Segmenter
	startMu   sync.Mutex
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
	segmenter, err := hls.New(cfg.OutputDir, cfg.SegmentSeconds, cfg.ListSize)
	if err != nil {
		return nil, fmt.Errorf("rtsp2hls: load playlist: %w", err)
	}
	return &Stream{cfg: cfg, segmenter: segmenter}, nil
}

// Dir returns the directory containing the playlist and segments.
func (s *Stream) Dir() string { return s.cfg.OutputDir }

// Start reads one RTSP connection until it fails or ctx is cancelled. It
// returns nil on cancellation and preserves playlist state for a later Start.
func (s *Stream) Start(ctx context.Context) (result error) {
	if ctx.Err() != nil {
		return nil
	}
	if !s.startMu.TryLock() {
		return errors.New("rtsp2hls: stream is already running")
	}
	defer s.startMu.Unlock()
	c, err := rtsp.Dial(ctx, s.cfg.RTSPURL, s.cfg.Username, s.cfg.Password)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return s.safeError(err)
	}
	defer c.Close()
	defer func() {
		if err := s.segmenter.Close(); err != nil && result == nil && ctx.Err() == nil {
			result = s.safeError(err)
		}
	}()
	video := c.Video()
	dep := rtph264.New(video.PayloadType, video.SPS, video.PPS)
	s.log("RTSP stream started")
	err = c.Read(ctx, func(packet []byte) error {
		units, err := dep.Push(packet)
		if err != nil {
			return err
		}
		for _, au := range units {
			if err := s.segmenter.Write(au); err != nil {
				return err
			}
		}
		return nil
	})
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return s.safeError(err)
	}
	return nil
}

func (s *Stream) safeError(err error) error {
	return errors.New(s.redact(err.Error()))
}

func (s *Stream) log(message string) {
	if s.cfg.Logger != nil {
		s.cfg.Logger.Info(s.redact(message))
	}
}

func (s *Stream) redact(message string) string {
	passwords := []string{s.cfg.Password}
	if u, err := url.Parse(s.cfg.RTSPURL); err == nil && u.User != nil {
		if p, ok := u.User.Password(); ok {
			passwords = append(passwords, p)
		}
	}
	for _, password := range passwords {
		if password == "" {
			continue
		}
		escaped := strings.TrimPrefix(url.UserPassword("", password).String(), ":")
		message = strings.ReplaceAll(message, escaped, "***")
		message = strings.ReplaceAll(message, password, "***")
	}
	return message
}

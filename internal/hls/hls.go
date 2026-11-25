// Package hls segments H.264 access units and maintains a live HLS playlist.
package hls

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/mpegts"
	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/rtph264"
)

const PlaylistName = "index.m3u8"

type segment struct {
	name          string
	sequence      uint64
	duration      float64
	discontinuity bool
}

type Segmenter struct {
	dir                   string
	seconds               int
	listSize              int
	segments              []segment
	next                  uint64
	discontinuitySequence uint64
	pendingDiscontinuity  bool
	currentDiscontinuity  bool
	file                  *os.File
	tmp                   string
	name                  string
	mux                   *mpegts.Muxer
	counters              map[uint16]byte
	startPTS              uint64
	lastPTS               uint64
	frameDelta            uint64
}

func New(dir string, seconds, listSize int) (*Segmenter, error) {
	s := &Segmenter{dir: dir, seconds: seconds, listSize: listSize, next: uint64(time.Now().Unix()), counters: make(map[uint16]byte)}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Segmenter) Write(au rtph264.AccessUnit) error {
	if s.file == nil {
		if !au.IDR {
			return nil
		}
		if err := s.open(au.PTS); err != nil {
			return err
		}
	} else if au.IDR && au.PTS >= s.startPTS+uint64(s.seconds)*90000 {
		if err := s.finish(float64(au.PTS-s.startPTS) / 90000); err != nil {
			return err
		}
		if err := s.open(au.PTS); err != nil {
			return err
		}
	}
	if au.PTS > s.lastPTS {
		s.frameDelta = au.PTS - s.lastPTS
	}
	s.lastPTS = au.PTS
	if err := s.mux.WriteAccessUnit(au.PTS, au.NALUs, au.SPS, au.PPS, au.IDR); err != nil {
		s.abort()
		return err
	}
	return nil
}

// Close publishes the last segment and marks the next connection as discontinuous.
func (s *Segmenter) Close() error {
	if s.file != nil {
		duration := float64(s.lastPTS-s.startPTS+s.frameDelta) / 90000
		if duration <= 0 {
			duration = 1.0 / 90000
		}
		if err := s.finish(duration); err != nil {
			return err
		}
	}
	s.pendingDiscontinuity = len(s.segments) > 0
	return nil
}

func (s *Segmenter) open(pts uint64) error {
	for {
		s.name = fmt.Sprintf("index%d.ts", s.next)
		s.next++
		if _, err := os.Stat(filepath.Join(s.dir, s.name)); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		s.tmp = filepath.Join(s.dir, s.name+".tmp")
		f, err := os.OpenFile(s.tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		s.file = f
		break
	}
	s.mux = mpegts.NewWithCounters(s.file, s.counters)
	s.startPTS, s.lastPTS, s.frameDelta = pts, pts, 0
	s.currentDiscontinuity = s.pendingDiscontinuity
	s.pendingDiscontinuity = false
	if err := s.mux.WriteHeader(); err != nil {
		s.abort()
		return err
	}
	return nil
}

func (s *Segmenter) finish(duration float64) error {
	if err := s.file.Close(); err != nil {
		s.abort()
		return err
	}
	s.file = nil
	if err := os.Rename(s.tmp, filepath.Join(s.dir, s.name)); err != nil {
		os.Remove(s.tmp)
		return err
	}
	sequence, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(s.name, "index"), ".ts"), 10, 64)
	s.segments = append(s.segments, segment{name: s.name, sequence: sequence, duration: duration, discontinuity: s.currentDiscontinuity})
	var old []segment
	if s.listSize > 0 && len(s.segments) > s.listSize {
		old = append(old, s.segments[:len(s.segments)-s.listSize]...)
		s.segments = s.segments[len(s.segments)-s.listSize:]
		for _, seg := range old {
			if seg.discontinuity {
				s.discontinuitySequence++
			}
		}
	}
	if err := s.playlist(); err != nil {
		return err
	}
	for _, seg := range old {
		if err := os.Remove(filepath.Join(s.dir, seg.name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (s *Segmenter) playlist() error {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	target := 1
	for _, seg := range s.segments {
		if n := int(math.Ceil(seg.duration)); n > target {
			target = n
		}
	}
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", target)
	sequence := s.next
	if len(s.segments) > 0 {
		sequence = s.segments[0].sequence
	}
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n", sequence)
	if s.discontinuitySequence > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", s.discontinuitySequence)
	}
	for _, seg := range s.segments {
		if seg.discontinuity {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", seg.duration, seg.name)
	}
	tmp := filepath.Join(s.dir, PlaylistName+".tmp")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if err := replaceFile(tmp, filepath.Join(s.dir, PlaylistName)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Segmenter) abort() {
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
	os.Remove(s.tmp)
}

func (s *Segmenter) load() error {
	data, err := os.ReadFile(filepath.Join(s.dir, PlaylistName))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var duration float64
	var discontinuity bool
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-DISCONTINUITY-SEQUENCE:"):
			s.discontinuitySequence, _ = strconv.ParseUint(strings.TrimPrefix(line, "#EXT-X-DISCONTINUITY-SEQUENCE:"), 10, 64)
		case line == "#EXT-X-DISCONTINUITY":
			discontinuity = true
		case strings.HasPrefix(line, "#EXTINF:"):
			duration, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(line, "#EXTINF:"), ","), 64)
		case strings.HasPrefix(line, "index") && strings.HasSuffix(line, ".ts"):
			n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(line, "index"), ".ts"), 10, 64)
			if err != nil {
				continue
			}
			s.segments = append(s.segments, segment{name: line, sequence: n, duration: duration, discontinuity: discontinuity})
			if n >= s.next {
				s.next = n + 1
			}
			discontinuity = false
		}
	}
	s.pendingDiscontinuity = len(s.segments) > 0
	return nil
}

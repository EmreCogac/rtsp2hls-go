package hls

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/rtph264"
)

func frame(pts uint64, idr bool) rtph264.AccessUnit {
	nal := byte(0x41)
	if idr {
		nal = 0x65
	}
	return rtph264.AccessUnit{PTS: pts, IDR: idr, NALUs: [][]byte{{nal, 1, 2}}, SPS: []byte{0x67, 1}, PPS: []byte{0x68, 2}}
}

func TestSegmentsAndPlaylist(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, au := range []rtph264.AccessUnit{frame(0, false), frame(0, true), frame(90000, false), frame(180000, true), frame(360000, true), frame(540000, true)} {
		if err := s.Write(au); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.segments) != 2 {
		t.Fatalf("kept %d segments, want 2", len(s.segments))
	}
	first := s.segments[0]
	if first.duration != 2 {
		t.Fatalf("duration = %v", first.duration)
	}
	if _, err := os.Stat(filepath.Join(dir, "index"+strconv.FormatUint(first.sequence-1, 10)+".ts")); !os.IsNotExist(err) {
		t.Fatalf("expired segment was not deleted: %v", err)
	}
	checkPlaylist(t, dir, "#EXT-X-TARGETDURATION:2", "#EXT-X-MEDIA-SEQUENCE:"+strconv.FormatUint(first.sequence, 10), "#EXTINF:2.000,")
	for _, seg := range s.segments {
		info, err := os.Stat(filepath.Join(dir, seg.name))
		if err != nil || info.Size()%188 != 0 {
			t.Fatalf("invalid segment %s: %v", seg.name, err)
		}
	}
	previous, err := os.ReadFile(filepath.Join(dir, s.segments[0].name))
	if err != nil {
		t.Fatal(err)
	}
	next, err := os.ReadFile(filepath.Join(dir, s.segments[1].name))
	if err != nil {
		t.Fatal(err)
	}
	if (lastVideoCounter(previous)+1)&0x0f != firstVideoCounter(next) {
		t.Fatal("video continuity counter reset between segments")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, au := range []rtph264.AccessUnit{frame(0, true), frame(90000, false), frame(180000, true)} {
		if err := s.Write(au); err != nil {
			t.Fatal(err)
		}
	}
	checkPlaylist(t, dir, "#EXT-X-DISCONTINUITY", "#EXTINF:2.000,")
	if _, err := os.Stat(filepath.Join(dir, PlaylistName+".tmp")); !os.IsNotExist(err) {
		t.Fatalf("playlist temp file remains: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.next <= s.segments[len(s.segments)-1].sequence || !reopened.pendingDiscontinuity {
		t.Fatal("playlist state was not restored")
	}
}

func firstVideoCounter(data []byte) byte {
	for i := 0; i+188 <= len(data); i += 188 {
		p := data[i : i+188]
		if uint16(p[1]&0x1f)<<8|uint16(p[2]) == 0x100 {
			return p[3] & 0x0f
		}
	}
	return 0xff
}

func lastVideoCounter(data []byte) byte {
	last := byte(0xff)
	for i := 0; i+188 <= len(data); i += 188 {
		p := data[i : i+188]
		if uint16(p[1]&0x1f)<<8|uint16(p[2]) == 0x100 {
			last = p[3] & 0x0f
		}
	}
	return last
}

func TestUnlimitedPlaylist(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, 1, -1)
	if err != nil {
		t.Fatal(err)
	}
	for _, pts := range []uint64{0, 90000, 180000, 270000} {
		if err := s.Write(frame(pts, true)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if len(s.segments) != 4 {
		t.Fatalf("unlimited list kept only %d segments", len(s.segments))
	}
}

func checkPlaylist(t *testing.T, dir string, fragments ...string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, PlaylistName))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fragments {
		if !strings.Contains(string(data), f) {
			t.Fatalf("playlist lacks %q:\n%s", f, data)
		}
	}
}

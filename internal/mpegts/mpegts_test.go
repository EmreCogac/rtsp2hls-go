package mpegts

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestCRC(t *testing.T) {
	if got := crc32MPEG([]byte("123456789")); got != 0x0376e6e7 {
		t.Fatalf("CRC = %08x", got)
	}
}

func TestMuxerPackets(t *testing.T) {
	var out bytes.Buffer
	m := New(&out)
	if err := m.WriteHeader(); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteAccessUnit(90000, [][]byte{append([]byte{0x65}, bytes.Repeat([]byte{0xaa}, 500)...)}, []byte{0x67, 1}, []byte{0x68, 2}, true); err != nil {
		t.Fatal(err)
	}
	if out.Len()%188 != 0 || out.Len() < 188*5 {
		t.Fatalf("invalid TS length: %d", out.Len())
	}
	last := map[uint16]byte{}
	seen := map[uint16]bool{}
	var video []byte
	for i := 0; i < out.Len(); i += 188 {
		p := out.Bytes()[i : i+188]
		if p[0] != 0x47 {
			t.Fatalf("packet %d lacks sync", i/188)
		}
		pid := uint16(p[1]&0x1f)<<8 | uint16(p[2])
		if seen[pid] && p[3]&0x0f != (last[pid]+1)&0x0f {
			t.Fatalf("PID %x continuity jumped", pid)
		}
		seen[pid], last[pid] = true, p[3]&0x0f
		pos := 4
		if p[3]&0x20 != 0 {
			if pid == VideoPID && p[1]&0x40 != 0 && p[5]&0x50 != 0x50 {
				t.Fatal("IDR packet lacks PCR or random access flag")
			}
			pos += 1 + int(p[4])
		}
		if pos > 188 {
			t.Fatal("invalid adaptation field")
		}
		if pid == PATPID || pid == PMTPID {
			section := p[pos+1:]
			sectionLen := int(section[1]&0x0f)<<8 | int(section[2])
			section = section[:3+sectionLen]
			if crc32MPEG(section) != 0 {
				t.Fatalf("PID %x CRC invalid", pid)
			}
			if pid == PATPID && binary.BigEndian.Uint16(section[10:12])&0x1fff != PMTPID {
				t.Fatal("PAT points to wrong PMT")
			}
			if pid == PMTPID && (section[12] != 0x1b || binary.BigEndian.Uint16(section[13:15])&0x1fff != VideoPID) {
				t.Fatal("PMT has wrong video stream")
			}
		}
		if pid == VideoPID {
			video = append(video, p[pos:]...)
		}
	}
	if !bytes.Contains(video, []byte{0, 0, 1, 0xe0}) || !bytes.Contains(video, []byte{0, 0, 0, 1, 9, 0xf0, 0, 0, 0, 1, 0x67, 1, 0, 0, 0, 1, 0x68, 2}) {
		t.Fatal("PES, AUD or parameter sets missing")
	}
}

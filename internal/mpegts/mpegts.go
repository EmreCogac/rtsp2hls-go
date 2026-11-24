// Package mpegts writes H.264 access units into MPEG transport stream packets.
package mpegts

import (
	"bytes"
	"encoding/binary"
	"io"
)

const (
	PATPID   uint16 = 0
	PMTPID   uint16 = 0x1000
	VideoPID uint16 = 0x100
)

type Muxer struct {
	w       io.Writer
	counter map[uint16]byte
}

func New(w io.Writer) *Muxer {
	return &Muxer{w: w, counter: make(map[uint16]byte)}
}

// NewWithCounters carries continuity counters across adjacent HLS segments.
func NewWithCounters(w io.Writer, counters map[uint16]byte) *Muxer {
	return &Muxer{w: w, counter: counters}
}

// WriteHeader writes the PAT and PMT at the beginning of each segment.
func (m *Muxer) WriteHeader() error {
	pat := []byte{0x00, 0xb0, 0x0d, 0x00, 0x01, 0xc1, 0x00, 0x00, 0x00, 0x01, 0xf0, 0x00}
	pmt := []byte{0x02, 0xb0, 0x12, 0x00, 0x01, 0xc1, 0x00, 0x00, 0xe1, 0x00, 0xf0, 0x00, 0x1b, 0xe1, 0x00, 0xf0, 0x00}
	for _, table := range []struct {
		pid     uint16
		section []byte
	}{{PATPID, pat}, {PMTPID, pmt}} {
		crc := crc32MPEG(table.section)
		payload := append([]byte{0}, table.section...)
		payload = binary.BigEndian.AppendUint32(payload, crc)
		if err := m.packet(table.pid, payload, true, nil, false); err != nil {
			return err
		}
	}
	return nil
}

// WriteAccessUnit writes one Annex-B access unit with AUD, and SPS/PPS before IDR.
// PTS equals DTS because the caller guarantees no B-frames.
func (m *Muxer) WriteAccessUnit(pts uint64, nals [][]byte, sps, pps []byte, idr bool) error {
	var es bytes.Buffer
	es.Write([]byte{0, 0, 0, 1, 0x09, 0xf0})
	if idr {
		for _, nal := range [][]byte{sps, pps} {
			if len(nal) > 0 {
				es.Write([]byte{0, 0, 0, 1})
				es.Write(nal)
			}
		}
	}
	for _, nal := range nals {
		if len(nal) == 0 {
			continue
		}
		es.Write([]byte{0, 0, 0, 1})
		es.Write(nal)
	}
	pts &= (1 << 33) - 1
	pes := []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0x80, 5}
	pes = append(pes,
		0x21|byte((pts>>29)&0x0e),
		byte(pts>>22),
		byte((pts>>14)&0xfe)|1,
		byte(pts>>7),
		byte((pts<<1)&0xfe)|1,
	)
	pes = append(pes, es.Bytes()...)
	for first := true; len(pes) > 0; first = false {
		capacity := 184
		var pcr *uint64
		if first {
			capacity = 176 // adaptation flags and six PCR bytes
			pcr = &pts
		}
		n := len(pes)
		if n > capacity {
			n = capacity
		}
		if err := m.packet(VideoPID, pes[:n], first, pcr, first && idr); err != nil {
			return err
		}
		pes = pes[n:]
	}
	return nil
}

func (m *Muxer) packet(pid uint16, payload []byte, start bool, pcr *uint64, random bool) error {
	var packet [188]byte
	for i := range packet {
		packet[i] = 0xff
	}
	packet[0] = 0x47
	packet[1] = byte(pid >> 8 & 0x1f)
	if start {
		packet[1] |= 0x40
	}
	packet[2] = byte(pid)
	packet[3] = m.counter[pid]
	m.counter[pid] = (m.counter[pid] + 1) & 0x0f
	adaptation := len(payload) < 184 || pcr != nil || random
	pos := 4
	if adaptation {
		packet[3] |= 0x30
		adaptLen := 183 - len(payload)
		packet[pos] = byte(adaptLen)
		pos++
		if adaptLen > 0 {
			flags := byte(0)
			if random {
				flags |= 0x40
			}
			if pcr != nil {
				flags |= 0x10
			}
			packet[pos] = flags
			pos++
			if pcr != nil {
				base := *pcr & ((1 << 33) - 1)
				packet[pos] = byte(base >> 25)
				packet[pos+1] = byte(base >> 17)
				packet[pos+2] = byte(base >> 9)
				packet[pos+3] = byte(base >> 1)
				packet[pos+4] = byte(base&1)<<7 | 0x7e
				packet[pos+5] = 0
			}
		}
		pos = 5 + adaptLen
	} else {
		packet[3] |= 0x10
	}
	copy(packet[pos:], payload)
	n, err := m.w.Write(packet[:])
	if err == nil && n != len(packet) {
		return io.ErrShortWrite
	}
	return err
}

func crc32MPEG(data []byte) uint32 {
	crc := uint32(0xffffffff)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for i := 0; i < 8; i++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

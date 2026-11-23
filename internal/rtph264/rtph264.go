// Package rtph264 parses RTP and depacketizes H.264 access units.
package rtph264

import (
	"encoding/binary"
	"errors"
)

type Packet struct {
	PayloadType byte
	Sequence    uint16
	Timestamp   uint32
	Marker      bool
	Payload     []byte
}

// ParsePacket handles RTP CSRC, extension and padding fields.
func ParsePacket(data []byte) (Packet, error) {
	if len(data) < 12 || data[0]>>6 != 2 {
		return Packet{}, errors.New("rtp: invalid header")
	}
	offset := 12 + int(data[0]&0x0f)*4
	if offset > len(data) {
		return Packet{}, errors.New("rtp: truncated CSRC list")
	}
	if data[0]&0x10 != 0 {
		if offset+4 > len(data) {
			return Packet{}, errors.New("rtp: truncated extension header")
		}
		offset += 4 + int(binary.BigEndian.Uint16(data[offset+2:offset+4]))*4
		if offset > len(data) {
			return Packet{}, errors.New("rtp: truncated extension")
		}
	}
	end := len(data)
	if data[0]&0x20 != 0 {
		padding := int(data[end-1])
		if padding == 0 || padding > end-offset {
			return Packet{}, errors.New("rtp: invalid padding")
		}
		end -= padding
	}
	if end == offset {
		return Packet{}, errors.New("rtp: empty payload")
	}
	return Packet{
		PayloadType: data[1] & 0x7f,
		Sequence:    binary.BigEndian.Uint16(data[2:4]),
		Timestamp:   binary.BigEndian.Uint32(data[4:8]),
		Marker:      data[1]&0x80 != 0,
		Payload:     data[offset:end],
	}, nil
}

type AccessUnit struct {
	PTS   uint64 // unwrapped relative 90 kHz clock; the TS muxer writes 33 bits
	NALUs [][]byte
	IDR   bool
	SPS   []byte
	PPS   []byte
}

type Depacketizer struct {
	PayloadType byte
	lastSeq     uint16
	hasSeq      bool
	lastTS      uint32
	baseTS      uint64
	wraps       uint64
	hasTS       bool
	currentTS   uint32
	currentPTS  uint64
	current     [][]byte
	fu          []byte
	waitIDR     bool
	sps         []byte
	pps         []byte
}

func New(payloadType byte, sps, pps []byte) *Depacketizer {
	return &Depacketizer{PayloadType: payloadType, sps: append([]byte(nil), sps...), pps: append([]byte(nil), pps...), waitIDR: true}
}

// Push may complete an access unit on either an RTP marker or a timestamp change.
// After packet loss it discards incomplete data until the next IDR.
func (d *Depacketizer) Push(data []byte) ([]AccessUnit, error) {
	p, err := ParsePacket(data)
	if err != nil {
		return nil, err
	}
	if p.PayloadType != d.PayloadType {
		return nil, nil
	}
	if d.hasSeq && p.Sequence != d.lastSeq+1 {
		d.current = nil
		d.fu = nil
		d.waitIDR = true
	}
	d.lastSeq, d.hasSeq = p.Sequence, true
	var completed []AccessUnit
	if d.hasTS && p.Timestamp != d.currentTS {
		if au, ok := d.finish(); ok {
			completed = append(completed, au)
		}
	}
	if !d.hasTS || p.Timestamp != d.currentTS {
		d.currentTS = p.Timestamp
		d.currentPTS = d.timestamp(p.Timestamp)
	}
	if err := d.addPayload(p.Payload); err != nil {
		d.current = nil
		d.fu = nil
		d.waitIDR = true
		return completed, err
	}
	if p.Marker {
		if d.fu != nil {
			d.current = nil
			d.fu = nil
			d.waitIDR = true
		} else if au, ok := d.finish(); ok {
			completed = append(completed, au)
		}
	}
	return completed, nil
}

func (d *Depacketizer) timestamp(ts uint32) uint64 {
	if d.hasTS && ts < d.lastTS && d.lastTS-ts > 1<<31 {
		d.wraps += 1 << 32
	}
	extended := d.wraps + uint64(ts)
	if !d.hasTS {
		d.baseTS = extended
	}
	d.lastTS, d.hasTS = ts, true
	if extended < d.baseTS {
		return 0
	}
	return extended - d.baseTS
}

func (d *Depacketizer) addPayload(payload []byte) error {
	if len(payload) == 0 {
		return errors.New("h264: empty RTP payload")
	}
	switch typ := payload[0] & 0x1f; {
	case typ >= 1 && typ <= 23:
		d.addNAL(payload)
	case typ == 24: // STAP-A
		for rest := payload[1:]; len(rest) > 0; {
			if len(rest) < 2 {
				return errors.New("h264: truncated STAP-A length")
			}
			n := int(binary.BigEndian.Uint16(rest[:2]))
			rest = rest[2:]
			if n == 0 || n > len(rest) {
				return errors.New("h264: invalid STAP-A NAL length")
			}
			d.addNAL(rest[:n])
			rest = rest[n:]
		}
	case typ == 28: // FU-A
		if len(payload) < 3 {
			return errors.New("h264: truncated FU-A")
		}
		start, end := payload[1]&0x80 != 0, payload[1]&0x40 != 0
		if start {
			if end {
				return errors.New("h264: invalid FU-A flags")
			}
			d.fu = []byte{payload[0]&0xe0 | payload[1]&0x1f}
		} else if d.fu == nil {
			return nil
		}
		d.fu = append(d.fu, payload[2:]...)
		if end {
			d.addNAL(d.fu)
			d.fu = nil
		}
	default: // Other packetization modes are outside the initial scope.
	}
	return nil
}

func (d *Depacketizer) addNAL(nal []byte) {
	copyNAL := append([]byte(nil), nal...)
	switch nal[0] & 0x1f {
	case 7:
		d.sps = copyNAL
	case 8:
		d.pps = copyNAL
	}
	d.current = append(d.current, copyNAL)
}

func (d *Depacketizer) finish() (AccessUnit, bool) {
	if d.fu != nil {
		d.current = nil
		d.fu = nil
		d.waitIDR = true
		return AccessUnit{}, false
	}
	if len(d.current) == 0 {
		return AccessUnit{}, false
	}
	au := AccessUnit{PTS: d.currentPTS, NALUs: d.current, SPS: append([]byte(nil), d.sps...), PPS: append([]byte(nil), d.pps...)}
	d.current = nil
	for _, nal := range au.NALUs {
		if nal[0]&0x1f == 5 {
			au.IDR = true
			break
		}
	}
	if d.waitIDR && !au.IDR {
		return AccessUnit{}, false
	}
	if au.IDR {
		d.waitIDR = false
	}
	return au, true
}

// Loss may be used by callers that detect a dropped interleaved RTP packet.
func (d *Depacketizer) Loss() {
	d.current, d.fu = nil, nil
	d.waitIDR = true
}

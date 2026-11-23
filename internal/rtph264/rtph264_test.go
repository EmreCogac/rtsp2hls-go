package rtph264

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func rtp(seq uint16, ts uint32, marker bool, payload []byte) []byte {
	b := make([]byte, 12)
	b[0], b[1] = 0x80, 96
	if marker {
		b[1] |= 0x80
	}
	binary.BigEndian.PutUint16(b[2:4], seq)
	binary.BigEndian.PutUint32(b[4:8], ts)
	return append(b, payload...)
}

func TestParsePacketFields(t *testing.T) {
	p := rtp(42, 1234, true, []byte{0x65, 1})
	p[0] = 0xb1 // padding, extension, one CSRC
	withFields := append(append(append([]byte{}, p[:12]...), 0, 0, 0, 1), 0xbe, 0xde, 0, 1, 1, 2, 3, 4)
	withFields = append(withFields, p[12:]...)
	withFields = append(withFields, 0, 2)
	got, err := ParsePacket(withFields)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sequence != 42 || got.Timestamp != 1234 || !got.Marker || !bytes.Equal(got.Payload, []byte{0x65, 1}) {
		t.Fatalf("unexpected RTP packet: %+v", got)
	}
}

func TestSTAPAAndFUA(t *testing.T) {
	d := New(96, nil, nil)
	stap := []byte{24, 0, 2, 0x67, 1, 0, 2, 0x68, 2, 0, 2, 0x65, 3}
	aus, err := d.Push(rtp(1, 90000, true, stap))
	if err != nil || len(aus) != 1 || !aus[0].IDR || len(aus[0].NALUs) != 3 {
		t.Fatalf("STAP-A: %+v, %v", aus, err)
	}
	if !bytes.Equal(aus[0].SPS, []byte{0x67, 1}) || !bytes.Equal(aus[0].PPS, []byte{0x68, 2}) {
		t.Fatalf("parameter sets: %+v", aus[0])
	}
	_, err = d.Push(rtp(2, 180000, false, []byte{0x7c, 0x85, 10, 11}))
	if err != nil {
		t.Fatal(err)
	}
	aus, err = d.Push(rtp(3, 180000, true, []byte{0x7c, 0x45, 12, 13}))
	if err != nil || len(aus) != 1 || !bytes.Equal(aus[0].NALUs[0], []byte{0x65, 10, 11, 12, 13}) || aus[0].PTS != 90000 {
		t.Fatalf("FU-A: %+v, %v", aus, err)
	}
}

func TestPacketLossWaitsForIDR(t *testing.T) {
	d := New(96, nil, nil)
	d.Push(rtp(1, 0, true, []byte{0x65, 1}))
	d.Push(rtp(2, 90000, false, []byte{0x7c, 0x81, 1}))
	aus, err := d.Push(rtp(4, 90000, true, []byte{0x7c, 0x41, 2}))
	if err != nil || len(aus) != 0 {
		t.Fatalf("lost FU-A should be dropped: %+v, %v", aus, err)
	}
	aus, _ = d.Push(rtp(5, 180000, true, []byte{0x41, 3}))
	if len(aus) != 0 {
		t.Fatalf("P frame after loss should be dropped: %+v", aus)
	}
	aus, _ = d.Push(rtp(6, 270000, true, []byte{0x65, 4}))
	if len(aus) != 1 || !aus[0].IDR {
		t.Fatalf("IDR should recover: %+v", aus)
	}
}

func TestTimestampWrap(t *testing.T) {
	d := New(96, nil, nil)
	d.Push(rtp(1, 0xfffffff0, true, []byte{0x65, 1}))
	aus, err := d.Push(rtp(2, 0x20, true, []byte{0x41, 2}))
	if err != nil || len(aus) != 1 || aus[0].PTS != 0x30 {
		t.Fatalf("timestamp wrap: %+v, %v", aus, err)
	}
}

func TestTimestampChangeEndsUnit(t *testing.T) {
	d := New(96, nil, nil)
	d.Push(rtp(1, 0, false, []byte{0x65, 1}))
	aus, err := d.Push(rtp(2, 3000, false, []byte{0x41, 2}))
	if err != nil || len(aus) != 1 || !aus[0].IDR {
		t.Fatalf("timestamp boundary: %+v, %v", aus, err)
	}
}

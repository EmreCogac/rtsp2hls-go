package sdp

import (
	"bytes"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	body := "v=0\r\na=control:*\r\nm=audio 0 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\nm=video 0 RTP/AVP 96 97\r\na=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=Z0IAHg==,aM4G4g==\r\na=control:trackID=1\r\n"
	d, err := Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if d.Control != "*" || d.Video.Control != "trackID=1" || d.Video.PayloadType != 96 {
		t.Fatalf("unexpected description: %+v", d)
	}
	if !bytes.Equal(d.Video.SPS, []byte{0x67, 0x42, 0, 0x1e}) || len(d.Video.PPS) == 0 {
		t.Fatalf("parameter sets not decoded: %+v", d.Video)
	}
}

func TestNoH264(t *testing.T) {
	_, err := Parse([]byte("m=video 0 RTP/AVP 96\na=rtpmap:96 H265/90000\n"))
	if err == nil || !strings.Contains(err.Error(), "H.264") {
		t.Fatalf("expected H.264 error, got %v", err)
	}
}

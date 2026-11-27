package rtsp2hls

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRTSPToHLS(t *testing.T) {
	url, teardown, serverDone := mockRTSP(t, false, false)
	s := newTestStream(t, func(c *Config) {
		c.RTSPURL = url
		c.Username, c.Password = "admin", "p@ss word"
		c.ListSize = 6
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()
	var playlist []byte
	for {
		playlist, _ = os.ReadFile(filepath.Join(s.Dir(), PlaylistName))
		if strings.Count(string(playlist), "#EXTINF:1.000,") >= 2 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Start exited before HLS was written: %v", err)
		case <-ctx.Done():
			t.Fatalf("HLS was not written: %s", playlist)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if !strings.Contains(string(playlist), "#EXT-X-TARGETDURATION:1") {
		t.Fatalf("wrong target duration: %s", playlist)
	}
	segments, err := filepath.Glob(filepath.Join(s.Dir(), "*.ts"))
	if err != nil || len(segments) < 2 {
		t.Fatalf("segments: %v, %v", segments, err)
	}
	for _, path := range segments {
		data, err := os.ReadFile(path)
		if err != nil || len(data)%188 != 0 || len(data) == 0 || data[0] != 0x47 {
			t.Fatalf("invalid TS segment %s: %v", path, err)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start after cancellation: %v", err)
	}
	select {
	case <-teardown:
	case <-time.After(2 * time.Second):
		t.Fatal("TEARDOWN was not sent")
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
	// The same Stream must preserve sequence and signal a decoding reset.
	url2, _, serverDone2 := mockRTSP(t, true, false)
	s.cfg.RTSPURL = url2
	if err := s.Start(context.Background()); err == nil {
		t.Fatal("expected connection loss")
	}
	if err := <-serverDone2; err != nil {
		t.Fatal(err)
	}
	playlist, err = os.ReadFile(filepath.Join(s.Dir(), PlaylistName))
	if err != nil || !strings.Contains(string(playlist), "#EXT-X-DISCONTINUITY") {
		t.Fatalf("reconnection lacks discontinuity: %s, %v", playlist, err)
	}
}

func TestNoH264AndRedactedError(t *testing.T) {
	url, _, serverDone := mockRTSP(t, false, true)
	s := newTestStream(t, func(c *Config) {
		c.RTSPURL = strings.Replace(url, "rtsp://", "rtsp://admin:p%40ss%20word@", 1)
	})
	err := s.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "H.264") || strings.Contains(err.Error(), "p@ss") || strings.Contains(err.Error(), "p%40ss") {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
}

func mockRTSP(t *testing.T, drop, noH264 bool) (string, <-chan struct{}, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	teardown := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { done <- serveMockRTSP(listener, teardown, drop, noH264) }()
	return "rtsp://" + listener.Addr().String() + "/live", teardown, done
}

func serveMockRTSP(listener net.Listener, teardown chan<- struct{}, drop, noH264 bool) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	r := bufio.NewReader(conn)
	authorized := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			if noH264 && errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		fields := strings.Fields(line)
		if len(fields) != 3 || strings.Contains(fields[1], "@") || strings.Contains(line, "p@ss") || strings.Contains(line, "p%40ss") {
			return fmt.Errorf("invalid or credential-bearing request line")
		}
		h, err := textproto.NewReader(r).ReadMIMEHeader()
		if err != nil {
			return err
		}
		if h.Get("Authorization") != "" {
			authorized = strings.HasPrefix(h.Get("Authorization"), "Digest ") && strings.Contains(h.Get("Authorization"), `username="admin"`)
		}
		if !authorized {
			if err := mockResponse(conn, h.Get("CSeq"), "401 Unauthorized", map[string]string{"WWW-Authenticate": `Digest realm="camera", nonce="abcdef", qop="auth"`}, ""); err != nil {
				return err
			}
			continue
		}
		switch fields[0] {
		case "OPTIONS":
			err = mockResponse(conn, h.Get("CSeq"), "200 OK", nil, "")
		case "DESCRIBE":
			base := "rtsp://" + listener.Addr().String() + "/live/"
			body := "v=0\r\na=control:*\r\nm=audio 0 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=Z0IAHg==,aM4G4g==\r\na=control:trackID=1\r\n"
			if noH264 {
				body = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\n"
			}
			err = mockResponse(conn, h.Get("CSeq"), "200 OK", map[string]string{"Content-Base": base, "Content-Type": "application/sdp"}, body)
			if noH264 {
				return err
			}
		case "SETUP":
			if !strings.HasSuffix(fields[1], "/live/trackID=1") || !strings.Contains(h.Get("Transport"), "RTP/AVP/TCP") {
				return fmt.Errorf("wrong SETUP URI or transport")
			}
			err = mockResponse(conn, h.Get("CSeq"), "200 OK", map[string]string{"Session": "1234;timeout=60", "Transport": "RTP/AVP/TCP;unicast;interleaved=0-1"}, "")
		case "PLAY":
			if h.Get("Session") != "1234" {
				return fmt.Errorf("PLAY lacks session")
			}
			if err = mockResponse(conn, h.Get("CSeq"), "200 OK", nil, ""); err == nil {
				err = mockFrames(conn)
			}
			if drop {
				return err
			}
		case "TEARDOWN":
			teardown <- struct{}{}
			return mockResponse(conn, h.Get("CSeq"), "200 OK", nil, "")
		case "GET_PARAMETER":
			err = mockResponse(conn, h.Get("CSeq"), "405 Method Not Allowed", nil, "")
		default:
			return fmt.Errorf("unexpected RTSP method %s", fields[0])
		}
		if err != nil {
			return err
		}
	}
}

func mockResponse(w io.Writer, cseq, status string, headers map[string]string, body string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "RTSP/1.0 %s\r\nCSeq: %s\r\nContent-Length: %d\r\n", status, cseq, len(body))
	for k, v := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	_, err := io.WriteString(w, b.String())
	return err
}

func mockFrames(w io.Writer) error {
	packets := []struct {
		seq     uint16
		ts      uint32
		marker  bool
		payload []byte
	}{
		{1, 0, true, []byte{24, 0, 2, 0x67, 1, 0, 2, 0x68, 2, 0, 2, 0x65, 3}},
		{2, 45000, true, []byte{0x41, 1}},
		{3, 90000, false, []byte{0x7c, 0x85, 1, 2}},
		{4, 90000, true, []byte{0x7c, 0x45, 3, 4}},
		{5, 135000, true, []byte{0x41, 2}},
		{6, 180000, true, []byte{0x65, 4}},
	}
	for _, p := range packets {
		rtp := make([]byte, 12)
		rtp[0], rtp[1] = 0x80, 96
		if p.marker {
			rtp[1] |= 0x80
		}
		binary.BigEndian.PutUint16(rtp[2:4], p.seq)
		binary.BigEndian.PutUint32(rtp[4:8], p.ts)
		rtp = append(rtp, p.payload...)
		frame := []byte{'$', 0, byte(len(rtp) >> 8), byte(len(rtp))}
		frame = append(frame, rtp...)
		if _, err := w.Write(frame); err != nil {
			return err
		}
	}
	return nil
}

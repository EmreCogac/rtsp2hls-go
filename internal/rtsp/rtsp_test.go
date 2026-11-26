package rtsp

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestDigestRFC2617(t *testing.T) {
	got := digestResponse("Mufasa", "testrealm@host.com", "Circle Of Life", "GET", "/dir/index.html", "dcd98b7102dd2f0e8b11d0f600bfb0c093", "00000001", "0a4f113b", "auth")
	if got != "6629fae49393a05397450978507c4ef1" {
		t.Fatalf("Digest response = %s", got)
	}
	got = digestResponse("Mufasa", "testrealm@host.com", "CircleOfLife", "GET", "/dir/index.html", "dcd98b7102dd2f0e8b11d0f600bfb0c093", "", "", "")
	if got != "1949323746fe6a43ef61f9606e7febea" {
		t.Fatalf("Digest without qop = %s", got)
	}
}

func TestRTSPS(t *testing.T) {
	certServer := httptest.NewTLSServer(nil)
	certificate := certServer.TLS.Certificates[0]
	pool := x509.NewCertPool()
	pool.AddCert(certServer.Certificate())
	certServer.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		for _, want := range []string{"OPTIONS", "DESCRIBE", "SETUP", "PLAY"} {
			line, err := r.ReadString('\n')
			if err != nil {
				done <- err
				return
			}
			if !strings.HasPrefix(line, want+" ") {
				done <- fmt.Errorf("got %q, want %s", line, want)
				return
			}
			if want == "SETUP" && !strings.Contains(line, "/live/trackID=1") {
				done <- fmt.Errorf("wrong relative Content-Location resolution: %q", line)
				return
			}
			h, err := textproto.NewReader(r).ReadMIMEHeader()
			if err != nil {
				done <- err
				return
			}
			body := ""
			extra := ""
			switch want {
			case "DESCRIBE":
				body = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=1\r\n"
				extra = "Content-Location: /live/\r\n"
			case "SETUP":
				extra = "Session: secure;timeout=60\r\nTransport: RTP/AVP/TCP;unicast;interleaved=0-1\r\n"
			}
			_, err = io.WriteString(conn, fmt.Sprintf("RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Length: %d\r\n%s\r\n%s", h.Get("CSeq"), len(body), extra, body))
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	c, err := dial(context.Background(), "rtsps://"+listener.Addr().String()+"/live", "", "", &tls.Config{RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	if c.Video().PayloadType != 96 {
		t.Fatal("H.264 track not selected")
	}
	c.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestKeepaliveFallsBackToOptions(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	c := &Client{conn: client, reader: bufio.NewReader(client), playURL: "rtsp://camera/live", timeout: 2 * time.Second}
	methods := make(chan string, 3)
	serverRequestAnswered := make(chan bool, 1)
	go func() {
		r := bufio.NewReader(server)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			fields := strings.Fields(line)
			h, err := textproto.NewReader(r).ReadMIMEHeader()
			if err != nil {
				return
			}
			methods <- fields[0]
			status := "200 OK"
			if fields[0] == "GET_PARAMETER" {
				status = "405 Method Not Allowed"
			}
			fmt.Fprintf(server, "RTSP/1.0 %s\r\nCSeq: %s\r\nContent-Length: 0\r\n\r\n", status, h.Get("CSeq"))
			if fields[0] == "GET_PARAMETER" {
				fmt.Fprint(server, "ANNOUNCE rtsp://camera/live RTSP/1.0\r\nCSeq: 77\r\nContent-Length: 0\r\n\r\n")
				answer, err := r.ReadString('\n')
				if err != nil {
					serverRequestAnswered <- false
					return
				}
				answerHeader, err := textproto.NewReader(r).ReadMIMEHeader()
				serverRequestAnswered <- err == nil && strings.HasPrefix(answer, "RTSP/1.0 200") && answerHeader.Get("CSeq") == "77"
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Read(ctx, func([]byte) error { return nil }) }()
	for _, want := range []string{"GET_PARAMETER", "OPTIONS"} {
		select {
		case got := <-methods:
			if got != want {
				t.Fatalf("keepalive = %s, want %s", got, want)
			}
		case <-ctx.Done():
			t.Fatal("keepalive was not sent")
		}
	}
	if !<-serverRequestAnswered {
		t.Fatal("server RTSP request was not answered")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticationHeaders(t *testing.T) {
	a, err := newAuth([]string{`Digest realm="camera", nonce="abc", qop="auth,auth-int", opaque="xyz"`}, "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	h := a.header("DESCRIBE", "rtsp://camera/stream")
	for _, part := range []string{`username="admin"`, `qop=auth`, `nc=00000001`, `opaque="xyz"`} {
		if !strings.Contains(h, part) {
			t.Fatalf("Digest header lacks %s: %s", part, h)
		}
	}
	a, err = newAuth([]string{`Basic realm="camera"`}, "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if a.header("OPTIONS", "rtsp://camera/stream") != "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:secret")) {
		t.Fatal("Basic credentials incorrect")
	}
	a, err = newAuth([]string{`Basic realm="fallback", Digest realm="camera", nonce="abc", qop="auth"`}, "admin", "secret")
	if err != nil || a.scheme != "Digest" {
		t.Fatalf("combined challenge should prefer Digest: %v, %v", a, err)
	}
}

func TestControlURLAndSession(t *testing.T) {
	got, err := resolveControl("rtsp://cam.example/live/", "trackID=1")
	if err != nil || got != "rtsp://cam.example/live/trackID=1" {
		t.Fatalf("relative control = %q, %v", got, err)
	}
	got, err = resolveControl("rtsp://cam.example/live/", "rtsp://name:pass@cam.example/other")
	if err != nil || got != "rtsp://cam.example/other" {
		t.Fatalf("absolute control = %q, %v", got, err)
	}
	c := &Client{timeout: 60 * time.Second}
	h := textproto.MIMEHeader{"Session": {"abc;timeout=4"}, "Transport": {"RTP/AVP/TCP;unicast;interleaved=2-3"}}
	if err := c.parseSetup(h); err != nil {
		t.Fatal(err)
	}
	if c.session != "abc" || c.timeout != 4*time.Second || c.rtpChannel != 2 {
		t.Fatalf("SETUP fields: session=%q timeout=%v channel=%d", c.session, c.timeout, c.rtpChannel)
	}
}

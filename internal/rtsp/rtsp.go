// Package rtsp implements the RTSP 1.0 subset needed for interleaved H.264.
package rtsp

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EmreCogac/Rstp-to-hls-stream-go/internal/sdp"
)

const (
	requestTimeout = 10 * time.Second
	rtpTimeout     = 10 * time.Second
	maxBody        = 1 << 20
)

type Client struct {
	conn       net.Conn
	reader     *bufio.Reader
	requestURL string
	playURL    string
	user       string
	pass       string
	auth       *authState
	cseq       int
	session    string
	timeout    time.Duration
	rtpChannel byte
	video      sdp.Video
	mu         sync.Mutex
	closeOnce  sync.Once
}

type response struct {
	status int
	header textproto.MIMEHeader
	body   []byte
}

// Dial performs OPTIONS, DESCRIBE, SETUP and PLAY. The returned client must
// be closed to send TEARDOWN and release the connection.
func Dial(ctx context.Context, rawURL, username, password string) (*Client, error) {
	return dial(ctx, rawURL, username, password, nil)
}

func dial(ctx context.Context, rawURL, username, password string, tlsConfig *tls.Config) (*Client, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("rtsp: invalid URL: %w", err)
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		return nil, errors.New("rtsp: URL scheme must be rtsp or rtsps")
	}
	if u.Hostname() == "" {
		return nil, errors.New("rtsp: URL has no host")
	}
	if username == "" && password == "" && u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	u.User = nil
	u.Fragment = ""
	port := u.Port()
	if port == "" {
		port = "554"
		if u.Scheme == "rtsps" {
			port = "322"
		}
	}
	address := net.JoinHostPort(u.Hostname(), port)
	var conn net.Conn
	if u.Scheme == "rtsps" {
		if tlsConfig == nil {
			tlsConfig = &tls.Config{}
		} else {
			tlsConfig = tlsConfig.Clone()
		}
		if tlsConfig.ServerName == "" {
			tlsConfig.ServerName = u.Hostname()
		}
		conn, err = (&tls.Dialer{NetDialer: &net.Dialer{Timeout: requestTimeout}, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = (&net.Dialer{Timeout: requestTimeout}).DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return nil, fmt.Errorf("rtsp: connect: %w", err)
	}
	c := &Client{conn: conn, reader: bufio.NewReader(conn), requestURL: u.String(), user: username, pass: password, timeout: 60 * time.Second}
	stop := context.AfterFunc(ctx, func() { c.conn.SetDeadline(time.Now()) })
	defer stop()
	success := false
	defer func() {
		if !success {
			conn.Close()
		}
	}()
	if _, err = c.request(ctx, "OPTIONS", c.requestURL, nil); err != nil {
		return nil, err
	}
	var described response
	if described, err = c.request(ctx, "DESCRIBE", c.requestURL, map[string]string{"Accept": "application/sdp"}); err != nil {
		return nil, err
	}
	description, parseErr := sdp.Parse(described.body)
	if parseErr != nil {
		return nil, parseErr
	}
	c.video = description.Video
	base := described.header.Get("Content-Base")
	if base == "" {
		base = described.header.Get("Content-Location")
	}
	if base == "" {
		base = c.requestURL
	} else {
		baseURL, parseErr := url.Parse(c.requestURL)
		baseRef, refErr := url.Parse(base)
		if parseErr != nil || refErr != nil {
			return nil, errors.New("rtsp: invalid SDP base URL")
		}
		base = baseURL.ResolveReference(baseRef).String()
	}
	c.playURL = c.requestURL
	if description.Control != "" && description.Control != "*" {
		if c.playURL, err = resolveControl(base, description.Control); err != nil {
			return nil, err
		}
	}
	trackURL := c.playURL
	if description.Video.Control != "" && description.Video.Control != "*" {
		if trackURL, err = resolveControl(base, description.Video.Control); err != nil {
			return nil, err
		}
	}
	var setup response
	if setup, err = c.request(ctx, "SETUP", trackURL, map[string]string{"Transport": "RTP/AVP/TCP;unicast;interleaved=0-1"}); err != nil {
		return nil, err
	}
	if err = c.parseSetup(setup.header); err != nil {
		return nil, err
	}
	if _, err = c.request(ctx, "PLAY", c.playURL, nil); err != nil {
		return nil, err
	}
	success = true
	return c, nil
}

func (c *Client) Video() sdp.Video { return c.video }

func resolveControl(base, control string) (string, error) {
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("rtsp: invalid control base: %w", err)
	}
	rel, err := url.Parse(control)
	if err != nil {
		return "", fmt.Errorf("rtsp: invalid control URL: %w", err)
	}
	resolved := baseURL.ResolveReference(rel)
	resolved.User = nil
	return resolved.String(), nil
}

func (c *Client) parseSetup(h textproto.MIMEHeader) error {
	session := strings.Split(h.Get("Session"), ";")
	c.session = strings.TrimSpace(session[0])
	if c.session == "" {
		return errors.New("rtsp: SETUP response lacks Session")
	}
	for _, p := range session[1:] {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(strings.ToLower(p), "timeout=") {
			if n, err := strconv.Atoi(strings.TrimSpace(p[8:])); err == nil && n > 0 {
				c.timeout = time.Duration(n) * time.Second
			}
		}
	}
	transport := strings.ToLower(h.Get("Transport"))
	if !strings.Contains(transport, "rtp/avp/tcp") {
		return errors.New("rtsp: server did not accept interleaved TCP")
	}
	for _, item := range strings.Split(transport, ";") {
		item = strings.TrimSpace(item)
		if strings.HasPrefix(item, "interleaved=") {
			parts := strings.SplitN(strings.TrimPrefix(item, "interleaved="), "-", 2)
			if len(parts) == 2 {
				if n, err := strconv.Atoi(parts[0]); err == nil && n >= 0 && n <= 255 {
					c.rtpChannel = byte(n)
					return nil
				}
			}
			return errors.New("rtsp: invalid interleaved channels")
		}
	}
	return errors.New("rtsp: SETUP response lacks interleaved channels")
}

func (c *Client) request(ctx context.Context, method, uri string, headers map[string]string) (response, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return response{}, err
		}
		deadline := time.Now().Add(requestTimeout)
		if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
		if err := c.conn.SetDeadline(deadline); err != nil {
			return response{}, err
		}
		if err := c.send(method, uri, headers); err != nil {
			return response{}, fmt.Errorf("rtsp: %s write: %w", method, err)
		}
		res, err := c.readResponse()
		if err != nil {
			return response{}, fmt.Errorf("rtsp: %s read: %w", method, err)
		}
		if res.header.Get("CSeq") != strconv.Itoa(c.cseq) {
			return response{}, fmt.Errorf("rtsp: %s response has wrong CSeq", method)
		}
		if res.status == 401 && attempt == 0 {
			c.auth, err = newAuth(res.header.Values("WWW-Authenticate"), c.user, c.pass)
			if err != nil {
				return response{}, err
			}
			continue
		}
		if res.status < 200 || res.status >= 300 {
			return response{}, fmt.Errorf("rtsp: %s returned status %d", method, res.status)
		}
		c.conn.SetDeadline(time.Time{})
		return res, nil
	}
	return response{}, errors.New("rtsp: authentication failed")
}

func (c *Client) send(method, uri string, headers map[string]string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cseq++
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: rtsp2hls\r\n", method, uri, c.cseq)
	if c.session != "" {
		fmt.Fprintf(&b, "Session: %s\r\n", c.session)
	}
	if c.auth != nil {
		fmt.Fprintf(&b, "Authorization: %s\r\n", c.auth.header(method, uri))
	}
	for key, value := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", key, value)
	}
	b.WriteString("Content-Length: 0\r\n\r\n")
	_, err := io.WriteString(c.conn, b.String())
	return err
}

func (c *Client) readResponse() (response, error) {
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return response{}, err
	}
	parts := strings.Fields(line)
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "RTSP/") {
		return response{}, errors.New("rtsp: malformed response")
	}
	status, err := strconv.Atoi(parts[1])
	if err != nil {
		return response{}, errors.New("rtsp: invalid status")
	}
	header, err := textproto.NewReader(c.reader).ReadMIMEHeader()
	if err != nil {
		return response{}, err
	}
	length, err := bodyLength(header)
	if err != nil {
		return response{}, err
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(c.reader, body); err != nil {
		return response{}, err
	}
	return response{status: status, header: header, body: body}, nil
}

func bodyLength(h textproto.MIMEHeader) (int, error) {
	if h.Get("Content-Length") == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(h.Get("Content-Length"))
	if err != nil || n < 0 || n > maxBody {
		return 0, errors.New("rtsp: invalid Content-Length")
	}
	return n, nil
}

// Read consumes interleaved RTP until the source fails or ctx is cancelled.
func (c *Client) Read(ctx context.Context, onRTP func([]byte) error) error {
	stop := context.AfterFunc(ctx, func() { c.conn.SetReadDeadline(time.Now()) })
	defer stop()
	lastRTP := time.Now()
	interval := c.timeout / 2
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	nextKeepalive := time.Now().Add(interval)
	useOptions := false
	for {
		if ctx.Err() != nil {
			return nil
		}
		now := time.Now()
		if !now.Before(nextKeepalive) {
			method := "GET_PARAMETER"
			if useOptions {
				method = "OPTIONS"
			}
			if err := c.conn.SetWriteDeadline(now.Add(requestTimeout)); err != nil {
				return err
			}
			if err := c.send(method, c.playURL, nil); err != nil {
				return fmt.Errorf("rtsp: keepalive: %w", err)
			}
			nextKeepalive = now.Add(interval)
		}
		deadline := lastRTP.Add(rtpTimeout)
		if nextKeepalive.Before(deadline) {
			deadline = nextKeepalive
		}
		if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
		if err := c.conn.SetReadDeadline(deadline); err != nil {
			return err
		}
		first, err := c.reader.ReadByte()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if !time.Now().Before(lastRTP.Add(rtpTimeout)) {
					return errors.New("rtsp: no RTP received for 10 seconds")
				}
				continue
			}
			return fmt.Errorf("rtsp: stream read: %w", err)
		}
		if first == '$' {
			if err := c.conn.SetReadDeadline(time.Now().Add(rtpTimeout)); err != nil {
				return err
			}
			var frameHeader [3]byte
			if _, err := io.ReadFull(c.reader, frameHeader[:]); err != nil {
				return fmt.Errorf("rtsp: interleaved header: %w", err)
			}
			length := int(binary.BigEndian.Uint16(frameHeader[1:]))
			payload := make([]byte, length)
			if _, err := io.ReadFull(c.reader, payload); err != nil {
				return fmt.Errorf("rtsp: interleaved payload: %w", err)
			}
			if frameHeader[0] == c.rtpChannel {
				lastRTP = time.Now()
				if err := onRTP(payload); err != nil {
					return err
				}
			}
			continue
		}
		if err := c.conn.SetReadDeadline(time.Now().Add(requestTimeout)); err != nil {
			return err
		}
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("rtsp: control message: %w", err)
		}
		startLine := string(first) + line
		header, err := textproto.NewReader(c.reader).ReadMIMEHeader()
		if err != nil {
			return fmt.Errorf("rtsp: control headers: %w", err)
		}
		length, err := bodyLength(header)
		if err != nil {
			return err
		}
		if _, err := io.CopyN(io.Discard, c.reader, int64(length)); err != nil {
			return err
		}
		if strings.HasPrefix(startLine, "RTSP/") {
			fields := strings.Fields(startLine)
			if len(fields) >= 2 && (fields[1] == "405" || fields[1] == "501") {
				useOptions = true
			}
		} else if seq := header.Get("CSeq"); seq != "" {
			c.mu.Lock()
			_ = c.conn.SetWriteDeadline(time.Now().Add(requestTimeout))
			_, err = fmt.Fprintf(c.conn, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Length: 0\r\n\r\n", seq)
			c.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
}

// Close sends TEARDOWN when a session exists, then closes the connection.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		if c.session != "" {
			c.conn.SetWriteDeadline(time.Now().Add(time.Second))
			_ = c.send("TEARDOWN", c.playURL, nil)
		}
		c.conn.Close()
	})
}

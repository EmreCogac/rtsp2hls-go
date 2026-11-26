package rtsp

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

type authState struct {
	scheme string
	params map[string]string
	user   string
	pass   string
	nc     uint32
	cnonce string
}

func newAuth(challenges []string, user, pass string) (*authState, error) {
	if user == "" && pass == "" {
		return nil, fmt.Errorf("rtsp: authentication required")
	}
	var basic, digest string
	for _, value := range challenges {
		value = strings.TrimSpace(value)
		lower := strings.ToLower(value)
		if i := strings.Index(lower, "digest "); i >= 0 {
			digest = value[i+7:]
		}
		if i := strings.Index(lower, "basic "); i >= 0 {
			basic = value[i+6:]
		}
	}
	if digest != "" {
		params := parseParams(digest)
		if params["realm"] == "" || params["nonce"] == "" {
			return nil, fmt.Errorf("rtsp: incomplete Digest challenge")
		}
		if algorithm := params["algorithm"]; algorithm != "" && !strings.EqualFold(algorithm, "MD5") {
			return nil, fmt.Errorf("rtsp: unsupported Digest algorithm")
		}
		if qops := params["qop"]; qops != "" {
			found := false
			for _, q := range strings.Split(qops, ",") {
				if strings.TrimSpace(q) == "auth" {
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("rtsp: unsupported Digest qop")
			}
		}
		var nonce [8]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		return &authState{scheme: "Digest", params: params, user: user, pass: pass, cnonce: hex.EncodeToString(nonce[:])}, nil
	}
	if basic != "" {
		return &authState{scheme: "Basic", user: user, pass: pass}, nil
	}
	return nil, fmt.Errorf("rtsp: unsupported authentication challenge")
}

func (a *authState) header(method, uri string) string {
	if a.scheme == "Basic" {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(a.user+":"+a.pass))
	}
	a.nc++
	nc := fmt.Sprintf("%08x", a.nc)
	qop := ""
	if a.params["qop"] != "" {
		qop = "auth"
	}
	response := digestResponse(a.user, a.params["realm"], a.pass, method, uri, a.params["nonce"], nc, a.cnonce, qop)
	fields := []string{
		"username=" + quote(a.user),
		"realm=" + quote(a.params["realm"]),
		"nonce=" + quote(a.params["nonce"]),
		"uri=" + quote(uri),
		"response=" + quote(response),
	}
	if a.params["opaque"] != "" {
		fields = append(fields, "opaque="+quote(a.params["opaque"]))
	}
	if qop != "" {
		fields = append(fields, "qop=auth", "nc="+nc, "cnonce="+quote(a.cnonce))
	}
	return "Digest " + strings.Join(fields, ", ")
}

func digestResponse(user, realm, pass, method, uri, nonce, nc, cnonce, qop string) string {
	ha1 := md5hex(user + ":" + realm + ":" + pass)
	ha2 := md5hex(method + ":" + uri)
	if qop == "" {
		return md5hex(ha1 + ":" + nonce + ":" + ha2)
	}
	return md5hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2)
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func parseParams(s string) map[string]string {
	params := make(map[string]string)
	for len(s) > 0 {
		s = strings.TrimLeft(s, " ,\t")
		if s == "" {
			break
		}
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		s = strings.TrimLeft(s[eq+1:], " \t")
		var value string
		if strings.HasPrefix(s, `"`) {
			s = s[1:]
			var b strings.Builder
			for len(s) > 0 {
				if s[0] == '"' {
					s = s[1:]
					break
				}
				if s[0] == '\\' && len(s) > 1 {
					s = s[1:]
				}
				b.WriteByte(s[0])
				s = s[1:]
			}
			value = b.String()
		} else {
			end := strings.IndexByte(s, ',')
			if end < 0 {
				end = len(s)
			}
			value = strings.TrimSpace(s[:end])
			s = s[end:]
		}
		params[key] = value
		if comma := strings.IndexByte(s, ','); comma >= 0 {
			s = s[comma+1:]
		} else {
			break
		}
	}
	return params
}

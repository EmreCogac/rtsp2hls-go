// Package sdp parses the H.264 fields needed from an RTSP SDP description.
package sdp

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Video struct {
	PayloadType byte
	Control     string
	SPS         []byte
	PPS         []byte
}

type Description struct {
	Control string
	Video   Video
}

type media struct {
	kind    string
	formats map[int]bool
	control string
	rtpmap  map[int]string
	fmtp    map[int]string
}

// Parse selects the first H.264/90000 video track. Audio tracks are ignored.
func Parse(body []byte) (Description, error) {
	var result Description
	var sections []*media
	var current *media
	for _, raw := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "m="):
			fields := strings.Fields(strings.TrimPrefix(line, "m="))
			if len(fields) < 4 {
				return Description{}, errors.New("sdp: invalid media line")
			}
			current = &media{kind: fields[0], formats: make(map[int]bool), rtpmap: make(map[int]string), fmtp: make(map[int]string)}
			for _, f := range fields[3:] {
				if n, err := strconv.Atoi(f); err == nil && n >= 0 && n <= 127 {
					current.formats[n] = true
				}
			}
			sections = append(sections, current)
		case strings.HasPrefix(line, "a=control:"):
			v := strings.TrimSpace(strings.TrimPrefix(line, "a=control:"))
			if current == nil {
				result.Control = v
			} else {
				current.control = v
			}
		case strings.HasPrefix(line, "a=rtpmap:") && current != nil:
			fields := strings.Fields(strings.TrimPrefix(line, "a=rtpmap:"))
			if len(fields) == 2 {
				if n, err := strconv.Atoi(fields[0]); err == nil {
					current.rtpmap[n] = fields[1]
				}
			}
		case strings.HasPrefix(line, "a=fmtp:") && current != nil:
			fields := strings.SplitN(strings.TrimPrefix(line, "a=fmtp:"), " ", 2)
			if len(fields) == 2 {
				if n, err := strconv.Atoi(fields[0]); err == nil {
					current.fmtp[n] = fields[1]
				}
			}
		}
	}
	for _, section := range sections {
		if section.kind != "video" {
			continue
		}
		for pt := 0; pt <= 127; pt++ {
			if !section.formats[pt] || !strings.EqualFold(section.rtpmap[pt], "H264/90000") {
				continue
			}
			result.Video = Video{PayloadType: byte(pt), Control: section.control}
			for _, param := range strings.Split(section.fmtp[pt], ";") {
				param = strings.TrimSpace(param)
				if !strings.HasPrefix(strings.ToLower(param), "sprop-parameter-sets=") {
					continue
				}
				values := strings.SplitN(strings.SplitN(param, "=", 2)[1], ",", 2)
				if len(values) != 2 {
					return Description{}, errors.New("sdp: invalid sprop-parameter-sets")
				}
				var err error
				result.Video.SPS, err = base64.StdEncoding.DecodeString(strings.TrimSpace(values[0]))
				if err != nil {
					return Description{}, fmt.Errorf("sdp: invalid SPS: %w", err)
				}
				result.Video.PPS, err = base64.StdEncoding.DecodeString(strings.TrimSpace(values[1]))
				if err != nil {
					return Description{}, fmt.Errorf("sdp: invalid PPS: %w", err)
				}
			}
			return result, nil
		}
	}
	return Description{}, errors.New("sdp: no H.264/90000 video track")
}

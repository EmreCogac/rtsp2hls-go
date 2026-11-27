# Rstp-to-hls-stream-go

A small Go service that takes an RTSP camera stream, converts it to HLS with FFmpeg, and serves the playlist and segments over HTTP so it can be played in a browser.

## How it works

1. `ffmpeg` pulls the RTSP stream (TCP transport), re-encodes it with H.264 and writes an HLS playlist (`index.m3u8`, 10 second segments) to `/var/www/html/stream`.
2. A Gin server exposes the files under `GET /stream/*filename` with CORS enabled.

## Requirements

- Go 1.20+
- FFmpeg available on `PATH`
- A writable `/var/www/html/stream` directory

## Usage

Set your camera's RTSP URL in `main.go`, then:

```bash
go mod tidy
go run .
```

## Status

An early prototype. The RTSP URL and credentials in `main.go` are placeholders, the stream path is hard-coded, and the HTTP server still needs a `Run(...)` call before it listens. Moving these to environment variables is the obvious next step.

# rtsp2hls-go

[![Go Reference](https://pkg.go.dev/badge/github.com/EmreCogac/rtsp2hls-go.svg)](https://pkg.go.dev/github.com/EmreCogac/rtsp2hls-go)
[![CI](https://github.com/EmreCogac/rtsp2hls-go/actions/workflows/ci.yml/badge.svg)](https://github.com/EmreCogac/rtsp2hls-go/actions/workflows/ci.yml)

A Go library and CLI that reads an RTSP camera and serves HLS over HTTP. It
uses only the Go standard library; there is no external executable or module
dependency.
The Go package and CLI command are both named `rtsp2hls`.

> Türkçe: RTSP kamera yayınını HLS'e çevirip HTTP üzerinden sunan, yalnızca Go
> standart kütüphanesini kullanan kütüphane ve komut satırı aracı.

## Requirements and limits

- Go 1.21 or newer.
- H.264 video over RTSP/TCP or RTSPS/TLS. UDP and other video codecs are not
  supported. A source without H.264 returns an explicit error.
- Audio tracks are ignored. The H.264 stream is copied without re-encoding.
- B-frames are not supported: presentation and decoding timestamps are treated
  as equal (PTS = DTS).
- Segments start only on IDR frames. Set the camera's I-frame interval (GOP)
  close to the requested segment duration. For example, 25 fps and 4-second
  segments call for GOP 100. A longer GOP produces longer segments.
- Each stream needs its own output directory. The built-in HTTP handler has no
  authentication; use a reverse proxy or firewall for private streams.

## CLI

```sh
go install github.com/EmreCogac/rtsp2hls-go/cmd/rtsp2hls@latest

RTSP_PASS=secret rtsp2hls -url rtsp://192.168.1.10/stream1 -user admin -cors
# playlist: http://localhost:8080/index.m3u8
```

`RTSP_URL`, `RTSP_USER` and `RTSP_PASS` environment variables are also
supported. Run `rtsp2hls -h` for options (`-out`, `-addr`, `-segment`,
`-list-size`, `-cors`, `-v`). `-v` enables diagnostic logging.

## Library

```sh
go get github.com/EmreCogac/rtsp2hls-go
```

```go
s, err := rtsp2hls.New(rtsp2hls.Config{
	RTSPURL:   "rtsp://192.168.1.10/stream1",
	Username:  "admin",
	Password:  os.Getenv("RTSP_PASS"),
	OutputDir: "./hls",
})
if err != nil {
	log.Fatal(err)
}
log.Fatal(s.Serve(ctx, ":8080", rtsp2hls.CORS("*", s.Handler())))
// http://localhost:8080/index.m3u8
```

`Serve` runs the stream and HTTP server together. To use your own HTTP server,
call `go s.Run(ctx)` and mount `s.Handler()` on a route. `Run` retries failed
RTSP connections with exponential backoff from 1 to 30 seconds. `Start` runs
one connection and returns when it closes. Both preserve the playlist between
connections and add `#EXT-X-DISCONTINUITY` on reconnect. `Config.Logger` enables
diagnostics; `Config.OnError` receives each retry error.

| Option | Default | Notes |
|---|---:|---|
| `Transport` | `tcp` | The only supported value |
| `SegmentSeconds` | `4` | Actual cuts depend on IDR frames |
| `ListSize` | `6` | Old segments are removed; negative keeps all |

See [examples/basic](examples/basic) for a complete program.

## Playing the stream

```html
<video id="v" controls autoplay muted></video>
<script src="https://cdn.jsdelivr.net/npm/hls.js@1"></script>
<script>
  const hls = new Hls();
  hls.loadSource("http://localhost:8080/index.m3u8");
  hls.attachMedia(document.getElementById("v"));
</script>
```

Safari can play the playlist natively. Cross-origin pages need CORS (`-cors`
or `rtsp2hls.CORS`).

## Tests

`go test -race ./...` includes an in-process RTSP server that exercises Digest
authentication, interleaved RTP, HLS segmentation, reconnection, and TEARDOWN.

## License

[MIT](LICENSE)

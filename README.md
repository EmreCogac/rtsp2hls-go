# rtsp2hls

[![Go Reference](https://pkg.go.dev/badge/github.com/EmreCogac/Rstp-to-hls-stream-go.svg)](https://pkg.go.dev/github.com/EmreCogac/Rstp-to-hls-stream-go)
[![CI](https://github.com/EmreCogac/Rstp-to-hls-stream-go/actions/workflows/ci.yml/badge.svg)](https://github.com/EmreCogac/Rstp-to-hls-stream-go/actions/workflows/ci.yml)

Turn an RTSP camera stream into HLS that browsers can play. A small Go
library (and CLI) that drives [ffmpeg](https://ffmpeg.org) and serves the
result over HTTP. Standard library only, no other dependencies.

> Türkçe: RTSP kamera akışını ffmpeg ile HLS'e çevirip HTTP üzerinden sunan
> küçük bir Go kütüphanesi ve komut satırı aracı.

## Requirements

- Go 1.21+
- `ffmpeg` on `PATH` (or set `Config.FFmpegPath` / `-ffmpeg`)

## CLI

```sh
go install github.com/EmreCogac/Rstp-to-hls-stream-go/cmd/rtsp2hls@latest

RTSP_PASS=secret rtsp2hls -url rtsp://192.168.1.10/stream1 -user admin -cors
# playlist: http://localhost:8080/stream/index.m3u8
```

Prefer the `RTSP_URL`, `RTSP_USER` and `RTSP_PASS` environment variables over
flags: flag values are visible in the process list. Run `rtsp2hls -h` for all
options (`-out`, `-addr`, `-segment`, `-list-size`, `-codec`, `-ffmpeg`, `-cors`, `-v`).

## Library

```sh
go get github.com/EmreCogac/Rstp-to-hls-stream-go
```

All-in-one (ffmpeg + HTTP server, stops when `ctx` is cancelled):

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
```

Or embed it in your own server:

```go
go s.Run(ctx) // retries if ffmpeg exits; blocks until ctx is cancelled

mux := http.NewServeMux()
mux.Handle("/stream/", http.StripPrefix("/stream/", s.Handler()))
```

See [examples/basic](examples/basic) for a complete program.

### Defaults

| Option           | Default   | Notes                                                   |
|------------------|-----------|---------------------------------------------------------|
| `Transport`      | `tcp`     | `-rtsp_transport`                                       |
| `VideoCodec`     | `libx264` | `copy` skips re-encoding (much lighter on CPU)          |
| `SegmentSeconds` | `4`       |                                                         |
| `ListSize`       | `6`       | old segments are deleted; negative keeps everything     |

`Run` and `Serve` retry ffmpeg with exponential backoff (1 to 30 seconds) if
the camera drops or ffmpeg exits. `Start` runs ffmpeg once and returns its exit
error. A missing ffmpeg binary causes `Run` and `Serve` to return immediately.
Set `Config.OnError` to log each failed attempt; the CLI logs retries by default.
Use a dedicated `OutputDir` for each stream so the playlist and segments are
not mixed with other files.

To verify conversion against a live RTSP source:

```sh
RTSP_TEST_URL=rtsp://127.0.0.1:8554/test go test -run TestRTSPToHLS -v
```

## Playing the stream

```html
<video id="v" controls autoplay muted></video>
<script src="https://cdn.jsdelivr.net/npm/hls.js@1"></script>
<script>
  const hls = new Hls();
  hls.loadSource("http://localhost:8080/stream/index.m3u8");
  hls.attachMedia(document.getElementById("v"));
</script>
```

Safari plays the `.m3u8` URL natively. Cross-origin pages need CORS (`-cors`
or `rtsp2hls.CORS`).

## Security notes

- Credentials are passed to ffmpeg inside the RTSP URL, so they are visible
  in the process list on the host running ffmpeg. They are masked in errors
  returned by this package, but ffmpeg's own output (`Stdout`/`Stderr`, `-v`)
  can contain them.
- The HTTP server has no authentication. Put it behind a reverse proxy or
  firewall if the stream is private.

## License

[MIT](LICENSE)

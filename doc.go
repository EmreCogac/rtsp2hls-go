// Package rtsp2hls copies H.264 video from an RTSP camera into HLS using only
// the Go standard library, and serves the result over HTTP.
//
// RTSP-over-TCP and RTSPS are supported. Audio is ignored. The input must
// contain H.264 without B-frames, because PTS is treated as DTS. Segment
// boundaries require IDR frames, so the camera GOP should match the desired
// segment length.
//
// Minimal usage:
//
//	s, err := rtsp2hls.New(rtsp2hls.Config{
//		RTSPURL:   "rtsp://192.168.1.10/stream1",
//		Username:  "admin",
//		Password:  os.Getenv("RTSP_PASS"),
//		OutputDir: "./hls",
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
//	log.Fatal(s.Serve(ctx, ":8080", nil)) // http://localhost:8080/index.m3u8
//
// Use Stream.Start and Stream.Handler separately to mount the playlist on
// your own http.ServeMux.
package rtsp2hls

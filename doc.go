// Package rtsp2hls converts an RTSP camera stream into HLS using ffmpeg and
// serves the result over HTTP.
//
// ffmpeg must be installed and available on PATH (or set Config.FFmpegPath).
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

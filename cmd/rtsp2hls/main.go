// Command rtsp2hls converts an RTSP stream to HLS with ffmpeg and serves it
// over HTTP.
//
//	RTSP_PASS=secret rtsp2hls -url rtsp://192.168.1.10/stream1 -user admin
//
// The playlist is then available at http://localhost:8080/stream/index.m3u8.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	rtsp2hls "github.com/EmreCogac/Rstp-to-hls-stream-go"
)

func main() {
	var (
		rtspURL  = flag.String("url", os.Getenv("RTSP_URL"), "RTSP source URL (env RTSP_URL)")
		user     = flag.String("user", os.Getenv("RTSP_USER"), "RTSP username (env RTSP_USER)")
		pass     = flag.String("pass", os.Getenv("RTSP_PASS"), "RTSP password (env RTSP_PASS; prefer the env var, flags are visible in the process list)")
		out      = flag.String("out", "./hls", "directory for the playlist and segments")
		addr     = flag.String("addr", ":8080", "HTTP listen address")
		segment  = flag.Int("segment", 0, "segment length in seconds (default 4)")
		listSize = flag.Int("list-size", 0, "segments kept in the playlist (default 6, negative keeps all)")
		codec    = flag.String("codec", "", "ffmpeg video codec (default libx264, \"copy\" to skip re-encoding)")
		ffmpeg   = flag.String("ffmpeg", "", "path to the ffmpeg binary (default \"ffmpeg\" from PATH)")
		cors     = flag.Bool("cors", false, "send Access-Control-Allow-Origin: *")
		verbose  = flag.Bool("v", false, "print ffmpeg output (may contain the RTSP URL with credentials)")
	)
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: %s -url rtsp://host/path [flags]\n\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	cfg := rtsp2hls.Config{
		RTSPURL:        *rtspURL,
		Username:       *user,
		Password:       *pass,
		OutputDir:      *out,
		FFmpegPath:     *ffmpeg,
		VideoCodec:     *codec,
		SegmentSeconds: *segment,
		ListSize:       *listSize,
		OnError: func(err error) {
			log.Printf("stream stopped; retrying: %v", err)
		},
	}
	if *verbose {
		cfg.Stdout, cfg.Stderr = os.Stdout, os.Stderr
	}

	s, err := rtsp2hls.New(cfg)
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/stream/", http.StripPrefix("/stream/", s.Handler()))
	var handler http.Handler = mux
	if *cors {
		handler = rtsp2hls.CORS("*", handler)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	host := *addr
	if strings.HasPrefix(host, ":") {
		host = "localhost" + host
	}
	log.Printf("serving http://%s/stream/%s", host, rtsp2hls.PlaylistName)
	if err := s.Serve(ctx, *addr, handler); err != nil {
		log.Fatal(err)
	}
}

// Command rtsp2hls converts an H.264 RTSP stream to HLS and serves it
// over HTTP.
//
//	RTSP_PASS=secret rtsp2hls -url rtsp://192.168.1.10/stream1 -user admin
//
// The playlist is then available at http://localhost:8080/index.m3u8.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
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
		pass     = flag.String("pass", os.Getenv("RTSP_PASS"), "RTSP password (env RTSP_PASS; prefer the env var)")
		out      = flag.String("out", "./hls", "directory for the playlist and segments")
		addr     = flag.String("addr", ":8080", "HTTP listen address")
		segment  = flag.Int("segment", 0, "segment length in seconds (default 4)")
		listSize = flag.Int("list-size", 0, "segments kept in the playlist (default 6, negative keeps all)")
		cors     = flag.Bool("cors", false, "send Access-Control-Allow-Origin: *")
		verbose  = flag.Bool("v", false, "enable diagnostic logging")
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
		SegmentSeconds: *segment,
		ListSize:       *listSize,
		OnError: func(err error) {
			log.Printf("stream stopped; retrying: %v", err)
		},
	}
	if *verbose {
		cfg.Logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}

	s, err := rtsp2hls.New(cfg)
	if err != nil {
		log.Fatal(err)
	}

	var handler http.Handler = s.Handler()
	if *cors {
		handler = rtsp2hls.CORS("*", handler)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	host := *addr
	if strings.HasPrefix(host, ":") {
		host = "localhost" + host
	}
	log.Printf("serving http://%s/%s", host, rtsp2hls.PlaylistName)
	if err := s.Serve(ctx, *addr, handler); err != nil {
		log.Fatal(err)
	}
}

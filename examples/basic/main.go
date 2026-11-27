// Basic shows how to embed rtsp2hls in your own HTTP server.
//
//	RTSP_URL=rtsp://192.168.1.10/stream1 RTSP_USER=admin RTSP_PASS=secret go run ./examples/basic
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"

	rtsp2hls "github.com/EmreCogac/Rstp-to-hls-stream-go"
)

func main() {
	s, err := rtsp2hls.New(rtsp2hls.Config{
		RTSPURL:   os.Getenv("RTSP_URL"),
		Username:  os.Getenv("RTSP_USER"),
		Password:  os.Getenv("RTSP_PASS"),
		OutputDir: "./hls",
		Stderr:    os.Stderr,
		OnError: func(err error) {
			log.Printf("stream stopped; retrying: %v", err)
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Run ffmpeg in the background and reconnect if it exits.
	go func() {
		if err := s.Run(ctx); err != nil {
			log.Fatalf("stream stopped: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/stream/", http.StripPrefix("/stream/", rtsp2hls.CORS("*", s.Handler())))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "playlist at /stream/index.m3u8", http.StatusNotFound)
	})

	srv := &http.Server{Addr: ":8080", Handler: mux}
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	log.Println("listening on :8080")
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

package rtsp2hls

import (
	"net/http"
	"os"
	"path"
	"strings"
)

// Handler serves the playlist and segments from the output directory.
// Mount it at a prefix with http.StripPrefix:
//
//	mux.Handle("/stream/", http.StripPrefix("/stream/", s.Handler()))
func (s *Stream) Handler() http.Handler {
	files := http.FileServer(noListingFS{http.Dir(s.cfg.OutputDir)})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.ToLower(path.Ext(r.URL.Path)) {
		case ".m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-cache")
		case ".ts":
			w.Header().Set("Content-Type", "video/mp2t")
		}
		files.ServeHTTP(w, r)
	})
}

// noListingFS hides directories so the file server cannot list the output
// directory (http.FileServer would otherwise render an index page).
type noListingFS struct{ fs http.FileSystem }

func (n noListingFS) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		f.Close()
		return nil, os.ErrNotExist
	}
	return f, nil
}

// CORS wraps next, adding Access-Control-Allow-Origin: allowOrigin and
// answering OPTIONS preflight requests. Pass "*" to allow any origin.
func CORS(allowOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", allowOrigin)
		if allowOrigin != "*" {
			h.Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Range")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

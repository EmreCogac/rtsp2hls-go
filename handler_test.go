package rtsp2hls

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestHandler(t *testing.T) {
	s := newTestStream(t, nil)
	for name, body := range map[string]string{
		"index.m3u8": "#EXTM3U\n",
		"index0.ts":  "segment",
	} {
		if err := os.WriteFile(filepath.Join(s.Dir(), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := s.Handler()

	rec := get(t, h, http.MethodGet, "/index.m3u8")
	if rec.Code != http.StatusOK {
		t.Fatalf("playlist status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.apple.mpegurl" {
		t.Errorf("playlist Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("playlist Cache-Control = %q", cc)
	}

	rec = get(t, h, http.MethodGet, "/index0.ts")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp2t" {
		t.Errorf("segment: status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	if rec := get(t, h, http.MethodGet, "/missing.ts"); rec.Code != http.StatusNotFound {
		t.Errorf("missing file status = %d", rec.Code)
	}

	if rec := get(t, h, http.MethodGet, "/"); rec.Code != http.StatusNotFound {
		t.Errorf("directory listing must be hidden, status = %d body %q", rec.Code, rec.Body.String())
	}
}

func TestHandlerNoTraversal(t *testing.T) {
	s := newTestStream(t, nil)
	secret := filepath.Join(filepath.Dir(s.Dir()), "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, target := range []string{"/../secret.txt", "/%2e%2e/secret.txt", "/..%2fsecret.txt"} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code == http.StatusOK || rec.Body.String() == "top secret" {
			t.Errorf("%s leaked file outside output dir (status %d)", target, rec.Code)
		}
	}
}

func TestCORS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	h := CORS("*", next)

	rec := get(t, h, http.MethodGet, "/")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Allow-Origin = %q", got)
	}
	if rec.Body.String() != "ok" {
		t.Errorf("body = %q", rec.Body.String())
	}

	rec = get(t, h, http.MethodOptions, "/")
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Errorf("preflight: status %d, headers %v", rec.Code, rec.Header())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("preflight must not reach next handler")
	}

	rec = get(t, CORS("https://example.com", next), http.MethodGet, "/")
	if rec.Header().Get("Vary") != "Origin" {
		t.Errorf("specific origin should set Vary: Origin")
	}
}

package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAFallbackDoesNotServeHTMLForMissingAssets(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":            &fstest.MapFile{Data: []byte("<!doctype html><html><body>SPA</body></html>")},
		"_app/immutable/app.js": &fstest.MapFile{Data: []byte("console.log('ok');")},
	}

	mux := http.NewServeMux()
	fileServer := http.FileServer(http.FS(dist))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(r.URL.Path, "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}
		if f, err := dist.Open(cleanPath); err == nil {
			defer f.Close()
			if stat, err := f.Stat(); err == nil && !stat.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		if isStaticAssetPath(cleanPath) {
			http.NotFound(w, r)
			return
		}
		indexFile, err := dist.Open("index.html")
		if err != nil {
			http.Error(w, "missing", http.StatusInternalServerError)
			return
		}
		defer indexFile.Close()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.Copy(w, indexFile)
	})

	// Client-side route falls back to index.html.
	recRoute := httptest.NewRecorder()
	mux.ServeHTTP(recRoute, httptest.NewRequest(http.MethodGet, "/templates", nil))
	if recRoute.Code != http.StatusOK || !strings.Contains(recRoute.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("/templates expected 200 text/html, got %d %q", recRoute.Code, recRoute.Header().Get("Content-Type"))
	}

	// Missing immutable chunk or icon must return 404, not 200 HTML.
	for _, assetPath := range []string{
		"/_app/immutable/nodes/stale.js",
		"/template-icons/missing.png",
		"/assets/old.css",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s expected 404, got %d (body=%q)", assetPath, rec.Code, rec.Body.String())
		}
	}
}

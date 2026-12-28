package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"smart-campaign-composer/internal/api"
)

func TestWebCaching(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"index.html": "<!doctype html>", "assets/a-1.js": "1"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]struct {
		status int
		cache  string
	}{
		"/?campaign=12":    {200, "no-cache"},
		"/assets/a-1.js":   {200, "public, max-age=31536000, immutable"},
		"/assets/eski.js":  {404, ""}, // olmayan dosyanın cevabı saklanmaz
		"/olmayan-bir-yer": {404, ""},
	} {
		got := httptest.NewRecorder()
		api.Web(dir).ServeHTTP(got, httptest.NewRequest(http.MethodGet, path, nil))
		if got.Code != want.status || got.Header().Get("Cache-Control") != want.cache {
			t.Errorf("%s: %d, Cache-Control %q", path, got.Code, got.Header().Get("Cache-Control"))
		}
	}
}

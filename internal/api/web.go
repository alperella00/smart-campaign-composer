package api

import (
	"net/http"
	"strings"
)

// Web, derlenmiş ekranı sunar. Vite /assets/ altındaki dosya adlarına içeriğin özetini
// yazar; içerik değişince ad da değiştiği için tarayıcı onları süresiz saklayabilir.
// index.html her seferinde sorulur, yoksa eski sayfa artık olmayan dosyaları isterdi.
func Web(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cache := "no-cache"
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			cache = "public, max-age=31536000, immutable"
		}
		w.Header().Set("Cache-Control", cache)
		files.ServeHTTP(w, r)
	})
}

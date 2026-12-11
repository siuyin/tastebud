package main

import (
	"bytes"
	"fmt"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/siuyin/dflt"
	"public/content"
)

func main() {
	port := dflt.EnvString("PORT", "8080")

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		reqPath := r.URL.Path
		if reqPath == "/" || reqPath == "" {
			reqPath = "web/index.html"
		} else {
			reqPath = strings.TrimPrefix(reqPath, "/")
		}

		// Try web/<path> first (embedded layout), then raw <path> for root-relative refs
		candidates := []string{"web/" + reqPath, reqPath}
		var data []byte
		for _, c := range candidates {
			d, err := content.Web.ReadFile(c)
			if err == nil {
				data = d
				break
			}
		}
		if data == nil {
			log.Printf("ReadFile %q failed (tried %v)", reqPath, candidates)
			http.NotFound(w, r)
			return
		}
		ext := path.Ext(reqPath)
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		} else {
			w.Header().Set("Content-Type", http.DetectContentType(data))
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, reqPath, time.Time{}, bytes.NewReader(data))
	})

	addr := fmt.Sprintf(":%s", port)
	log.Printf("TasteBud web server listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

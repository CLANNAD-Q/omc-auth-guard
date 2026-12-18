//go:build preview

// Local preview: go run -tags preview .
// Serves the real plugin code over HTTP against a throw-away auth dir that
// mixes real credentials with the stray files this plugin is meant to catch.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func put(path, content string) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(content), 0o600)
}

func main() {
	root, err := os.MkdirTemp("", "auth-guard-preview-")
	if err != nil {
		log.Fatal(err)
	}
	auth := filepath.Join(root, "auth")
	put(filepath.Join(auth, "workbuddy-a.json"), `{"type":"workbuddy","uid":"a"}`)
	put(filepath.Join(auth, "workbuddy-b.json"), `{"type":"workbuddy","uid":"b"}`)
	put(filepath.Join(auth, "agy-relay-me@example.com.json"), `{"type":"agy-relay","home":"/root/.cli-proxy-api/.agy-relay-accounts/account-1"}`)
	put(filepath.Join(auth, ".workbuddy-oauth-denials.json"), `{"accounts":{}}`)
	put(filepath.Join(auth, ".opencode-zen-free-models.json"), `{"version":1,"models":[]}`)
	put(filepath.Join(auth, "scratch.json"), `{"note":"not an account"}`)
	put(filepath.Join(auth, ".agy-relay-accounts", "account-1", ".gemini", "config.json"), `{}`)
	put(filepath.Join(auth, ".agy-relay-accounts", "account-1", ".gemini", "package.json"), `{"type":"module"}`)

	s := newService()
	s.authDir, s.dataDir = auth, filepath.Join(root, "plugins", id)

	addr := "127.0.0.1:4190"
	if v := os.Getenv("OMC_AUTH_GUARD_PREVIEW_ADDR"); v != "" {
		addr = v
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, resources+"ui", http.StatusFound)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		resp := s.handle(request{Method: r.Method, Path: strings.TrimSuffix(r.URL.Path, "/"), Query: r.URL.Query(), Body: body})
		for k, v := range resp.Headers {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(resp.Body)
	})
	fmt.Printf("http://%s/\n", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

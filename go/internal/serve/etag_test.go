package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/andreylukin/bough/plugins/ccplugins"
)

// A poll that already holds the body gets a 304 with no bytes; a stale tag gets the body.
func TestPolledReadsAnswer304(t *testing.T) {
	f := newHooksAPI(t)
	for _, path := range []string{"/api/sessions", "/api/hooks"} {
		get := func(tag string) *http.Response {
			req, _ := http.NewRequest("GET", f.srv.URL+path, nil)
			if tag != "" {
				req.Header.Set("If-None-Match", tag)
			}
			resp, err := f.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			return resp
		}
		first := get("")
		tag := first.Header.Get("ETag")
		if first.StatusCode != http.StatusOK || tag == "" {
			t.Fatalf("%s: first = %d, etag %q", path, first.StatusCode, tag)
		}
		if again := get(tag); again.StatusCode != http.StatusNotModified {
			t.Fatalf("%s: with its tag = %d, want 304", path, again.StatusCode)
		}
		if stale := get(`"stale"`); stale.StatusCode != http.StatusOK {
			t.Fatalf("%s: stale tag = %d, want 200", path, stale.StatusCode)
		}
	}
}

func TestHooksETagStableWithDuplicatePluginInstallations(t *testing.T) {
	t.Parallel()
	f := newHooksAPI(t)
	installPath := filepath.Join(f.home, "missing-plugin")

	// Equal sort keys with different versions make reordered entries visible.
	const ids, installs = 32, 4
	plugins := make(map[string][]map[string]string)
	for i := 0; i < ids; i++ {
		id := fmt.Sprintf("plugin-%02d@synthetic", i)
		for j := 0; j < installs; j++ {
			plugins[id] = append(plugins[id], map[string]string{
				"scope":       "user",
				"installPath": installPath,
				"version":     fmt.Sprintf("%02d", j),
			})
		}
	}
	data, err := json.Marshal(map[string]any{"version": 2, "plugins": plugins})
	if err != nil {
		t.Fatal(err)
	}
	manifest := ccplugins.Path(f.home)
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, data, 0o644); err != nil {
		t.Fatal(err)
	}

	get := func(tag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/hooks", nil)
		req.Header.Set("If-None-Match", tag)
		resp := httptest.NewRecorder()
		f.api.ServeHTTP(resp, req)
		return resp
	}
	first := get("")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("first = %d, etag %q", first.Code, tag)
	}
	var body struct {
		Plugins []ccplugins.Plugin `json:"plugins"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if got := len(body.Plugins); got != ids*installs {
		t.Fatalf("plugin count = %d, want %d", got, ids*installs)
	}
	for i := 0; i < 12; i++ {
		if again := get(tag); again.Code != http.StatusNotModified {
			t.Fatalf("poll %d with original tag = %d, want 304 (etag %q)", i, again.Code, again.Header().Get("ETag"))
		}
	}
}

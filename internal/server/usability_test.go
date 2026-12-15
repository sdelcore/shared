package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdelcore/shared/skills"
)

func TestInfoIsReadOnlyAndRedactsConfiguration(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://secret.example")
	t.Setenv("OPENAI_API_KEY", "secret-key")
	t.Setenv("SHARED_AI_IMAGE_MODEL", "image-model")
	s := testServer(t, URLModePath, "")
	before, err := os.ReadDir(filepath.Join(s.DataDir, "meta"))
	if err != nil {
		t.Fatal(err)
	}
	rr := serve(s, http.MethodGet, "/api/info", "shared.example")
	if rr.Code != 200 {
		t.Fatalf("info status %d: %s", rr.Code, rr.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["sdkVersion"] != "1" || got["urlMode"] != URLModePath || got["pathPrefix"] != "/s" {
		t.Fatalf("info config: %#v", got)
	}
	features := got["features"].(map[string]any)
	if features["chat"] != true || features["images"] != true {
		t.Fatalf("features: %#v", features)
	}
	if strings.Contains(rr.Body.String(), "secret") || strings.Contains(rr.Body.String(), "image-model") {
		t.Fatalf("info leaked configuration: %s", rr.Body.String())
	}
	body, _ := skills.Get(skills.SharedSites)
	body = append(body, []byte(s.urlFormatSection())...)
	sum := sha256.Sum256(body)
	if got["skillHash"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("skillHash = %v", got["skillHash"])
	}
	after, err := os.ReadDir(filepath.Join(s.DataDir, "meta"))
	if err != nil || len(before) != len(after) {
		t.Fatalf("info changed metadata: before=%v after=%v err=%v", before, after, err)
	}
}

func TestPublicOriginAndInfoURLModes(t *testing.T) {
	for _, mode := range []string{URLModeSubdomain, URLModePath} {
		s := testServer(t, mode, "")
		if err := s.SetPublicOrigin("https://public.example:9443"); err != nil {
			t.Fatal(err)
		}
		want := "https://notes.public.example:9443/"
		if mode == URLModePath {
			want = "https://public.example:9443/s/notes/"
		}
		if got := s.siteURL("notes"); got != want {
			t.Errorf("%s URL = %q want %q", mode, got, want)
		}
		if !strings.Contains(s.urlFormatSection(), "public.example:9443") {
			t.Errorf("skill URL appendix ignores origin: %s", s.urlFormatSection())
		}
	}
	for _, origin := range []string{"ftp://example.com", "https://user@example.com", "https://example.com/path", "https://example.com?x=1", "https://example.com#frag", "https://example.com:99999", "https://127.0.0.1"} {
		s := testServer(t, URLModeSubdomain, "")
		if err := s.SetPublicOrigin(origin); err == nil {
			t.Errorf("accepted invalid origin %q", origin)
		}
	}
	s := testServer(t, URLModePath, "")
	if err := s.SetPublicOrigin("https://127.0.0.1"); err != nil {
		t.Errorf("path mode IP origin rejected: %v", err)
	}
}

func TestManifestTracksFilesWithoutMetadataWrites(t *testing.T) {
	s := testServer(t, URLModePath, "")
	metaPath := filepath.Join(s.DataDir, "meta", "notes.json")
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("expected no metadata before manifest, err=%v", err)
	}
	request := func() map[string]any {
		rr := serve(s, "GET", "/api/manifest?site=notes", "shared.example")
		if rr.Code != 200 {
			t.Fatalf("manifest status %d: %s", rr.Code, rr.Body.String())
		}
		var value map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	manifest := request()
	files := manifest["files"].([]any)
	if len(files) != 2 || files[0].(map[string]any)["path"] != "deep/page.html" {
		t.Fatalf("files: %#v", files)
	}
	data := []byte("<h1>new</h1>")
	if err := os.WriteFile(filepath.Join(s.DataDir, "sites", "notes", "deep", "page.html"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(s.DataDir, "sites", "notes", "index.html"))
	manifest = request()
	files = manifest["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("changed files: %#v", files)
	}
	sum := sha256.Sum256(data)
	file := files[0].(map[string]any)
	if file["sha256"] != hex.EncodeToString(sum[:]) || file["size"] != float64(len(data)) {
		t.Fatalf("hash/size: %#v", file)
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("manifest created metadata: %v", err)
	}
	missing := serve(s, "GET", "/api/manifest?site=missing", "shared.example")
	if missing.Code != 200 || !strings.Contains(missing.Body.String(), `"version":0`) || !strings.Contains(missing.Body.String(), `"files":[]`) {
		t.Fatalf("missing: %d %s", missing.Code, missing.Body.String())
	}
	if bad := serve(s, "GET", "/api/manifest?site=bad_name", "shared.example"); bad.Code != 400 {
		t.Fatalf("invalid site status %d", bad.Code)
	}
}

func TestManifestRejectsSymlinksAndConflictGuardRemains(t *testing.T) {
	s := testServer(t, URLModeSubdomain, "")
	link := filepath.Join(s.DataDir, "sites", "notes", "linked")
	if err := os.Symlink(filepath.Join(s.DataDir, "sites", "notes", "index.html"), link); err == nil {
		rr := serve(s, "GET", "/api/manifest?site=notes", "shared.example")
		if rr.Code != 500 {
			t.Fatalf("symlink manifest status %d: %s", rr.Code, rr.Body.String())
		}
	} else {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.DataDir, "sites", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rr := serve(s, "GET", "/api/manifest?site=demo", "shared.example"); rr.Code != 200 {
		t.Fatalf("preview manifest status %d", rr.Code)
	}
	s.meta.record("demo", "alice", "deploy")
	if rr := deployRequestWithPrev(s, `{"directory":"x","repository":"r","commit":"c","dirty":false,"untracked":false}`, "0"); rr.Code != http.StatusConflict {
		t.Fatalf("stale deploy after manifest preview status %d: %s", rr.Code, rr.Body.String())
	}
}

func TestDeployProvenanceIsValidatedPersistedAndReturned(t *testing.T) {
	dir := t.TempDir()
	s, err := New("127.0.0.1:8787", dir, "shared.example", 3, URLModeSubdomain, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, malformed := range []string{`{`, `{"directory":"x","unexpected":true}`, strings.Repeat("x", 4097)} {
		rr := deployRequest(s, malformed)
		if rr.Code != 400 {
			t.Fatalf("malformed provenance status %d: %s", rr.Code, rr.Body.String())
		}
		if _, err := os.Stat(filepath.Join(dir, "sites", "demo")); !os.IsNotExist(err) {
			t.Fatalf("malformed provenance modified site: %v", err)
		}
	}
	rr := deployRequest(s, `{"directory":"/work/app","repository":"https://example/repo","commit":"abc123","dirty":true,"untracked":false}`)
	if rr.Code != 200 {
		t.Fatalf("deploy status %d: %s", rr.Code, rr.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	current := response["current"].(map[string]any)
	if current["source"] != "deploy" || current["provenance"].(map[string]any)["commit"] != "abc123" {
		t.Fatalf("deploy response: %#v", response)
	}
	reopened, err := New("127.0.0.1:8787", dir, "shared.example", 3, URLModeSubdomain, "")
	if err != nil {
		t.Fatal(err)
	}
	versions := serve(reopened, "GET", "/api/versions?site=demo", "shared.example")
	if !strings.Contains(versions.Body.String(), `"commit":"abc123"`) {
		t.Fatalf("persisted provenance absent after reopen: %s", versions.Body.String())
	}
}

func deployRequest(s *Server, provenance string) *httptest.ResponseRecorder {
	return deployRequestWithPrev(s, provenance, "")
}

func deployRequestWithPrev(s *Server, provenance, prev string) *httptest.ResponseRecorder {
	var packed bytes.Buffer
	gz := gzip.NewWriter(&packed)
	tarWriter := tar.NewWriter(gz)
	data := []byte("index")
	_ = tarWriter.WriteHeader(&tar.Header{Name: "index.html", Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg})
	_, _ = tarWriter.Write(data)
	_ = tarWriter.Close()
	_ = gz.Close()
	req := httptest.NewRequest("POST", "/api/deploy?site=demo", &packed)
	if provenance != "" {
		req.Header.Set("X-Shared-Provenance", provenance)
	}
	if prev != "" {
		req.Header.Set("X-Shared-Prev-Version", prev)
	}
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

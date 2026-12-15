package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestLegacyPublicURLAndOriginCompatibility(t *testing.T) {
	s, err := New(":8787", t.TempDir(), "", 3, URLModePath, "/s", "https://public.example/")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPublicOrigin(""); err != nil || s.effectiveOrigin() != "https://public.example" {
		t.Fatalf("empty origin lost legacy public URL: %v %q", err, s.effectiveOrigin())
	}
	if err := s.SetPublicOrigin("https://other.example"); err == nil {
		t.Fatal("accepted conflicting public URL and origin")
	}
	if err := s.SetPublicOrigin("https://public.example"); err != nil {
		t.Fatal(err)
	}
	rr := serve(s, "GET", "/api/info", "public.example")
	var info map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &info); err != nil || info["publicOrigin"] != "https://public.example" {
		t.Fatalf("legacy URL diagnostics: %v %s", err, rr.Body.String())
	}
}

func TestPublicOriginIsAlsoAPlatformHost(t *testing.T) {
	s := testServer(t, URLModeSubdomain, "")
	if err := s.SetPublicOrigin("https://outside.example:8443"); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"outside.example:8443", "shared.example"} {
		if rr := serve(s, "GET", "/", host); rr.Code != http.StatusOK {
			t.Fatalf("homepage at %s: %d", host, rr.Code)
		}
		if rr := serve(s, "GET", "/skill.md", host); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "https://<site-name>.outside.example:8443/") {
			t.Fatalf("skill at %s: %d %s", host, rr.Code, rr.Body.String())
		}
	}
	if rr := serve(s, "GET", "/", "notes.outside.example:8443"); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "notes index") {
		t.Fatalf("external site routing: %d %s", rr.Code, rr.Body.String())
	}
}

func TestPublicOriginRejectsEmptyURLComponentsAndRedactsCredentials(t *testing.T) {
	for _, raw := range []string{"https://example.test?", "https://example.test#", "https://example.test:", "https://user:private-password@example.test"} {
		_, err := validatePublicOrigin(raw, URLModePath)
		if err == nil {
			t.Errorf("accepted %q", raw)
		} else if strings.Contains(err.Error(), "private-password") {
			t.Error("origin validation error leaked credentials")
		}
	}
}

func TestInitialDeployVersionZeroIsAnOptimisticLease(t *testing.T) {
	s := testServer(t, URLModePath, "")
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- deployRequestWithPrev(s, "", "0").Code
		}()
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusConflict] != 1 {
		t.Fatalf("concurrent create statuses: %v", counts)
	}
	s.meta.drop("demo")
	if rr := deployRequestWithPrev(s, "", "1"); rr.Code != http.StatusConflict {
		t.Fatalf("deleted metadata must invalidate the old lease: %d", rr.Code)
	}
}

func TestProvenanceRejectsNullAndTerminalControls(t *testing.T) {
	for _, raw := range []string{
		`{"directory":null,"repository":"","commit":"","dirty":false,"untracked":false}`,
		`{"directory":"x","repository":"","commit":"","dirty":null,"untracked":false}`,
		`{"directory":"x\u001b[31m","repository":"","commit":"","dirty":false,"untracked":false}`,
	} {
		if _, err := parseProvenance(raw); err == nil {
			t.Errorf("accepted malformed provenance %s", raw)
		}
	}
	s := testServer(t, URLModePath, "")
	rr := deployRequest(s, `{"directory":"/work/site","repository":"/work","commit":"abc","dirty":false,"untracked":true}`)
	var body struct {
		Provenance *deployProvenance `json:"provenance"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || body.Provenance == nil || body.Provenance.Commit != "abc" {
		t.Fatalf("top-level deploy receipt provenance: %v %s", err, rr.Body.String())
	}
}

func TestSDKDeclarationsAreAvailableInBothModes(t *testing.T) {
	for _, mode := range []string{URLModePath, URLModeSubdomain} {
		s := testServer(t, mode, "")
		paths := []string{"/shared.d.ts"}
		if mode == URLModePath {
			paths = append(paths, "/s/notes/shared.d.ts")
		}
		for _, path := range paths {
			rr := serve(s, "GET", path, "notes.shared.example")
			if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "interface SharedAPI") {
				t.Fatalf("%s %s: %d %s", mode, path, rr.Code, rr.Body.String())
			}
		}
	}
}

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrintPlanIsDeterministicAndCategorized(t *testing.T) {
	local := []manifestFile{{Path: "same", SHA256: "a"}, {Path: "new", SHA256: "x"}, {Path: "change", SHA256: "b"}}
	remote := []manifestFile{{Path: "same", SHA256: "a"}, {Path: "change", SHA256: "old"}, {Path: "gone", SHA256: "z"}}
	var out bytes.Buffer
	printPlan(&out, local, remote)
	want := "added\tnew\nchanged\tchange\nremoved\tgone\nunchanged\tsame\n"
	if out.String() != want {
		t.Fatalf("plan = %q, want %q", out.String(), want)
	}
}

func TestPostDeploySendsKnownZeroVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Shared-Prev-Version"); got != "0" {
			t.Errorf("previous version header = %q", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	status, _ := postDeploy(server.URL, []byte("archive"), "", 0, true, false, provenance{Directory: "/tmp/site"})
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
}

func TestRemoteManifest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/manifest" || r.URL.Query().Get("site") != "example" {
			t.Errorf("request = %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"site":"example","version":4,"files":[{"path":"index.html","size":2,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`))
	}))
	defer server.Close()
	m, status, err := remoteManifest(server.URL, "example")
	if err != nil || status != http.StatusOK || m.Version != 4 || len(m.Files) != 1 {
		t.Fatalf("manifest = %#v status=%d err=%v", m, status, err)
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	platform "github.com/sdelcore/shared/internal/server"
)

func TestDeployProvenanceInteroperatesWithServerWithoutGit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>test</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	packed, err := buildTarball(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := platform.New(":8787", t.TempDir(), "localhost", 3, "path", "/s")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(s.Handler())
	defer httpServer.Close()
	p := sourceProvenance(dir)
	status, body := postDeploy(httpServer.URL+"/api/deploy?site=receipt-check", packed.Bytes(), "test", 0, true, false, p)
	if status != http.StatusOK {
		t.Fatalf("CLI/server provenance mismatch: %d %s", status, body)
	}
	var response struct {
		Provenance provenance `json:"provenance"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Provenance.Directory != dir || response.Provenance.Untracked {
		t.Fatalf("receipt: %v %s", err, body)
	}
}

func TestSourceProvenanceHandlesUnstagedWhitespaceAndGeneratedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git is not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		base := []string{"-C", dir, "-c", "core.hooksPath=" + filepath.Join(dir, "no-hooks"), "-c", "user.name=Shared Test", "-c", "user.email=test@example.invalid"}
		if out, err := exec.Command("git", append(base, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	name := filepath.Join(dir, "a file.txt")
	os.WriteFile(name, []byte("before"), 0o644)
	git("add", ".")
	git("commit", "-qm", "disposable test fixture")
	if p := sourceProvenance(dir); p.Dirty || p.Untracked || p.Commit == "" {
		t.Fatalf("clean state: %+v", p)
	}
	os.MkdirAll(filepath.Join(dir, ".shared"), 0o755)
	os.WriteFile(filepath.Join(dir, ".shared", "state.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(dir, ".shared", "receipt.json"), []byte("{}"), 0o644)
	if p := sourceProvenance(dir); p.Dirty || p.Untracked {
		t.Fatalf("generated receipts changed source status: %+v", p)
	}
	os.WriteFile(name, []byte("after"), 0o644)
	if p := sourceProvenance(dir); !p.Dirty || p.Untracked {
		t.Fatalf("unstaged status: %+v", p)
	}
	os.WriteFile(filepath.Join(dir, "new file.txt"), []byte("new"), 0o644)
	if p := sourceProvenance(dir); !p.Dirty || !p.Untracked {
		t.Fatalf("untracked status: %+v", p)
	}
}

func TestDoctorUsesActualSkillHashAndLocalTarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	destination, _ := skillDestination("claude", os.Getenv("HOME"))
	os.MkdirAll(filepath.Dir(destination), 0o755)
	os.WriteFile(destination, []byte("current installed skill"), 0o644)
	os.WriteFile(destination+".provenance.json", []byte(`{"source":"built-in copy","sha256":"outdated"}`), 0o644)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/info" {
			t.Errorf("unexpected doctor request: %s %s", r.Method, r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"version": "test", "sdkVersion": "1", "skillHash": hashBytes([]byte("current installed skill")), "urlMode": "path",
			"server": "do not trust this server-supplied field", "features": map[string]bool{"chat": false},
		})
	}))
	defer server.Close()
	report := doctorReport(serverChoice{URL: server.URL, Source: "test source"})
	entry := report["installedSkills"].(map[string]any)["claude"].(map[string]string)
	if report["error"] != nil || report["server"] != server.URL || report["selectedSource"] != "test source" || entry["status"] != "matches server" || entry["recordedHash"] != "outdated" {
		t.Fatalf("doctor report: %+v", report)
	}
}

func TestMalformedTargetConfigurationNeverFallsBack(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SHARED_SERVER", "")
	t.Chdir(t.TempDir())
	os.Mkdir(".shared", 0o755)
	for _, text := range []string{`{"servre":"https://wrong.example"}`, `null`, `{}`, `{"server":"https://one.example","profile":"two"}`} {
		os.WriteFile(".shared/config.json", []byte(text), 0o644)
		if _, err := chooseServer("", ""); err == nil {
			t.Fatalf("malformed target silently fell back: %s", text)
		}
	}
	for _, raw := range []string{"https://user:secret@example.com", "https://example.com?", "https://example.com#", "https://example.com:", "https://example.com:99999"} {
		if _, err := validateServerURL(raw); err == nil {
			t.Errorf("accepted invalid target %s", raw)
		} else if strings.Contains(err.Error(), "secret") {
			t.Error("URL error leaked credentials")
		}
	}
}

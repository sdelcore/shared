package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type manifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type siteManifest struct {
	Site    string         `json:"site"`
	Version int64          `json:"version"`
	Files   []manifestFile `json:"files"`
}

func packagedFiles(packed []byte) ([]manifestFile, error) {
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := []manifestFile{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.FileInfo().IsDir() {
			continue
		}
		hash := sha256.New()
		size, err := io.Copy(hash, tr)
		if err != nil {
			return nil, err
		}
		files = append(files, manifestFile{filepath.ToSlash(h.Name), size, hex.EncodeToString(hash.Sum(nil))})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func remoteManifest(server, name string) (siteManifest, int, error) {
	resp, err := httpClient(false).Get(strings.TrimRight(server, "/") + "/api/manifest?site=" + url.QueryEscape(name))
	if err != nil {
		return siteManifest{}, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return siteManifest{}, resp.StatusCode, nil
	}
	var m siteManifest
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 4<<20))
	if err := decoder.Decode(&m); err != nil {
		return m, resp.StatusCode, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF || m.Site != name || m.Version < 0 || m.Files == nil {
		return m, resp.StatusCode, fmt.Errorf("invalid manifest response; refusing to guess which files will be removed")
	}
	seen := map[string]bool{}
	for i, file := range m.Files {
		hash, err := hex.DecodeString(file.SHA256)
		if err != nil || len(hash) != sha256.Size || file.Size < 0 || file.Path == "." || file.Path == ".." || path.IsAbs(file.Path) || path.Clean(file.Path) != file.Path || strings.HasPrefix(file.Path, "../") || strings.Contains(file.Path, "\\") || seen[file.Path] {
			return m, resp.StatusCode, fmt.Errorf("invalid file in manifest response")
		}
		seen[file.Path] = true
		m.Files[i].SHA256 = strings.ToLower(file.SHA256)
	}
	return m, resp.StatusCode, nil
}

func printPlan(w io.Writer, local, remote []manifestFile) {
	l := map[string]manifestFile{}
	r := map[string]manifestFile{}
	for _, f := range local {
		l[f.Path] = f
	}
	for _, f := range remote {
		r[f.Path] = f
	}
	added, changed, unchanged, removed := []string{}, []string{}, []string{}, []string{}
	for _, f := range local {
		old, ok := r[f.Path]
		if !ok {
			added = append(added, f.Path)
		} else if old.SHA256 != f.SHA256 {
			changed = append(changed, f.Path)
		} else {
			unchanged = append(unchanged, f.Path)
		}
	}
	for path := range r {
		if _, ok := l[path]; !ok {
			removed = append(removed, path)
		}
	}
	sort.Strings(removed)
	for _, group := range []struct {
		label string
		paths []string
	}{{"added", added}, {"changed", changed}, {"removed", removed}, {"unchanged", unchanged}} {
		sort.Strings(group.paths)
		for _, path := range group.paths {
			fmt.Fprintf(w, "%s\t%s\n", group.label, path)
		}
	}
}

type provenance struct {
	Directory  string `json:"directory"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	Dirty      bool   `json:"dirty"`
	Untracked  bool   `json:"untracked"`
}

func sourceProvenance(dir string) provenance {
	p := provenance{Directory: dir}
	rootOut, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return p
	}
	root := strings.TrimSpace(string(rootOut))
	p.Repository = root
	if b, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output(); err == nil {
		p.Commit = strings.TrimSpace(string(b))
	}
	status, err := exec.Command("git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all").Output()
	if err != nil {
		return p
	}
	siteRel, _ := filepath.Rel(root, dir)
	stateRel := filepath.ToSlash(filepath.Join(siteRel, ".shared", "state.json"))
	receiptRel := filepath.ToSlash(filepath.Join(siteRel, ".shared", "receipt.json"))
	entries := strings.Split(string(status), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 3 {
			continue
		}
		name := entry[3:]
		previous := name
		if strings.ContainsAny(entry[:2], "RC") && i+1 < len(entries) {
			i++
			previous = entries[i]
		}
		generated := func(name string) bool { return name == stateRel || name == receiptRel }
		if generated(name) && generated(previous) {
			continue
		}
		if entry[:2] == "??" {
			p.Untracked = true
		}
		p.Dirty = true
	}
	return p
}
func provenanceHeader(p provenance) string { b, _ := json.Marshal(p); return string(b) }
func saveReceipt(dir string, p provenance, site string, version int64, rawURL, server string) error {
	data, _ := json.MarshalIndent(map[string]any{"site": site, "version": version, "url": rawURL, "server": server, "source": p, "recovery": []string{"shared", "rollback", site, "--server", server}}, "", "  ")
	path := filepath.Join(dir, ".shared", "receipt.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".receipt-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

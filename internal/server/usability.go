package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sdelcore/shared/internal/buildinfo"
	"github.com/sdelcore/shared/skills"
)

type manifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	body, _ := skills.Get(skills.SharedSites)
	body = append(body, []byte(s.urlFormatSection())...)
	hash := sha256.Sum256(body)
	chatConfigured := os.Getenv("OPENAI_BASE_URL") != "" && os.Getenv("OPENAI_API_KEY") != ""
	imageConfigured := chatConfigured && os.Getenv("SHARED_AI_IMAGE_MODEL") != ""
	writeJSON(w, http.StatusOK, map[string]any{
		"version": buildinfo.Version(), "sdkVersion": "1", "skillHash": hex.EncodeToString(hash[:]),
		"urlMode": s.URLMode, "pathPrefix": s.PathPrefix, "baseHost": s.BaseHost,
		"publicOrigin": s.effectiveOrigin(),
		"features":     map[string]bool{"db": true, "uploads": true, "ws": true, "identity": true, "chat": chatConfigured, "images": imageConfigured},
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	site := r.URL.Query().Get("site")
	if !validSite(site) {
		writeErr(w, http.StatusBadRequest, "invalid site name")
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	out := struct {
		Site    string         `json:"site"`
		Version int64          `json:"version"`
		Files   []manifestFile `json:"files"`
	}{Site: site, Files: []manifestFile{}}
	if rec, err := s.meta.currentReadOnly(site); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not read site metadata")
		return
	} else if rec != nil {
		out.Version = rec.Seq
	}
	root := filepath.Join(s.DataDir, "sites", site)
	if info, err := os.Lstat(root); err != nil {
		if !os.IsNotExist(err) {
			writeErr(w, http.StatusInternalServerError, "could not read site files")
			return
		}
	} else if info.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusInternalServerError, "site directory is a symlink")
		return
	} else if !info.IsDir() {
		writeErr(w, http.StatusInternalServerError, "site path is not a directory")
		return
	} else {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path == root {
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink in site")
			}
			if entry.IsDir() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("non-regular file in site")
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			hash := sha256.New()
			size, readErr := io.Copy(hash, file)
			closeErr := file.Close()
			if readErr != nil {
				return readErr
			}
			if closeErr != nil {
				return closeErr
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			out.Files = append(out.Files, manifestFile{Path: filepath.ToSlash(rel), Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))})
			return nil
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not read site files")
			return
		}
	}
	sort.Slice(out.Files, func(i, j int) bool { return strings.Compare(out.Files[i].Path, out.Files[j].Path) < 0 })
	writeJSON(w, http.StatusOK, out)
}

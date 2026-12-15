package server

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sdelcore/shared/internal/web"
)

var siteNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func validSite(name string) bool {
	return siteNameRE.MatchString(name)
}

func (s *Server) siteFromRequest(r *http.Request) string {
	// Path mode resolves the site in the router and pins it on the request;
	// subdomain mode reads it from the host name.
	if site, ok := r.Context().Value(siteContextKey{}).(string); ok && site != "" {
		return site
	}
	if s.URLMode == URLModePath {
		return ""
	}
	return s.siteFromHost(r.Host)
}

// The external origin is also a platform host, even when a proxy uses a
// different internal BaseHost. Keep legacy LAN addressing available as well.
func (s *Server) siteFromHost(host string) string {
	if s.PublicOrigin != "" {
		u, _ := url.Parse(s.PublicOrigin)
		name := host
		if h, _, err := net.SplitHostPort(host); err == nil {
			name = h
		}
		if strings.EqualFold(strings.TrimSuffix(name, "."), strings.TrimSuffix(u.Hostname(), ".")) {
			return ""
		}
	}
	return siteFromHost(host, s.BaseHost)
}

func siteFromHost(host, baseHost string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || strings.EqualFold(host, baseHost) || host == "localhost" {
		return ""
	}
	if net.ParseIP(host) != nil {
		return ""
	}
	i := strings.IndexByte(host, '.')
	if i < 0 {
		return ""
	}
	return host[:i]
}

const notDeployedHTML = `<!doctype html>
<html>
<head><meta charset="utf-8"><title>Site not deployed</title></head>
<body style="font-family: system-ui, sans-serif; max-width: 32rem; margin: 4rem auto;">
<h1>Nothing here yet</h1>
<p>This site hasn't been deployed. From your site directory, run:</p>
<pre>shared deploy</pre>
</body>
</html>
`

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	site := s.siteFromRequest(r)
	if site == "" {
		if r.URL.Path == "/" {
			s.writeHome(w)
			return
		}
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if !validSite(site) {
		writeErr(w, http.StatusBadRequest, "invalid site name")
		return
	}

	root, err := filepath.Abs(filepath.Join(s.DataDir, "sites", site))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(notDeployedHTML))
		return
	}

	cleaned := path.Clean("/" + r.URL.Path)
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(cleaned)))
	if err != nil || (target != root && !strings.HasPrefix(target, root+string(filepath.Separator))) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	info, err := os.Stat(target)
	if err == nil && info.IsDir() {
		target = filepath.Join(target, "index.html")
		info, err = os.Stat(target)
	}
	if err != nil || info.IsDir() {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	f, err := os.Open(target)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	defer f.Close()
	// Count page views, not asset fetches: only GETs of HTML documents.
	if r.Method == http.MethodGet && strings.HasSuffix(target, ".html") {
		s.meta.countView(site)
	}
	http.ServeContent(w, r, target, info.ModTime(), f)
}

func (s *Server) handleSharedTypes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(web.SharedTypes)
}

// handleSharedJS injects live routing configuration; only SDK calls, not raw
// host-absolute fetches, automatically resolve against the current site prefix.
func (s *Server) handleSharedJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(s.injectURLConfig(web.SharedJS, false))
}

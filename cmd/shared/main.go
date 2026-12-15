package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/sdelcore/shared/internal/web"
	"github.com/sdelcore/shared/skills"
)

const usage = `usage: shared <command> [arguments]

commands:
  deploy [dir] [--name NAME] [--server URL] [--force]
                                              deploy a site directory
  list [--server URL]                         list deployed sites
  open NAME [--server URL]                    print and open a site URL
  rm NAME [--server URL]                      delete a site and its data
  rollback NAME [--server URL]                roll back to the previous version
  versions NAME [--server URL]                list a site's saved versions
  backup [file] [--server URL]                download a tarball of all server data
  init [dir]                                  scaffold a new site directory
  skill install [--force] [--server URL]      install the shared-sites skill
  server list | add NAME URL | use NAME      manage saved server profiles
  server set-project NAME|URL                set this project's server
  doctor [--server URL|--profile NAME] [--json] diagnose selected server
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "deploy":
		cmdDeploy(os.Args[2:])
	case "list":
		cmdList(os.Args[2:])
	case "open":
		cmdOpen(os.Args[2:])
	case "rm":
		cmdRm(os.Args[2:])
	case "rollback":
		cmdRollback(os.Args[2:])
	case "versions":
		cmdVersions(os.Args[2:])
	case "backup":
		cmdBackup(os.Args[2:])
	case "init":
		cmdInit(os.Args[2:])
	case "skill":
		cmdSkill(os.Args[2:])
	case "server":
		cmdServer(os.Args[2:])
	case "doctor":
		cmdDoctor(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "shared: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "shared: "+format+"\n", args...)
	os.Exit(1)
}

func cmdDeploy(args []string) {
	fs := flag.NewFlagSet("deploy", flag.ExitOnError)
	name := fs.String("name", "", "site name (default: directory base name)")
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	force := fs.Bool("force", false, "overwrite without checking who deployed last")
	dryRun := fs.Bool("dry-run", false, "preview replacement without deploying or writing local state")
	parseFlags(fs, args)

	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)

	}

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	abs, err := filepath.Abs(dir)
	if err != nil {
		fatal("%v", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		fatal("%v", err)
	}
	if !info.IsDir() {
		fatal("%s is not a directory", dir)
	}
	if *name == "" {
		*name = strings.ToLower(filepath.Base(abs))
	}

	tarball, err := buildTarball(abs)
	if err != nil {
		fatal("packing %s: %v", dir, err)
	}

	deployer := deployerIdentity(abs)
	prevSeq := loadDeployState(abs, *name, *server)
	hadLocalState := prevSeq > 0
	hasPrevVersion := hadLocalState
	localFiles, err := packagedFiles(tarball.Bytes())
	if err != nil {
		fatal("reading package snapshot: %v", err)
	}
	remote, manifestStatus, manifestErr := remoteManifest(*server, *name)
	if *dryRun {
		if manifestErr != nil {
			fatal("manifest request failed: %s", friendlyNetworkError(manifestErr))
		}
		if manifestStatus == http.StatusNotFound {
			fatal("server does not support /api/manifest; dry-run cannot safely guess")
		}
		if manifestStatus != http.StatusOK {
			fatal("manifest request failed: HTTP %d", manifestStatus)
		}
		fmt.Fprintln(os.Stderr, "NOTICE: deploy replaces the complete remote site; files absent from this package will be removed.")
		printPlan(os.Stdout, localFiles, remote.Files)
		return
	}
	if manifestErr == nil && manifestStatus == http.StatusOK {
		if !hadLocalState {
			prevSeq = remote.Version
			hasPrevVersion = true
		}
		fmt.Fprintln(os.Stderr, "NOTICE: deploy replaces the complete remote site; files absent from this package will be removed.")
		fmt.Fprintln(os.Stderr, "Removal preview:")
		printPlan(os.Stderr, localFiles, remote.Files)
	} else if manifestStatus == http.StatusNotFound {
		fmt.Fprintln(os.Stderr, "NOTICE: deploy replaces the complete remote site; files absent from this package will be removed.")
		fmt.Fprintln(os.Stderr, "shared: server has no manifest endpoint; removal preview unavailable; proceeding with legacy deploy")
	} else if manifestErr != nil {
		fatal("manifest request failed: %s", friendlyNetworkError(manifestErr))
	} else {
		fatal("manifest request failed: HTTP %d; refusing deployment without a reliable preview", manifestStatus)
	}
	provenance := sourceProvenance(abs)

	// With no local deploy state (fresh checkout, new machine) the server
	// cannot check for us, so ask it who deployed last and warn if it wasn't
	// this identity.
	if !hadLocalState && !*force {
		if cur := currentDeploy(*server, *name); cur != nil && cur.Deployer != "" && cur.Deployer != deployer {
			if !confirm(fmt.Sprintf("%s was last deployed by %s at %s — overwrite?", *name, cur.Deployer, cur.Time)) {
				fatal("deploy cancelled")
			}
		}
	}

	endpoint := strings.TrimRight(*server, "/") + "/api/deploy?site=" + url.QueryEscape(*name)
	data := tarball.Bytes()
	status, body := postDeploy(endpoint, data, deployer, prevSeq, hasPrevVersion, *force, provenance)

	if status == http.StatusConflict {
		var c struct {
			Deployer string `json:"deployer"`
			Time     string `json:"time"`
		}
		json.Unmarshal(body, &c)
		if c.Deployer == "" {
			c.Deployer = "someone else"
		}
		if c.Time == "" {
			c.Time = "an unknown time"
		}
		if !confirm(fmt.Sprintf("%s was deployed by %s at %s since your last deploy — overwrite?", *name, c.Deployer, c.Time)) {
			fatal("deploy cancelled")
		}
		status, body = postDeploy(endpoint, data, deployer, prevSeq, hasPrevVersion, true, provenance)
	}

	if status < 200 || status > 299 {
		fatal("deploy failed: %s", serverError(body, http.StatusText(status)))
	}
	var out struct {
		URL     string `json:"url"`
		Version int64  `json:"version"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.URL == "" {
		fatal("unexpected response: %s", strings.TrimSpace(string(body)))
	}
	if out.Version > 0 {
		saveDeployState(abs, *name, *server, out.Version)
		if err := saveReceipt(abs, provenance, *name, out.Version, out.URL, *server); err != nil {
			fmt.Fprintf(os.Stderr, "shared: warning: saving recovery receipt: %v\n", err)
		}
	}
	fmt.Fprintf(os.Stderr, "Deployed %s v%d from %s (commit %s, dirty=%t, untracked=%t). Recovery receipt: %s\n", *name, out.Version, abs, provenance.Commit, provenance.Dirty, provenance.Untracked, filepath.Join(abs, ".shared", "receipt.json"))
	fmt.Fprintf(os.Stderr, "Recovery: shared rollback %s --server %s (requires a retained previous version).\n", *name, *server)
	if provenance.Repository == "" {
		fmt.Fprintln(os.Stderr, "Source is not in a Git repository, or Git is unavailable. Deployment is not a source backup.")
	}
	fmt.Println(out.URL)
}

func postDeploy(endpoint string, data []byte, deployer string, prevSeq int64, hasPrev bool, force bool, provenance provenance) (int, []byte) {
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		fatal("%v", err)
	}
	req.Header.Set("Content-Type", "application/gzip")
	if deployer != "" {
		req.Header.Set("X-Shared-Deployer", deployer)
	}
	if hasPrev {
		req.Header.Set("X-Shared-Prev-Version", strconv.FormatInt(prevSeq, 10))
	}
	if force {
		req.Header.Set("X-Shared-Force", "1")
	}
	req.Header.Set("X-Shared-Provenance", provenanceHeader(provenance))
	resp, err := httpClient(true).Do(req)
	if err != nil {
		fatal("%s", friendlyNetworkError(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

// deployerIdentity is the git email configured for dir (repo-local config
// wins) plus the machine's user@host, or just user@host without git.
func deployerIdentity(dir string) string {
	name := os.Getenv("USER")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	if name == "" {
		name = "unknown"
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	id := name + "@" + host
	if out, err := exec.Command("git", "-C", dir, "config", "user.email").Output(); err == nil {
		if email := strings.TrimSpace(string(out)); email != "" {
			return email + " (" + id + ")"
		}
	}
	return id
}

type deployInfo struct {
	Seq      int64  `json:"seq"`
	Time     string `json:"time"`
	Deployer string `json:"deployer"`
	Source   string `json:"source"`
}

func currentDeploy(server, name string) *deployInfo {
	resp, err := httpClient(false).Get(strings.TrimRight(server, "/") + "/api/versions?site=" + url.QueryEscape(name))
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var out struct {
		Current *deployInfo `json:"current"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil
	}
	return out.Current
}

func confirm(prompt string) bool {
	fmt.Fprintf(os.Stderr, "%s [y/N] ", prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

type deployState struct {
	Deploys map[string]int64 `json:"deploys"`
}

func stateFile(dir string) string {
	return filepath.Join(dir, ".shared", "state.json")
}

func stateKey(name, server string) string {
	return name + "@" + strings.TrimRight(server, "/")
}

func loadDeployState(dir, name, server string) int64 {
	data, err := os.ReadFile(stateFile(dir))
	if err != nil {
		return 0
	}
	var st deployState
	if json.Unmarshal(data, &st) != nil {
		return 0
	}
	return st.Deploys[stateKey(name, server)]
}

func saveDeployState(dir, name, server string, seq int64) {
	st := deployState{}
	if data, err := os.ReadFile(stateFile(dir)); err == nil {
		json.Unmarshal(data, &st)
	}
	if st.Deploys == nil {
		st.Deploys = map[string]int64{}
	}
	st.Deploys[stateKey(name, server)] = seq
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(stateFile(dir)), 0o755); err != nil {
		return
	}
	os.WriteFile(stateFile(dir), b, 0o644)
}

func buildTarball(root string) (*bytes.Buffer, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	files := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		base := d.Name()
		if strings.HasPrefix(base, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() && base == "node_modules" {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Stat(path)
			if err != nil {
				return fmt.Errorf("broken symlink %s: %w", rel, err)
			}
			if target.IsDir() {
				return fmt.Errorf("symlink to directory not supported: %s", rel)
			}
			if !target.Mode().IsRegular() {
				return fmt.Errorf("symlink to non-regular file: %s", rel)
			}
			info = target
		} else if !d.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", rel)
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := io.Copy(tw, f); err != nil {
			return err
		}
		files++
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	if files == 0 {
		return nil, fmt.Errorf("no files to deploy in %s", root)
	}
	return &buf, nil
}

func cmdList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	resp, err := httpClient(false).Get(strings.TrimRight(*server, "/") + "/api/sites")
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		fatal("list failed: %s", serverError(body, resp.Status))
	}
	var out struct {
		Sites []struct {
			Name      string `json:"name"`
			UpdatedAt string `json:"updatedAt"`
			Bytes     int64  `json:"bytes"`
			Views     int64  `json:"views"`
			Deployer  string `json:"deployer"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		fatal("unexpected response: %s", strings.TrimSpace(string(body)))
	}
	if len(out.Sites) == 0 {
		fmt.Println("(none)")
		return
	}
	for _, site := range out.Sites {
		deployer := site.Deployer
		if deployer == "" {
			deployer = "-"
		}
		fmt.Printf("%s\t%s\t%d views\t%s\t%s\n", site.Name, humanSize(site.Bytes), site.Views, deployer, site.UpdatedAt)
	}
}

// siteURLFromServer reads the live URL of one site from the server's own
// listing, so the CLI never has to know whether the server uses subdomains or
// path routing.
func siteURLFromServer(server, name string) (string, bool) {
	resp, err := httpClient(false).Get(strings.TrimRight(server, "/") + "/api/sites")
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", false
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", false
	}
	var out struct {
		Sites []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", false
	}
	for _, site := range out.Sites {
		if site.Name == name && site.URL != "" {
			return site.URL, true
		}
	}
	return "", false
}

func cmdOpen(args []string) {
	fs := flag.NewFlagSet("open", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: shared open NAME [--server URL]")
		os.Exit(2)
	}
	name := fs.Arg(0)

	// Only the server knows its URL mode and external origin. Never open an
	// invented subdomain when discovery fails or the site does not exist.
	siteURL, ok := siteURLFromServer(*server, name)
	if !ok {
		fatal("server did not report a URL for %q; check shared doctor and shared list, or update an older server", name)
	}
	fmt.Println(siteURL)
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", siteURL).Start()
	case "darwin":
		exec.Command("open", siteURL).Start()
	default:
		exec.Command("xdg-open", siteURL).Start()
	}
}

func cmdRm(args []string) {
	fs := flag.NewFlagSet("rm", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: shared rm NAME [--server URL]")
		os.Exit(2)
	}
	name := fs.Arg(0)

	endpoint := strings.TrimRight(*server, "/") + "/api/sites/" + url.PathEscape(name)
	req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
	if err != nil {
		fatal("%v", err)
	}
	resp, err := httpClient(false).Do(req)
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		fatal("rm failed: %s", serverError(body, resp.Status))
	}
	fmt.Printf("deleted %s\n", name)
}

func cmdRollback(args []string) {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: shared rollback NAME [--server URL]")
		os.Exit(2)
	}
	name := fs.Arg(0)

	endpoint := strings.TrimRight(*server, "/") + "/api/rollback?site=" + url.QueryEscape(name)
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		fatal("%v", err)
	}
	req.Header.Set("X-Shared-Deployer", deployerIdentity("."))
	resp, err := httpClient(false).Do(req)
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		fatal("rollback failed: %s", serverError(body, resp.Status))
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.URL == "" {
		fatal("unexpected response: %s", strings.TrimSpace(string(body)))
	}
	fmt.Println(out.URL)
}

func cmdVersions(args []string) {
	fs := flag.NewFlagSet("versions", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: shared versions NAME [--server URL]")
		os.Exit(2)
	}
	name := fs.Arg(0)

	resp, err := httpClient(false).Get(strings.TrimRight(*server, "/") + "/api/versions?site=" + url.QueryEscape(name))
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		fatal("versions failed: %s", serverError(body, resp.Status))
	}
	var out struct {
		Current  *deployInfo `json:"current"`
		Versions []struct {
			Timestamp int64 `json:"timestamp"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		fatal("unexpected response: %s", strings.TrimSpace(string(body)))
	}
	if out.Current != nil {
		deployer := out.Current.Deployer
		if deployer == "" {
			deployer = "unknown"
		}
		fmt.Printf("current\tv%d\t%s (%s)\t%s\n", out.Current.Seq, deployer, out.Current.Source, out.Current.Time)
	}
	if len(out.Versions) == 0 {
		fmt.Println("(none)")
		return
	}
	for _, v := range out.Versions {
		fmt.Printf("%d\t%s\n", v.Timestamp, time.Unix(v.Timestamp, 0).Format(time.RFC3339))
	}
}

func cmdBackup(args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args)

	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	dest := ""
	if fs.NArg() > 0 {
		dest = fs.Arg(0)

	}
	if dest == "" {
		dest = "shared-backup-" + time.Now().Format("20060102-150405") + ".tar.gz"
	}

	resp, err := httpClient(true).Get(strings.TrimRight(*server, "/") + "/api/export")
	if err != nil {
		fatal("%v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(resp.Body)
		fatal("backup failed: %s", serverError(body, resp.Status))
	}

	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fatal("%v", err)
	}
	n, err := io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fatal("writing %s: %v", dest, err)
	}
	fmt.Printf("%s\t%s\n", dest, humanSize(n))
}

func cmdInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	agent := fs.String("agent", "claude", "agent skill location: claude, pi, codex, or agents")
	template := fs.String("template", "basic", "starter template: basic, report, proposal, or dashboard")
	parseFlags(fs, args)

	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fatal("%v", err)
	}

	starter, err := web.StarterFiles(*template)
	if err != nil {
		fatal("%v", err)
	}
	skillRel := map[string]string{"claude": ".claude/skills", "pi": ".pi/skills", "codex": ".codex/skills", "agents": ".agents/skills"}[*agent]
	if skillRel == "" {
		fatal("unknown agent %q (choose claude, pi, codex, or agents)", *agent)
	}
	files := []struct {
		path    string
		content []byte
	}{}
	for name, content := range starter {
		clean := filepath.Clean(filepath.FromSlash(name))
		if name == "" || clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			fatal("unsafe starter path %q", name)
		}
		files = append(files, struct {
			path    string
			content []byte
		}{filepath.Join(dir, clean), content})
	}
	files = append(files, struct {
		path    string
		content []byte
	}{filepath.Join(dir, skillRel, "shared-sites", "SKILL.md"), embeddedSkill()})
	for _, file := range files {
		if _, err := os.Lstat(file.path); err == nil {
			fmt.Printf("skip %s (exists)\n", file.path)
			continue
		} else if !os.IsNotExist(err) {
			fatal("%v", err)
		}
		if err := os.MkdirAll(filepath.Dir(file.path), 0o755); err != nil {
			fatal("%v", err)
		}
		if err := os.WriteFile(file.path, file.content, 0o644); err != nil {
			fatal("writing %s: %v", file.path, err)
		}
		fmt.Printf("wrote %s\n", file.path)
	}
}

func embeddedSkill() []byte {
	body, err := skills.Get(skills.SharedSites)
	if err != nil {
		fatal("%v", err)
	}
	return body
}

// fetchSkill pulls the skill from the server so the installed copy matches the
// server that is actually running, not the version this CLI was built from.
func fetchSkill(server, name string) ([]byte, error) {
	client := httpClient(false)
	resp, err := client.Get(strings.TrimRight(server, "/") + "/api/skills/" + name)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	// An older server has no skills endpoint and a proxy may answer with an
	// error page, so require the frontmatter a skill file always starts with.
	if !bytes.HasPrefix(body, []byte("---\n")) {
		return nil, fmt.Errorf("not a skill file")
	}
	return body, nil
}

func cmdSkill(args []string) {
	if len(args) < 1 || args[0] != "install" {
		fmt.Fprintln(os.Stderr, "usage: shared skill install [--force] [--server URL]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("skill install", flag.ExitOnError)
	force := fs.Bool("force", false, "overwrite an existing skill file")
	agent := fs.String("agent", "claude", "target agent: claude, pi, codex, or agents")
	dir := fs.String("dir", "", "explicit destination directory")
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	parseFlags(fs, args[1:])
	choice, choiceErr := chooseServer(*server, *profile)
	if choiceErr != nil {
		fatal("%v", choiceErr)
	}
	*server = choice.URL

	home, err := os.UserHomeDir()
	if err != nil {
		fatal("%v", err)
	}
	dest := ""
	if *dir != "" {
		dest = filepath.Join(*dir, "shared-sites", "SKILL.md")
	} else if dest, err = skillDestination(*agent, home); err != nil {
		fatal("%v", err)
	}
	if _, err := os.Lstat(dest); err == nil && !*force {
		fmt.Printf("skip %s (exists; --force to overwrite)\n", dest)
		return
	} else if err != nil && !os.IsNotExist(err) {
		fatal("%v", err)
	}

	body, err := fetchSkill(*server, skills.SharedSites)
	source := *server
	if err != nil {
		fmt.Fprintf(os.Stderr, "shared: fetching skill from %s: %v (using built-in copy)\n", *server, err)
		body, source = embeddedSkill(), "built-in copy"
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		fatal("writing %s: %v", dest, err)
	}
	if err := skillSidecar(dest, source, body); err != nil {
		fatal("writing provenance: %v", err)
	}
	fmt.Printf("wrote %s (from %s, sha256 %s)\n", dest, source, hashBytes(body))
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func serverError(body []byte, status string) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		return e.Error
	}
	if msg := strings.TrimSpace(string(body)); msg != "" {
		return msg
	}
	return status
}

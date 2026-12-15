package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/sdelcore/shared/internal/buildinfo"
)

func httpClient(long bool) *http.Client {
	t := 15 * time.Second
	if long {
		t = 2 * time.Minute
	}
	return &http.Client{Timeout: t}
}

func friendlyNetworkError(err error) string {
	var n *net.OpError
	if errors.As(err, &n) {
		switch {
		case errors.Is(n.Err, syscall.ECONNREFUSED):
			return "connection refused; check that the Shared server is running and reachable"
		case errors.Is(n.Err, syscall.ETIMEDOUT):
			return "connection timed out; check the server URL and network/VPN"
		}
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return fmt.Sprintf("DNS lookup failed for %s; check the server hostname or VPN", dns.Name)
	}
	if strings.Contains(strings.ToLower(err.Error()), "certificate") || strings.Contains(strings.ToLower(err.Error()), "tls") {
		return "TLS verification failed; check the server certificate and HTTPS configuration"
	}
	return err.Error()
}

func cmdServer(args []string) {
	if len(args) == 0 {
		fatal("usage: shared server list|add NAME URL|use NAME|set-project NAME|URL")
	}
	global, err := globalConfigPath()
	if err != nil {
		fatal("%v", err)
	}
	c, err := readConfig(global)
	if os.IsNotExist(err) {
		c = serverConfig{Profiles: map[string]string{}}
	} else if err != nil {
		fatal("%v", err)
	}
	if c.Profiles == nil {
		c.Profiles = map[string]string{}
	}
	switch args[0] {
	case "list":
		names := make([]string, 0, len(c.Profiles))
		for name := range c.Profiles {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			mark := " "
			if c.Active == name {
				mark = "*"
			}
			fmt.Printf("%s %s\t%s\n", mark, name, c.Profiles[name])
		}
	case "add":
		if len(args) != 3 {
			fatal("usage: shared server add NAME URL")
		}
		if err := validateProfileName(args[1]); err != nil {
			fatal("%v", err)
		}
		u, err := validateServerURL(args[2])
		if err != nil {
			fatal("%v", err)
		}
		c.Profiles[args[1]] = u
		if err := writeConfig(global, c); err != nil {
			fatal("%v", err)
		}
	case "use":
		if len(args) != 2 {
			fatal("usage: shared server use NAME")
		}
		if _, ok := c.Profiles[args[1]]; !ok {
			fatal("unknown server profile %q", args[1])
		}
		c.Active = args[1]
		if err := writeConfig(global, c); err != nil {
			fatal("%v", err)
		}
	case "set-project":
		if len(args) != 2 {
			fatal("usage: shared server set-project NAME|URL")
		}
		project, err := filepath.Abs(".shared/config.json")
		if err != nil {
			fatal("%v", err)
		}
		pc := serverConfig{}
		if old, err := readConfig(project); err == nil {
			pc = old
		} else if !os.IsNotExist(err) {
			fatal("%v", err)
		}
		if err := validateProfileName(args[1]); err == nil {
			if _, ok := c.Profiles[args[1]]; !ok {
				fatal("unknown server profile %q", args[1])
			}
			pc.Profile, pc.Server = args[1], ""
		} else {
			u, e := validateServerURL(args[1])
			if e != nil {
				fatal("%v", e)
			}
			pc.Server, pc.Profile = u, ""
		}
		if err := writeConfig(project, pc); err != nil {
			fatal("%v", err)
		}
	default:
		fatal("unknown server action %q", args[0])
	}
}

type serverInfo struct {
	Version      string          `json:"version"`
	SDKVersion   string          `json:"sdkVersion"`
	SkillHash    string          `json:"skillHash"`
	URLMode      string          `json:"urlMode"`
	PathPrefix   string          `json:"pathPrefix"`
	BaseHost     string          `json:"baseHost"`
	PublicOrigin string          `json:"publicOrigin"`
	Features     map[string]bool `json:"features"`
}

func doctorReport(choice serverChoice) map[string]any {
	result := map[string]any{"selectedSource": choice.Source, "server": choice.URL, "clientVersion": buildinfo.Version(), "clientSkillHash": hashBytes(embeddedSkill()), "installedSkills": installedSkillInfo(), "reachable": false}
	resp, err := httpClient(false).Get(choice.URL + "/api/info")
	if err != nil {
		result["error"] = friendlyNetworkError(err)
		return result
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		result["error"] = "server returned " + resp.Status + "; confirm the target and update an older server if /api/info is unavailable"
		return result
	}
	var info serverInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		result["error"] = "invalid /api/info response"
		return result
	}
	hash, hashErr := hex.DecodeString(info.SkillHash)
	if info.Version == "" || info.SDKVersion == "" || hashErr != nil || len(hash) != sha256.Size || (info.URLMode != "path" && info.URLMode != "subdomain") {
		result["error"] = "invalid /api/info contract; this may not be a compatible Shared server"
		return result
	}
	result["reachable"] = true
	result["version"], result["sdkVersion"], result["skillHash"] = info.Version, info.SDKVersion, info.SkillHash
	result["urlMode"], result["pathPrefix"], result["baseHost"], result["publicOrigin"] = info.URLMode, info.PathPrefix, info.BaseHost, info.PublicOrigin
	features := map[string]bool{}
	for _, key := range []string{"db", "uploads", "ws", "identity", "chat", "images"} {
		features[key] = info.Features[key]
	}
	result["features"] = features
	for _, value := range result["installedSkills"].(map[string]any) {
		entry := value.(map[string]string)
		entry["status"] = "differs from server"
		if entry["sha256"] == info.SkillHash {
			entry["status"] = "matches server"
		}
	}
	return result
}

func cmdDoctor(args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	server := fs.String("server", "", "shared server URL")
	profile := fs.String("profile", "", "saved server profile")
	asJSON := fs.Bool("json", false, "print JSON")
	parseFlags(fs, args)
	if fs.NArg() != 0 {
		fatal("usage: shared doctor [--server URL|--profile NAME] [--json]")
	}
	choice, err := chooseServer(*server, *profile)
	if err != nil {
		fatal("%v", err)
	}
	result := doctorReport(choice)
	if *asJSON {
		b, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(b))
	} else {
		fmt.Printf("Server: %s (%s)\n", choice.URL, choice.Source)
		fmt.Printf("Client version: %v\nClient skill hash: %v\n", result["clientVersion"], result["clientSkillHash"])
		for _, key := range []string{"version", "sdkVersion", "skillHash", "urlMode", "pathPrefix", "baseHost", "publicOrigin", "features"} {
			if value, ok := result[key]; ok {
				fmt.Printf("%s: %v\n", key, value)
			}
		}
		installed := result["installedSkills"].(map[string]any)
		for _, agent := range []string{"claude", "pi", "codex", "agents"} {
			if value, ok := installed[agent]; ok {
				entry := value.(map[string]string)
				fmt.Printf("Installed %s: %s sha256=%s (%s; source=%s)\n", agent, entry["path"], entry["sha256"], entry["status"], entry["source"])
			}
		}
		if len(installed) == 0 {
			fmt.Println("No installed Shared skills found.")
		}
		if problem, ok := result["error"]; ok {
			fmt.Printf("Error: %v\n", problem)
		}
	}
	if _, failed := result["error"]; failed {
		os.Exit(1)
	}
}

func installedSkillInfo() map[string]any {
	home, err := os.UserHomeDir()
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for _, agent := range []string{"claude", "pi", "codex", "agents"} {
		path, err := skillDestination(agent, home)
		if err != nil {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		entry := map[string]string{"path": path, "sha256": hashBytes(body)}
		if meta, err := os.ReadFile(path + ".provenance.json"); err == nil {
			var values map[string]string
			if json.Unmarshal(meta, &values) == nil {
				entry["source"] = values["source"]
				entry["recordedHash"] = values["sha256"]
			}
		}
		out[agent] = entry
	}
	return out
}

func hashBytes(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func skillSidecar(path, source string, body []byte) error {
	data, _ := json.MarshalIndent(map[string]string{"source": source, "sha256": hashBytes(body)}, "", "  ")
	return os.WriteFile(path+".provenance.json", append(data, '\n'), 0o644)
}

func skillDestination(agent, home string) (string, error) {
	base := map[string]string{"claude": ".claude/skills", "pi": ".pi/agent/skills", "codex": ".codex/skills", "agents": ".agents/skills"}[agent]
	if base == "" {
		return "", fmt.Errorf("unknown agent %q (choose claude, pi, codex, or agents)", agent)
	}
	return filepath.Join(home, filepath.FromSlash(base), "shared-sites", "SKILL.md"), nil
}

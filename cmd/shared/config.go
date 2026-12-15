package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const localServer = "http://localhost:8787"

var profileNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type serverConfig struct {
	Active   string            `json:"active,omitempty"`
	Profiles map[string]string `json:"profiles,omitempty"`
	Server   string            `json:"server,omitempty"`
	Profile  string            `json:"profile,omitempty"`
}

type serverChoice struct {
	URL    string `json:"url"`
	Source string `json:"source"`
}

func validateServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("invalid server URL (expected an http(s) URL without credentials, query, or fragment)")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("invalid server URL port")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func validateProfileName(name string) error {
	if !profileNameRE.MatchString(name) {
		return fmt.Errorf("invalid profile name %q", name)
	}
	return nil
}

func globalConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "shared", "config.json"), nil
}

func readConfig(path string) (serverConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return serverConfig{}, err
	}
	var c serverConfig
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return c, fmt.Errorf("reading %s: expected a configuration object", path)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, fmt.Errorf("reading %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return c, fmt.Errorf("reading %s: unexpected trailing data", path)
	}
	if c.Server != "" && c.Profile != "" {
		return c, fmt.Errorf("reading %s: choose either server or profile, not both", path)
	}
	for name, raw := range c.Profiles {
		if err := validateProfileName(name); err != nil {
			return c, fmt.Errorf("reading %s: %w", path, err)
		}
		if _, err := validateServerURL(raw); err != nil {
			return c, fmt.Errorf("reading %s, profile %s: %w", path, name, err)
		}
	}
	if c.Server != "" {
		if _, err := validateServerURL(c.Server); err != nil {
			return c, fmt.Errorf("reading %s: %w", path, err)
		}
	}
	return c, nil
}

func writeConfig(path string, c serverConfig) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

func nearestProjectConfig() (string, serverConfig, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", serverConfig{}, err
	}
	for {
		path := filepath.Join(dir, ".shared", "config.json")
		c, err := readConfig(path)
		if err == nil {
			if (c.Server == "" && c.Profile == "") || c.Active != "" || len(c.Profiles) != 0 {
				return "", c, fmt.Errorf("reading %s: project configuration must select a server or profile", path)
			}
			return path, c, nil
		}
		if !os.IsNotExist(err) {
			return "", c, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", serverConfig{}, os.ErrNotExist
}

func chooseServer(explicit, profile string) (serverChoice, error) {
	if explicit != "" {
		u, err := validateServerURL(explicit)
		return serverChoice{u, "--server"}, err
	}
	if profile != "" {
		if err := validateProfileName(profile); err != nil {
			return serverChoice{}, err
		}
		path, err := globalConfigPath()
		if err != nil {
			return serverChoice{}, err
		}
		c, err := readConfig(path)
		if err != nil {
			return serverChoice{}, fmt.Errorf("reading profiles: %w", err)
		}
		raw, ok := c.Profiles[profile]
		if !ok {
			return serverChoice{}, fmt.Errorf("unknown server profile %q", profile)
		}
		u, err := validateServerURL(raw)
		return serverChoice{u, "--profile " + profile}, err
	}
	if raw := os.Getenv("SHARED_SERVER"); raw != "" {
		u, err := validateServerURL(raw)
		return serverChoice{u, "SHARED_SERVER"}, err
	}
	if path, c, err := nearestProjectConfig(); err == nil {
		if c.Profile != "" {
			choice, err := chooseServer("", c.Profile)
			choice.Source = "project config " + path + " (profile " + c.Profile + ")"
			return choice, err
		}
		if c.Server != "" {
			u, e := validateServerURL(c.Server)
			return serverChoice{u, "project config"}, e
		}
	} else if !os.IsNotExist(err) {
		return serverChoice{}, err
	}
	path, err := globalConfigPath()
	if err != nil {
		return serverChoice{}, err
	}
	c, err := readConfig(path)
	if err == nil && c.Active != "" {
		choice, err := chooseServer("", c.Active)
		choice.Source = "active profile " + c.Active
		return choice, err
	}
	if err != nil && !os.IsNotExist(err) {
		return serverChoice{}, fmt.Errorf("reading profiles: %w", err)
	}
	return serverChoice{localServer, "default"}, nil
}

// parseFlags accepts options on either side of positional arguments. An explicit
// -- ends option processing, including for directory names beginning with '-'.
func parseFlags(fs *flag.FlagSet, args []string) error {
	var opts, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			name := strings.TrimLeft(strings.SplitN(arg, "=", 2)[0], "-")
			option := fs.Lookup(name)
			if option == nil {
				return fs.Parse([]string{arg})
			}
			opts = append(opts, arg)
			boolean, isBoolean := option.Value.(interface{ IsBoolFlag() bool })
			if !strings.Contains(arg, "=") && !(isBoolean && boolean.IsBoolFlag()) {
				if i+1 >= len(args) {
					return fs.Parse(opts)
				}
				i++
				opts = append(opts, args[i])
			}
		} else {
			positional = append(positional, arg)
		}
	}
	// Keep positional arguments beginning with '-' literal after reordering.
	if len(positional) > 0 {
		opts = append(opts, "--")
	}
	return fs.Parse(append(opts, positional...))
}

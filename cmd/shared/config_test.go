package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestChooseServerPrecedenceAndValidation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SHARED_SERVER", "https://environment.example")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	projectDir := t.TempDir()
	project := filepath.Join(projectDir, ".shared", "config.json")
	if err := writeConfig(project, serverConfig{Server: "https://project.example"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	got, err := chooseServer("https://explicit.example", "missing")
	if err != nil || got.URL != "https://explicit.example" || got.Source != "--server" {
		t.Fatalf("explicit choice = %#v, %v", got, err)
	}
	got, err = chooseServer("", "")
	if err != nil || got.URL != "https://environment.example" {
		t.Fatalf("environment choice = %#v, %v", got, err)
	}
	t.Setenv("SHARED_SERVER", "")
	got, err = chooseServer("", "")
	if err != nil || got.URL != "https://project.example" {
		t.Fatalf("project choice = %#v, %v", got, err)
	}
	if _, err := validateServerURL("https://user:secret@example.com"); err == nil {
		t.Fatal("credentials were accepted in server URL")
	}
}

func TestProfileConfigRoundTripAndNoFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := globalConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	c := serverConfig{Active: "work", Profiles: map[string]string{"work": "https://shared.example"}}
	if err := writeConfig(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	choice, err := chooseServer("", got.Active)
	if err != nil || choice.URL != "https://shared.example" || choice.Source != "--profile work" {
		t.Fatalf("choice = %#v, %v", choice, err)
	}
	if _, err := chooseServer("", "unknown"); err == nil {
		t.Fatal("unknown profile silently fell back")
	}
}

func TestParseFlagsAcceptsOptionsAroundPositionals(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	server := fs.String("server", "", "server")
	profile := fs.String("profile", "", "profile")
	if err := parseFlags(fs, []string{"site", "--server", "https://example.test", "--profile=work"}); err != nil {
		t.Fatal(err)
	}
	if fs.NArg() != 1 || fs.Arg(0) != "site" || *server != "https://example.test" || *profile != "work" {
		t.Fatalf("parsed args=%v server=%q profile=%q", fs.Args(), *server, *profile)
	}
}

func TestSkillDestination(t *testing.T) {
	for agent, suffix := range map[string]string{
		"claude": ".claude/skills/shared-sites/SKILL.md",
		"pi":     ".pi/agent/skills/shared-sites/SKILL.md",
		"codex":  ".codex/skills/shared-sites/SKILL.md",
		"agents": ".agents/skills/shared-sites/SKILL.md",
	} {
		got, err := skillDestination(agent, "/home/test")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join("/home/test", filepath.FromSlash(suffix)) {
			t.Errorf("%s destination = %s", agent, got)
		}
	}
	if _, err := skillDestination("unknown", "/tmp"); err == nil {
		t.Fatal("unknown agent accepted")
	}
}

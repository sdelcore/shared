package web

import (
	"embed"
	"fmt"
)

//go:embed starters/*
var starterFiles embed.FS

// StarterFiles returns a fresh copy of the static files for a named starter.
// The basic starter intentionally matches the original shared init page.
func StarterFiles(name string) (map[string][]byte, error) {
	if name == "basic" {
		return map[string][]byte{"index.html": append([]byte(nil), InitIndexHTML...)}, nil
	}
	if name != "report" && name != "proposal" && name != "dashboard" {
		return nil, fmt.Errorf("unknown starter %q (choose basic, report, proposal, or dashboard)", name)
	}

	root := "starters/" + name + "/"
	paths := []string{"index.html", "styles.css"}
	if name == "proposal" {
		paths = append(paths, "review.js")
	}
	files := make(map[string][]byte, len(paths))
	for _, path := range paths {
		content, err := starterFiles.ReadFile(root + path)
		if err != nil {
			return nil, fmt.Errorf("read %s starter: %w", name, err)
		}
		files[path] = content
	}
	return files, nil
}

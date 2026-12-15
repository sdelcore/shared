package web

import (
	"bytes"
	"reflect"
	"testing"
)

func TestStarterFilesInventories(t *testing.T) {
	want := map[string][]string{
		"basic":     {"index.html"},
		"report":    {"index.html", "styles.css"},
		"proposal":  {"index.html", "review.js", "styles.css"},
		"dashboard": {"index.html", "styles.css"},
	}
	for name, expected := range want {
		t.Run(name, func(t *testing.T) {
			files, err := StarterFiles(name)
			if err != nil {
				t.Fatal(err)
			}
			if got := keys(files); !reflect.DeepEqual(got, expected) {
				t.Fatalf("files %v, want %v", got, expected)
			}
			for path, content := range files {
				if len(content) == 0 {
					t.Errorf("%s is empty", path)
				}
			}
			if name == "basic" && !bytes.Equal(files["index.html"], InitIndexHTML) {
				t.Fatal("basic starter differs from InitIndexHTML")
			}
		})
	}
	first, _ := StarterFiles("basic")
	first["index.html"][0] = 'X'
	second, _ := StarterFiles("basic")
	if bytes.Equal(first["index.html"], second["index.html"]) {
		t.Fatal("starter files share mutable backing data")
	}
}

func TestStarterFilesUnknownName(t *testing.T) {
	if files, err := StarterFiles("unknown"); err == nil || files != nil {
		t.Fatalf("got (%v, %v), want (nil, error)", files, err)
	}
}

func keys(files map[string][]byte) []string {
	result := make([]string, 0, len(files))
	for name := range files {
		result = append(result, name)
	}
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j] < result[i] {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

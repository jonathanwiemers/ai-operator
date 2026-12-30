package planarea

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAreasFile checks that the areas file breaks no rule, a shortened
// description included, and that every path in it exists. By default it checks this repo's file against this repo. With
// AREAS_FILE and AREAS_ROOT set (both), it checks that file against that
// checkout, which is how another repo's file is checked.
func TestAreasFile(t *testing.T) {
	file := filepath.FromSlash("../../" + File)
	root := filepath.FromSlash("../..")
	envFile, envRoot := os.Getenv("AREAS_FILE"), os.Getenv("AREAS_ROOT")
	switch {
	case envFile != "" && envRoot != "":
		file, root = envFile, envRoot
	case envFile != "":
		t.Fatal("AREAS_FILE is set but AREAS_ROOT is not: set both or none")
	case envRoot != "":
		t.Fatal("AREAS_ROOT is set but AREAS_FILE is not: set both or none")
	}
	for _, m := range checkAreasFile(t, file, root) {
		t.Error(m)
	}
}

// checkAreasFile parses the file and returns one message per broken rule and
// per listed path that matches nothing under root. A file nobody can read
// fails t.
func checkAreasFile(t *testing.T, file, root string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	areas, problems, err := Parse(b)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	var out []string
	for _, p := range problems {
		out = append(out, p.String())
	}
	for _, a := range areas {
		for _, p := range a.Paths {
			full := filepath.Join(root, filepath.FromSlash(p))
			if !strings.ContainsAny(p, "*?[") {
				if _, err := os.Stat(full); err != nil {
					out = append(out, fmt.Sprintf("area %q: path %s matches nothing", a.Name, p))
				}
				continue
			}
			// Glob matches files and folders alike, also in the last segment.
			if m, err := filepath.Glob(full); err != nil || len(m) == 0 {
				out = append(out, fmt.Sprintf("area %q: path %s matches nothing", a.Name, p))
			}
		}
	}
	return out
}

func TestCheckAreasFile(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"web/src", "docs/guides"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "web/src/A.vue"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(body string) string {
		f := filepath.Join(t.TempDir(), "areas.yaml")
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}

	ok := write("areas:\n  - name: Good\n    paths: [web/src/A.vue, docs/guides, 'web/*/A.vue', 'docs/gui*', 'web/s?c']\n")
	if m := checkAreasFile(t, ok, root); len(m) != 0 {
		t.Errorf("existing paths reported missing: %v", m)
	}

	bad := write("areas:\n  - name: Desk plans\n    description: " + strings.Repeat("ä", 201) + "\n    paths: [web/src/Gone.vue, web/src/A.vue, 'docs/none*']\n  - name: Other\n    paths: [gone/dir]\n  - paths: [/x]\n")
	got := checkAreasFile(t, bad, root)
	want := []string{
		"Desk plans (entry 1): description is longer than 200 characters",
		"entry 3: name is empty",
		"entry 3: path 1 starts with /",
		`area "Desk plans": path web/src/Gone.vue matches nothing`,
		`area "Desk plans": path docs/none* matches nothing`,
		`area "Other": path gone/dir matches nothing`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("messages = %q, want %q", got, want)
	}
}

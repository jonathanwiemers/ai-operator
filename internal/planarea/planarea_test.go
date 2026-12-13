package planarea

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestParse(t *testing.T) {
	got, err := Parse([]byte(`# The project's areas.
areas:
  - name: "  Desk plans "
    description: " The New plan page, the plan chat and drafts. "
    paths:
      - web/src/views/PlanNew.vue
      - internal/ui/
      - internal/runner/plan*.go
      - docs/[a-c]?.md
  - name: Überblick
`))
	want := []aiv1.PlanArea{
		{Name: "Desk plans", Description: "The New plan page, the plan chat and drafts.",
			Paths: []string{"web/src/views/PlanNew.vue", "internal/ui/", "internal/runner/plan*.go", "docs/[a-c]?.md"}},
		{Name: "Überblick"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Parse: %+v, %v", got, err)
	}
	for _, empty := range []string{"", "\n# nothing yet\n", "areas: []", "areas:"} {
		if got, err := Parse([]byte(empty)); err != nil || got == nil || len(got) != 0 {
			t.Errorf("%q: %#v, %v", empty, got, err)
		}
	}
}

// entry is a file with the one area given as YAML flow mapping fields.
func entry(fields string) string {
	return "areas:\n  - {" + fields + "}\n"
}

// areasFile is a file with n areas named a0…a(n-1).
func areasFile(n int) string {
	var b strings.Builder
	b.WriteString("areas:\n")
	for i := range n {
		fmt.Fprintf(&b, "  - name: a%d\n", i)
	}
	return b.String()
}

// pathsOf is an entry with n paths "p".
func pathsOf(n int) string {
	return entry("name: x, paths: [" + strings.TrimSuffix(strings.Repeat("p, ", n), ", ") + "]")
}

func TestParseLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ä", n) }
	// A file of exactly n bytes, padded with a comment.
	sized := func(n int) string {
		head := "areas: []\n#"
		return head + strings.Repeat("x", n-len(head))
	}
	for _, c := range []struct {
		name, file, err string
	}{
		{"name 60", entry("name: " + long(60)), ""},
		{"name 61", entry("name: " + long(61)), "areas[0].name is longer than 60 characters"},
		{"name empty", entry("name: '  '"), "areas[0].name is empty"},
		{"name missing", entry("description: d"), "areas[0].name is empty"},
		{"name two lines", entry(`name: "a\nb"`), "areas[0].name has more than one line"},
		{"name CR", entry(`name: "a\rb"`), "areas[0].name has more than one line"},
		{"name general", entry("name: gEnErAl"), `areas[0].name "gEnErAl" is reserved for plans without an area`},
		{"name General", areasFile(3) + "  - name: General\n", `areas[3].name "General" is reserved for plans without an area`},
		{"duplicate", areasFile(2) + "  - name: ' A1'\n", `areas[2].name "A1" repeats areas[1]`},
		{"description 200", entry("name: x, description: " + long(200)), ""},
		{"description 201", entry("name: x, description: " + long(201)), "areas[0].description is longer than 200 characters"},
		{"description two lines", entry(`name: x, description: "a\nb"`), "areas[0].description has more than one line"},
		{"paths 20", pathsOf(20), ""},
		{"paths 21", pathsOf(21), "areas[0].paths has more than 20 entries"},
		{"path 200", entry("name: x, paths: [" + strings.Repeat("ö", 200) + "]"), ""},
		{"path 201", entry("name: x, paths: [a, " + strings.Repeat("ö", 201) + "]"), "areas[0].paths[1] is longer than 200 characters"},
		{"path empty", entry("name: x, paths: ['']"), "areas[0].paths[0] is empty"},
		{"path two lines", entry(`name: x, paths: ["a\nb"]`), "areas[0].paths[0] has more than one line"},
		{"path absolute", entry("name: x, paths: [/etc]"), "areas[0].paths[0] starts with /"},
		{"path dotdot", entry("name: x, paths: [a, b, a/../b]"), "areas[0].paths[2] contains .."},
		{"path trailing dotdot", entry("name: x, paths: [a/..]"), "areas[0].paths[0] contains .."},
		{"path dots in a name", entry("name: x, paths: [a..b/c.., ./d]"), ""},
		{"path double star", entry("name: x, paths: ['web/**/x.vue']"), "areas[0].paths[0] contains **, which is not supported"},
		{"path bad pattern", entry("name: x, paths: ['a/[']"), "areas[0].paths[0] is not a valid pattern"},
		{"areas 50", areasFile(50), ""},
		{"areas 51", areasFile(51), "the file has more than 50 areas"},
		{"64 KiB", sized(MaxBytes), ""},
		{"64 KiB + 1", sized(MaxBytes + 1), "the file is larger than 64 KiB"},
		{"unknown top-level key", "areas: []\nfeatures: []\n", `unknown field "features"`},
		{"unknown entry key", entry("name: x, owner: y"), `unknown field "owner"`},
		{"duplicate key", "areas: []\nareas: []\n", `"areas" already set`},
		{"syntax error", "areas:\n  - name: x\n  - name: [y\n", "line 3"},
		{"not a list", "areas: x\n", "cannot unmarshal string"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Parse([]byte(c.file))
			switch {
			case c.err == "" && (err != nil || got == nil):
				t.Errorf("Parse: %v", err)
			case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err) || got != nil):
				t.Errorf("Parse: %v, %v; want %q", got, err, c.err)
			}
		})
	}
	if _, err := Parse([]byte(sized(MaxBytes + 1))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
}

// Check judges one area on its own, relative to the entry.
func TestCheck(t *testing.T) {
	for a, want := range map[*aiv1.PlanArea]string{
		{Name: " Docs "}:                      "",
		{Name: ""}:                            "name is empty",
		{Name: "Docs", Paths: []string{"/x"}}: "paths[0] starts with /",
		{Name: "Docs", Description: "a\nb"}:   "description has more than one line",
	} {
		err := Check(*a)
		if (want == "" && err != nil) || (want != "" && (err == nil || err.Error() != want)) {
			t.Errorf("%+v: %v, want %q", *a, err, want)
		}
	}
}

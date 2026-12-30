package planarea

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestParse(t *testing.T) {
	got, problems, err := Parse([]byte(`# The project's areas.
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
	if err != nil || problems != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Parse: %+v, %v, %v", got, problems, err)
	}
	for _, empty := range []string{"", "\n# nothing yet\n", "areas: []", "areas:"} {
		if got, problems, err := Parse([]byte(empty)); err != nil || problems != nil || got == nil || len(got) != 0 {
			t.Errorf("%q: %#v, %v, %v", empty, got, problems, err)
		}
	}
}

// What the file accepted before Parse kept the valid areas: the typed decode
// read numbers and booleans as text and matched keys without regard to case.
func TestParseScalarsAndKeys(t *testing.T) {
	for entry, want := range map[string]aiv1.PlanArea{
		"name: 2048":                       {Name: "2048"},
		"name: 1.10":                       {Name: "1.1"},
		"name: 1e8":                        {Name: "1e+08"},
		"name: .inf":                       {Name: "+Inf"},
		"name: true":                       {Name: "true"},
		"name: 2026-01-02":                 {Name: "2026-01-02"},
		"name: x, description: 5":          {Name: "x", Description: "5"},
		"name: x, description: null":       {Name: "x"},
		"name: x, paths: [1, 1.10, false]": {Name: "x", Paths: []string{"1", "1.1", "false"}},
		"name: x, paths: null":             {Name: "x"},
		"Name: x":                          {Name: "x"},
		"name: a, Name: b":                 {Name: "a"},
	} {
		got, problems, err := Parse([]byte("areas:\n  - {" + entry + "}\n"))
		if err != nil || problems != nil || !reflect.DeepEqual(got, []aiv1.PlanArea{want}) {
			t.Errorf("%s: %+v, %v, %v; want %+v", entry, got, problems, err, want)
		}
	}
	got, problems, err := Parse([]byte("Areas:\n  - name: x\n"))
	if err != nil || problems != nil || len(got) != 1 {
		t.Errorf("Areas: %+v, %v, %v", got, problems, err)
	}
}

// This input emptied the list: one description over 200 characters made
// Parse reject all 16 areas.
func TestParseLongDescription(t *testing.T) {
	b, err := os.ReadFile("testdata/areas-long-description.yaml")
	if err != nil {
		t.Fatal(err)
	}
	areas, problems, err := Parse(b)
	if err != nil || len(areas) != 16 {
		t.Fatalf("Parse: %d areas, %v; want 16", len(areas), err)
	}
	want := []Problem{{Entry: 12, Name: "Loading dock", Message: "description is longer than 200 characters", Effect: EffectShortened}}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %+v, want %+v", problems, want)
	}
	d := areas[11].Description
	if utf8.RuneCountInString(d) != 200 || !strings.HasSuffix(d, "…") || !strings.HasPrefix(d, "Wähle die Rampe") {
		t.Errorf("description has %d characters: %q", utf8.RuneCountInString(d), d)
	}
	for _, a := range areas {
		if err := Check(a); err != nil {
			t.Errorf("%s: %v", a.Name, err)
		}
	}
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
	return "{name: x, paths: [" + strings.TrimSuffix(strings.Repeat("p, ", n), ", ") + "]}"
}

// Every limit of an entry, between two valid areas that stay.
func TestParseLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ä", n) }
	for _, c := range []struct {
		name, entry string
		want        []string // the messages, none for a valid entry
	}{
		{"name 60", "{name: " + long(60) + "}", nil},
		{"name 61", "{name: " + long(61) + "}", []string{"name is longer than 60 characters"}},
		{"name empty", "{name: '  '}", []string{"name is empty"}},
		{"name missing", "{description: d}", []string{"name is empty"}},
		{"name null", "{name: null}", []string{"name is empty"}},
		{"name list", "{name: [a]}", []string{"name is not a text"}},
		{"name two lines", `{name: "a\nb"}`, []string{"name has more than one line"}},
		{"name CR", `{name: "a\rb"}`, []string{"name has more than one line"}},
		{"name general", "{name: gEnErAl}", []string{`name "gEnErAl" is reserved for plans without an area`}},
		{"duplicate", "{name: ' FIRST'}", []string{`name "FIRST" repeats entry 1`}},
		{"description 200", "{name: x, description: " + long(200) + "}", nil},
		{"description two lines", `{name: x, description: "a\nb"}`, []string{"description has more than one line"}},
		{"description mapping", "{name: x, description: {a: b}}", []string{"description is not a text"}},
		{"description 201 and a path", "{name: x, description: " + long(201) + ", paths: [/a]}",
			[]string{"description is longer than 200 characters", "path 1 starts with /"}},
		{"paths 20", pathsOf(20), nil},
		{"paths 21", pathsOf(21), []string{"more than 20 paths"}},
		{"paths text", "{name: x, paths: a}", []string{"paths is not a list"}},
		{"path list", "{name: x, paths: [a, [b]]}", []string{"path 2 is not a text"}},
		{"path 200", "{name: x, paths: [" + long(200) + "]}", nil},
		{"path 201", "{name: x, paths: [a, " + long(201) + "]}", []string{"path 2 is longer than 200 characters"}},
		{"path empty", "{name: x, paths: ['']}", []string{"path 1 is empty"}},
		{"path two lines", `{name: x, paths: ["a\nb"]}`, []string{"path 1 has more than one line"}},
		{"path absolute", "{name: x, paths: [/etc]}", []string{"path 1 starts with /"}},
		{"path dotdot", "{name: x, paths: [a, b, a/../b]}", []string{"path 3 contains .."}},
		{"path trailing dotdot", "{name: x, paths: [a/..]}", []string{"path 1 contains .."}},
		{"path dots in a name", "{name: x, paths: [a..b/c.., ./d]}", nil},
		{"path double star", "{name: x, paths: ['web/**/x.vue']}", []string{"path 1 contains **, which is not supported"}},
		{"path bad pattern", "{name: x, paths: ['a/[']}", []string{"path 1 is not a valid pattern"}},
		{"unknown key", "{name: x, owner: y}", []string{`unknown key "owner"`}},
		{"unknown null key", "{name: x, ~: y}", []string{`unknown key "null"`}},
		{"unknown long key", "{name: x, \"a\\n" + strings.Repeat("b", 80) + "\": y}",
			[]string{`unknown key "a ` + strings.Repeat("b", 57) + `…"`}},
		{"two faults", "{description: d, paths: [/a, ../b]}",
			[]string{"name is empty", "path 1 starts with /", "path 2 contains .."}},
		{"null", "null", []string{"name is empty"}},
		{"text", "x", []string{"not a mapping"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, problems, err := Parse([]byte("areas:\n  - name: First\n  - " + c.entry + "\n  - name: Last\n"))
			areas := 3
			if c.want != nil {
				areas = 2
			}
			if err != nil || len(got) != areas || got[0].Name != "First" || got[areas-1].Name != "Last" {
				t.Fatalf("Parse: %+v, %v; want %d areas", got, err, areas)
			}
			var messages []string
			for _, p := range problems {
				messages = append(messages, p.Message)
				if p.Entry != 2 || p.Effect != EffectLeftOut || utf8.RuneCountInString(p.Name) > 60 || strings.Contains(p.Name, "\n") {
					t.Errorf("problem %+v", p)
				}
			}
			if !reflect.DeepEqual(messages, c.want) {
				t.Errorf("messages = %q, want %q", messages, c.want)
			}
		})
	}
}

// An entry that is left out does not reserve its name.
func TestParseRepeatedName(t *testing.T) {
	got, problems, err := Parse([]byte("areas:\n  - {name: Docs, paths: [/a]}\n  - {name: docs, description: kept}\n  - name: DOCS\n"))
	if err != nil || !reflect.DeepEqual(got, []aiv1.PlanArea{{Name: "docs", Description: "kept"}}) {
		t.Errorf("areas = %+v, %v", got, err)
	}
	want := []Problem{
		{Entry: 1, Name: "Docs", Message: "path 1 starts with /", Effect: EffectLeftOut},
		{Entry: 3, Name: "DOCS", Message: `name "DOCS" repeats entry 2`, Effect: EffectLeftOut},
	}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %+v, want %+v", problems, want)
	}
}

// What is wrong with the file as a whole: a problem that leaves the areas, or
// an error and no areas.
func TestParseFile(t *testing.T) {
	// A file of exactly n bytes, padded with a comment.
	sized := func(n int) string {
		head := "areas: []\n#"
		return head + strings.Repeat("x", n-len(head))
	}
	for _, c := range []struct {
		name, file   string
		areas        int
		problem, err string
	}{
		{"areas 50", areasFile(50), 50, "", ""},
		{"areas 51", areasFile(51), 50, "more than 50 areas, only the first 50 are read", ""},
		{"unknown top-level key", areasFile(2) + "features: []\n", 2, `unknown key "features"`, ""},
		{"64 KiB", sized(MaxBytes), 0, "", ""},
		{"64 KiB + 1", sized(MaxBytes + 1), 0, "", "the file is larger than 64 KiB"},
		{"duplicate key", "areas: []\nareas: []\n", 0, "", `"areas" already set`},
		{"duplicate nested key", areasFile(1) + "  - {name: x, name: y}\n", 0, "", `"name" already set`},
		{"syntax error", "areas:\n  - name: x\n  - name: [y\n", 0, "", "line 3"},
		{"not a list", "areas: x\n", 0, "", "areas is not a list"},
		{"top level list", "- name: x\n", 0, "", "the file is not a mapping"},
		{"top level text", "hello\n", 0, "", "the file is not a mapping"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, problems, err := Parse([]byte(c.file))
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) || strings.Contains(err.Error(), "\n") || got != nil || problems != nil {
					t.Errorf("Parse: %v, %v, %v; want %q", got, problems, err, c.err)
				}
				return
			}
			var want []Problem
			if c.problem != "" {
				want = []Problem{{Message: c.problem}}
			}
			if err != nil || got == nil || len(got) != c.areas || !reflect.DeepEqual(problems, want) {
				t.Errorf("Parse: %d areas, %+v, %v; want %d, %+v", len(got), problems, err, c.areas, want)
			}
		})
	}
	if _, _, err := Parse([]byte(sized(MaxBytes + 1))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
}

// Changing a limit without the text for the agents fails.
func TestRules(t *testing.T) {
	for _, want := range []string{
		File,
		fmt.Sprintf("at most %d areas", maxAreas),
		fmt.Sprintf("at most %d KiB", MaxBytes>>10),
		fmt.Sprintf("1 to %d characters", maxName),
		fmt.Sprintf("`description`: one line, at most %d characters", maxDescription),
		fmt.Sprintf("`paths`: at most %d, each one line of at most %d characters", maxPaths, maxPath),
		"`" + general + "`",
	} {
		if !strings.Contains(Rules, want) {
			t.Errorf("Rules does not say %q", want)
		}
	}
}

func TestProblemString(t *testing.T) {
	for p, want := range map[Problem]string{
		{Message: "areas is not a list"}:                          "the file: areas is not a list",
		{Entry: 4, Message: "name is empty"}:                      "entry 4: name is empty",
		{Entry: 2, Name: "Docs", Message: "path 1 starts with /"}: "Docs (entry 2): path 1 starts with /",
	} {
		if got := p.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

// Check judges one area on its own, relative to the entry.
func TestCheck(t *testing.T) {
	for a, want := range map[*aiv1.PlanArea]string{
		{Name: " Docs "}:                      "",
		{Name: ""}:                            "name is empty",
		{Name: "Docs", Paths: []string{"/x"}}: "path 1 starts with /",
		{Name: "Docs", Description: "a\nb"}:   "description has more than one line",
		{Paths: []string{"/x"}}:               "name is empty",
	} {
		err := Check(*a)
		if (want == "" && err != nil) || (want != "" && (err == nil || err.Error() != want)) {
			t.Errorf("%+v: %v, want %q", *a, err, want)
		}
	}
}

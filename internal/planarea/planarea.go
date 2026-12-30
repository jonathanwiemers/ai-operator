// Package planarea reads a project's areas file, .ai-operator/areas.yaml:
// the parts of the project a plan can be about, offered on the Desk's New
// plan page. Parse keeps the valid areas of a file and lists what is wrong
// with the rest; Check judges one area, so a plan's area gets the same
// limits as the file's. Rules tells the limits to an agent.
package planarea

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	// The generic decode of the library sigs.k8s.io/yaml is built on: it
	// tells an integer from a float, which that package's JSON does not.
	yaml "sigs.k8s.io/yaml/goyaml.v2"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// File is the areas file's path on the project's default branch.
const File = ".ai-operator/areas.yaml"

// Limits of the areas file and its entries. Rules states them for agents.
const (
	MaxBytes       = 64 << 10
	maxAreas       = 50
	maxName        = 60
	maxDescription = 200
	maxPaths       = 20
	maxPath        = 200
	general        = "General"
	maxReason      = 300 // of an error's text, which can quote the file
)

// Rules tells an agent that edits an areas file what the file may contain.
const Rules = `Rules of ` + "`" + File + "`" + `, which the run checks:
- One key, ` + "`areas`" + `, with a list of at most 50 areas. The file has at most 64 KiB.
- An area has the keys ` + "`name`, `description` and `paths`" + `, and no others. Only ` + "`name`" + ` is required.
- ` + "`name`" + `: one line, 1 to 60 characters, unique without regard to case, and not ` + "`General`" + `, which is reserved.
- ` + "`description`" + `: one line, at most 200 characters. When it would get longer, shorten it instead of adding to it.
- ` + "`paths`" + `: at most 20, each one line of at most 200 characters, relative to the repository. ` + "`*`, `?` and `[…]`" + ` match within one path segment. No ` + "`**`, no leading `/`, no `..`" + `.`

// ErrTooLarge is the error of a file larger than MaxBytes.
var ErrTooLarge = errors.New("the file is larger than 64 KiB")

// Parse returns the areas of the file b to offer, in file order, with names
// and descriptions trimmed, and every broken rule. An area whose only fault
// is a too-long description is offered with the description cut; one with
// any other fault is left out. An error means that nobody can read the file:
// it is too large, no valid YAML (a key written twice included), or not a
// mapping with a list of areas. Without an error the areas are never nil; an
// empty file has none.
func Parse(b []byte) ([]aiv1.PlanArea, []Problem, error) {
	if len(b) > MaxBytes {
		return nil, nil, ErrTooLarge
	}
	entries, problems, err := decode(b)
	if err != nil {
		return nil, nil, err
	}
	if len(entries) > maxAreas {
		problems = append(problems, Problem{
			Message: fmt.Sprintf("more than %d areas, only the first %d are read", maxAreas, maxAreas)})
		entries = entries[:maxAreas]
	}
	areas := make([]aiv1.PlanArea, 0, len(entries))
	offered := make([]int, 0, len(entries)) // the entry of each area, from 1
	for i, e := range entries {
		a, broken := readEntry(e)
		for j, b := range areas {
			if strings.EqualFold(a.Name, b.Name) {
				broken = append(broken, fmt.Sprintf("name %q repeats entry %d", a.Name, offered[j]))
			}
		}
		effect := EffectLeftOut
		if len(broken) == 0 || len(broken) == 1 && broken[0] == descriptionTooLong {
			effect = EffectShortened
			a.Description = shorten(a.Description, maxDescription)
			areas, offered = append(areas, a), append(offered, i+1)
		}
		for _, m := range broken {
			problems = append(problems, Problem{Entry: i + 1, Name: label(a.Name), Message: m, Effect: effect})
		}
	}
	return areas, problems, nil
}

// decode returns the entries of the file and a problem for each unknown key
// next to them.
func decode(b []byte) (entries []any, problems []Problem, err error) {
	var doc any
	if err := yaml.UnmarshalStrict(b, &doc); err != nil {
		return nil, nil, errors.New(shorten(oneLine(err.Error()), maxReason))
	}
	if doc == nil {
		return nil, nil, nil
	}
	top, ok := doc.(map[any]any)
	if !ok {
		return nil, nil, errors.New("the file is not a mapping with the key areas")
	}
	for _, f := range fields(top) {
		if !strings.EqualFold(f.key, "areas") {
			problems = append(problems, Problem{Message: unknownKey(f.key)})
			continue
		}
		if entries, ok = f.value.([]any); !ok && f.value != nil {
			return nil, nil, errors.New("areas is not a list")
		}
	}
	return entries, problems, nil
}

// readEntry returns the area of one entry, trimmed, and every rule the entry
// breaks except the one on repeated names. A number or boolean is read as
// text, and keys match without regard to case.
func readEntry(e any) (a aiv1.PlanArea, broken []string) {
	m, ok := e.(map[any]any)
	if !ok && e != nil {
		return a, []string{"not a mapping"}
	}
	var name, desc, paths, unknown []string // what each part breaks
	for _, f := range fields(m) {
		switch {
		case strings.EqualFold(f.key, "name"):
			name = readText(f, &a.Name)
		case strings.EqualFold(f.key, "description"):
			desc = readText(f, &a.Description)
		case strings.EqualFold(f.key, "paths"):
			a.Paths, paths = readPaths(f.value)
		default:
			unknown = append(unknown, unknownKey(f.key))
		}
	}
	a.Name, a.Description = strings.TrimSpace(a.Name), strings.TrimSpace(a.Description)
	// A value of the wrong type is not judged as an empty one too.
	if name == nil {
		name = checkName(a.Name)
	}
	if desc == nil {
		desc = checkDescription(a.Description)
	}
	if paths == nil {
		paths = checkPaths(a.Paths)
	}
	return a, slices.Concat(name, desc, paths, unknown)
}

// readText sets to to the text of f, and reports a list or mapping. An empty
// value keeps to.
func readText(f field, to *string) []string {
	s, ok := text(f.value)
	if !ok {
		return []string{strings.ToLower(f.key) + " is not a text"}
	}
	if f.value != nil {
		*to = s
	}
	return nil
}

// readPaths returns the paths of an entry. With a value of the wrong type it
// returns none and what is wrong.
func readPaths(v any) (paths, broken []string) {
	list, ok := v.([]any)
	if !ok && v != nil {
		return nil, []string{"paths is not a list"}
	}
	for i, p := range list {
		s, ok := text(p)
		if !ok && i < maxPaths {
			broken = append(broken, fmt.Sprintf("path %d is not a text", i+1))
		}
		paths = append(paths, s)
	}
	return paths, broken
}

// field is one key of a mapping with its value.
type field struct {
	key   string
	value any
}

// fields returns the fields of m sorted by key, so that of two spellings of
// one key the lower-case one comes last and wins.
func fields(m map[any]any) []field {
	byKey := make(map[string]any, len(m))
	for k, v := range m {
		s, _ := text(k)
		if k == nil {
			s = "null"
		}
		byKey[s] = v
	}
	out := make([]field, 0, len(byKey))
	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		out = append(out, field{k, byKey[k]})
	}
	return out
}

// text returns a scalar as sigs.k8s.io/yaml writes it into a string field,
// and false for a list or mapping. An empty value is an empty text.
func text(v any) (string, bool) {
	switch v := v.(type) {
	case nil:
		return "", true
	case []any, map[any]any:
		return "", false
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 32), true
	default:
		return fmt.Sprint(v), true
	}
}

// unknownKey is the message on a key the file does not have.
func unknownKey(key string) string { return fmt.Sprintf("unknown key %q", label(key)) }

// label is a name or key from the file as prompts and pages show it: on one
// line and at most maxName characters.
func label(s string) string { return shorten(oneLine(s), maxName) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// shorten cuts s to n characters, the last one "…", when it has more.
func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// Check returns the first way a breaks the limits of one area ("name is
// empty", "path 2 contains .."). Name and description are judged trimmed.
func Check(a aiv1.PlanArea) error {
	for _, broken := range [][]string{
		checkName(strings.TrimSpace(a.Name)),
		checkDescription(strings.TrimSpace(a.Description)),
		checkPaths(a.Paths),
	} {
		if len(broken) > 0 {
			return errors.New(broken[0])
		}
	}
	return nil
}

// checkName returns every rule the trimmed name breaks.
func checkName(name string) (broken []string) {
	if name == "" {
		return []string{"name is empty"}
	}
	if strings.ContainsAny(name, "\r\n") {
		broken = append(broken, "name has more than one line")
	}
	if utf8.RuneCountInString(name) > maxName {
		broken = append(broken, fmt.Sprintf("name is longer than %d characters", maxName))
	}
	if strings.EqualFold(name, general) {
		broken = append(broken, fmt.Sprintf("name %q is reserved for plans without an area", name))
	}
	return broken
}

// descriptionTooLong is the one rule an area can break and still be offered.
var descriptionTooLong = fmt.Sprintf("description is longer than %d characters", maxDescription)

// checkDescription returns every rule the trimmed description breaks.
func checkDescription(desc string) (broken []string) {
	if strings.ContainsAny(desc, "\r\n") {
		broken = append(broken, "description has more than one line")
	}
	if utf8.RuneCountInString(desc) > maxDescription {
		broken = append(broken, descriptionTooLong)
	}
	return broken
}

// checkPaths returns every rule the paths break. Of too many paths it checks
// the first maxPaths.
func checkPaths(paths []string) (broken []string) {
	if len(paths) > maxPaths {
		broken = append(broken, fmt.Sprintf("more than %d paths", maxPaths))
		paths = paths[:maxPaths]
	}
	for i, p := range paths {
		for _, m := range checkPath(p) {
			broken = append(broken, fmt.Sprintf("path %d %s", i+1, m))
		}
	}
	return broken
}

// checkPath returns every rule one repo-relative path or pattern breaks.
func checkPath(p string) (broken []string) {
	if p == "" {
		return []string{"is empty"}
	}
	if strings.ContainsAny(p, "\r\n") {
		broken = append(broken, "has more than one line")
	}
	if utf8.RuneCountInString(p) > maxPath {
		broken = append(broken, fmt.Sprintf("is longer than %d characters", maxPath))
	}
	if strings.HasPrefix(p, "/") {
		broken = append(broken, "starts with /")
	}
	if strings.Contains(p, "**") {
		broken = append(broken, "contains **, which is not supported")
	}
	if slices.Contains(strings.Split(p, "/"), "..") {
		broken = append(broken, "contains ..")
	}
	if _, err := path.Match(p, ""); err != nil {
		broken = append(broken, "is not a valid pattern")
	}
	return broken
}

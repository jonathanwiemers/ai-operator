// Package planarea reads a project's areas file, .ai-operator/areas.yaml:
// the parts of the project a plan can be about, offered on the Desk's New
// plan page. Parse checks a whole file and Check one area, so a plan's area
// gets the same limits as the file's.
package planarea

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"sigs.k8s.io/yaml"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// File is the areas file's path on the project's default branch.
const File = ".ai-operator/areas.yaml"

// Limits of the areas file and its entries.
const (
	MaxBytes       = 64 << 10
	maxAreas       = 50
	maxName        = 60
	maxDescription = 200
	maxPaths       = 20
	maxPath        = 200
	general        = "General"
)

// ErrTooLarge is the error of a file larger than MaxBytes.
var ErrTooLarge = errors.New("the file is larger than 64 KiB")

// file is the areas file's shape.
type file struct {
	Areas []aiv1.PlanArea `json:"areas"`
}

// Parse returns the areas of the file b in file order, with names and
// descriptions trimmed. Any error rejects the whole file and is the first
// one found: the YAML library's message, or the entry and field
// ("areas[3].name is empty"). An empty file has no areas; the list is never
// nil without an error.
func Parse(b []byte) ([]aiv1.PlanArea, error) {
	if len(b) > MaxBytes {
		return nil, ErrTooLarge
	}
	var f file
	if err := yaml.UnmarshalStrict(b, &f); err != nil {
		return nil, err
	}
	if len(f.Areas) > maxAreas {
		return nil, fmt.Errorf("the file has more than %d areas", maxAreas)
	}
	areas := make([]aiv1.PlanArea, 0, len(f.Areas))
	for i, a := range f.Areas {
		a.Name, a.Description = strings.TrimSpace(a.Name), strings.TrimSpace(a.Description)
		if err := Check(a); err != nil {
			return nil, fmt.Errorf("areas[%d].%w", i, err)
		}
		for j, b := range areas {
			if strings.EqualFold(a.Name, b.Name) {
				return nil, fmt.Errorf("areas[%d].name %q repeats areas[%d]", i, a.Name, j)
			}
		}
		areas = append(areas, a)
	}
	return areas, nil
}

// Check returns the first way a breaks the limits of one area, relative to
// the entry ("name is empty", "paths[2] contains .."). Name and description
// are judged trimmed.
func Check(a aiv1.PlanArea) error {
	name := strings.TrimSpace(a.Name)
	switch {
	case name == "":
		return errors.New("name is empty")
	case strings.ContainsAny(name, "\r\n"):
		return errors.New("name has more than one line")
	case utf8.RuneCountInString(name) > maxName:
		return fmt.Errorf("name is longer than %d characters", maxName)
	case strings.EqualFold(name, general):
		return fmt.Errorf("name %q is reserved for plans without an area", name)
	}
	desc := strings.TrimSpace(a.Description)
	switch {
	case strings.ContainsAny(desc, "\r\n"):
		return errors.New("description has more than one line")
	case utf8.RuneCountInString(desc) > maxDescription:
		return fmt.Errorf("description is longer than %d characters", maxDescription)
	}
	if len(a.Paths) > maxPaths {
		return fmt.Errorf("paths has more than %d entries", maxPaths)
	}
	for i, p := range a.Paths {
		if err := checkPath(p); err != nil {
			return fmt.Errorf("paths[%d] %w", i, err)
		}
	}
	return nil
}

// checkPath checks one repo-relative path or pattern of an area.
func checkPath(p string) error {
	switch {
	case p == "":
		return errors.New("is empty")
	case strings.ContainsAny(p, "\r\n"):
		return errors.New("has more than one line")
	case utf8.RuneCountInString(p) > maxPath:
		return fmt.Errorf("is longer than %d characters", maxPath)
	case strings.HasPrefix(p, "/"):
		return errors.New("starts with /")
	case strings.Contains(p, "**"):
		return errors.New("contains **, which is not supported")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return errors.New("contains ..")
		}
	}
	if _, err := path.Match(p, ""); err != nil {
		return errors.New("is not a valid pattern")
	}
	return nil
}

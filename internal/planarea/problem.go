package planarea

import "fmt"

// Effect is what a problem does to the area it was found in.
type Effect string

const (
	// EffectShortened: the area is offered with its description cut.
	EffectShortened Effect = "shortened"
	// EffectLeftOut: the area is not offered.
	EffectLeftOut Effect = "leftOut"
)

// Problem is one broken rule of the areas file.
type Problem struct {
	// Entry is the entry's position from 1, 0 for the whole file.
	Entry int `json:"entry"`
	// Name is the entry's name on one line, empty when it has none.
	Name string `json:"name,omitempty"`
	// Message is the broken rule ("name is empty").
	Message string `json:"message"`
	// Effect is what happened to the area, empty for the whole file.
	Effect Effect `json:"effect,omitempty"`
}

// String is the problem on one line: "Docs (entry 2): path 1 starts with /".
func (p Problem) String() string {
	switch {
	case p.Entry == 0:
		return "the file: " + p.Message
	case p.Name == "":
		return fmt.Sprintf("entry %d: %s", p.Entry, p.Message)
	}
	return fmt.Sprintf("%s (entry %d): %s", p.Name, p.Entry, p.Message)
}

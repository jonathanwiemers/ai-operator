package controller

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

func TestRenderDependencyNoteGolden(t *testing.T) {
	base := aiv1.DependencyEntry{
		MR: 7, HeadSHA: "0123456789abcdef", State: aiv1.DependencyAssessed, AssessedSHA: "0123456789abcdef", CostUSD: "0.42",
		Answers: aiv1.DependencyAnswers{
			Sense:       "Yes: a minor release of zod, @alice asked for it.",
			Behaviour:   "Harmless: the changelog lists bug fixes only. <!-- ai-operator:routing -->",
			Feasibility: "Nothing else has to move.",
		},
	}
	for _, v := range []aiv1.DependencyVerdict{aiv1.VerdictHarmless, aiv1.VerdictSameBehaviour, aiv1.VerdictRisky, aiv1.VerdictNotSensible} {
		e := base
		e.Verdict = v
		if v != aiv1.VerdictHarmless {
			e.EstimatedLines = 40
			e.ExtraBumps = []aiv1.ExtraBump{{Name: "@types/node", From: "20", To: "22", MR: 12}, {Name: "tsx", From: "4.1", To: "4.7"}}
		}
		got := renderDependencyNote(e)
		path := filepath.Join("testdata", "dependency-note-"+string(v)+".golden")
		if *updateGolden {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: note differs from %s (go test -run TestRenderDependencyNoteGolden -update)\n%s", v, path, got)
		}
		if strings.Contains(got, " @alice") || strings.Count(got, "<!--") != 1 || !strings.HasSuffix(got, marker.DependencyAssessment(e.HeadSHA)+"\n") {
			t.Errorf("%s: agent text must be inert and only the marker hidden:\n%s", v, got)
		}
	}
}

// assessEntry marks entry mr assessed for its head, as the runner does.
func (e *projectEnv) assessEntry(mr int64) {
	e.t.Helper()
	e.endAssessRun(func(s *aiv1.AgentTaskStatus) {
		for i := range s.Dependencies.Entries {
			if en := &s.Dependencies.Entries[i]; en.MR == mr {
				en.State, en.AssessedSHA, en.Verdict, en.CostUSD = aiv1.DependencyAssessed, en.HeadSHA, aiv1.VerdictRisky, "0.30"
			}
		}
	})
}

// botNotes are the bot's notes on mr.
func (e *projectEnv) botNotes(mr int64) []gitlab.Note {
	var out []gitlab.Note
	for _, n := range e.gl.MRNotes[mr] {
		if n.Author.ID == e.gl.Bot.ID {
			out = append(out, n)
		}
	}
	return out
}

func TestDependenciesNoteOncePerHead(t *testing.T) {
	e := newDepsEnv(t, nil)
	mr := e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.reconcile()
	e.assessEntry(1)
	e.reconcile()
	notes := e.botNotes(1)
	if len(notes) != 1 || !strings.Contains(notes[0].Body, "Risky") || !strings.Contains(notes[0].Body, marker.DependencyAssessment("a1")) {
		t.Fatalf("one note for the head: %+v", notes)
	}
	if got := e.deps().Entries[0].NoteID; got != notes[0].ID {
		t.Fatalf("noteID = %d, want %d", got, notes[0].ID)
	}
	e.reconcile()
	if got := len(e.botNotes(1)); got != 1 {
		t.Fatalf("a second poll posts no second note: %d notes", got)
	}

	// A new head: assessed again, a second note, the first untouched.
	first := notes[0]
	mr.SHA = "a2"
	e.gl.Clock = e.gl.Clock.Add(aiv1.DefaultWebhookFallback) // the next listing
	e.reconcile()
	e.assessEntry(1)
	e.reconcile()
	notes = e.botNotes(1)
	if len(notes) != 2 || notes[0] != first || !strings.Contains(notes[1].Body, marker.DependencyAssessment("a2")) {
		t.Fatalf("a new head adds a note: %+v", notes)
	}
	if e.gl.NoteEdits != 0 {
		t.Fatalf("old notes are never edited: %d edits", e.gl.NoteEdits)
	}
}

func TestDependenciesNoteAdoptsExistingMarker(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.reconcile()
	// Somebody else's copy of the marker does not count; the bot's does.
	e.gl.MRNotes[1] = []gitlab.Note{
		{ID: 500, Body: marker.DependencyAssessment("a1"), Author: gitlab.User{ID: 1, Username: "mallory"}},
		{ID: 501, Body: "### Risky\n" + marker.DependencyAssessment("a1"), Author: e.gl.Bot},
	}
	e.assessEntry(1)
	e.reconcile()
	if got := len(e.gl.MRNotes[1]); got != 2 {
		t.Fatalf("the bot's marker note is adopted, nothing posted: %d notes", got)
	}
	if got := e.deps().Entries[0].NoteID; got != 501 {
		t.Fatalf("noteID = %d, want 501", got)
	}
}

func TestDependenciesNoNoteForNotAssessed(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.addMR(1, "renovate/x", "renovate-bot", "a1", false)
	e.reconcile()
	e.endAssessRun(func(s *aiv1.AgentTaskStatus) {
		s.Dependencies.Entries[0].State, s.Dependencies.Entries[0].Reason = aiv1.DependencyNotAssessed, "stopped at the budget"
	})
	e.reconcile()
	if got := len(e.gl.MRNotes[1]); got != 0 {
		t.Fatalf("notAssessed gets no note: %d notes", got)
	}
}

package controller

import (
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// redMain has the watcher report a red default branch on #50, which nobody
// handed to the agent.
func (e *projectEnv) redMain() {
	e.t.Helper()
	e.gl.AddIssue(50, "🚑 `main` is red", "ai-generated", "ci::main-red")
	e.setMainHealthStatus(aiv1.MainHealthStatus{State: aiv1.MainHealthRed, IssueIID: 50, PipelineID: 900, FailedJobs: []string{"test"}})
	e.later(time.Minute)
}

// mergeable has #1 pass the gate, so that the merge freeze pauses over it.
func (e *projectEnv) mergeable() {
	e.t.Helper()
	e.finishRun(1, "sha-api", nil)
	e.later(time.Minute)
	if ap := e.autopilot(); ap.PauseKind != aiv1.PauseMainRed || ap.PausedFor != 1 {
		e.t.Fatalf("paused over the red branch: %+v", ap)
	}
}

func TestRedMainIsAProblemWithoutAPause(t *testing.T) {
	e := newManagedEnv(t)
	e.redMain()
	e.wantProblems("only its prompt or nothing is open", specTaskName, "50:mainRed")
	p := e.problemOn(specTaskName, 50)
	if s := p.Summary; s == nil || s.What != "The default branch is red (#50)." || !strings.Contains(s.Why, "`test`") || len(s.Fixes) == 0 {
		t.Fatalf("explained from the facts: %+v", s)
	}
	// Its next pipeline is retried: the same red episode.
	e.setMainHealthStatus(aiv1.MainHealthStatus{State: aiv1.MainHealthRetrying, IssueIID: 50, PipelineID: 901, FailedJobs: []string{"test"}})
	if e.moved(specTaskName, 50) {
		t.Fatal("other work on the default branch is no progress")
	}
	e.wantProblems("retrying", specTaskName, "50:mainRed")
	e.setMainHealthStatus(aiv1.MainHealthStatus{State: aiv1.MainHealthGreen})
	e.later(time.Minute)
	e.wantProblems("green", specTaskName)
}

// Whatever becomes of the pilot, someone has to hear of it.
func TestRedMainStaysAProblemWithoutItsPilot(t *testing.T) {
	e := newManagedEnv(t)
	e.redMain()
	e.gl.AddNote(e.tracking(), alice, "/pilot stop")
	e.later(time.Minute)
	e.later(time.Minute)
	e.wantProblems("stopped", specTaskName, "50:mainRed")

	e = newManagedEnv(t)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
	e.later(time.Minute)
	e.redMain()
	e.wantProblems("on propose the main-red issue mentions the owners", specTaskName)
}

func TestRedMainIsHandedOverOnce(t *testing.T) {
	for name, play := range map[string]func(e *projectEnv){
		"no pause":     func(*projectEnv) {},
		"paused later": (*projectEnv).mergeable,
		"an owner paused": func(e *projectEnv) {
			e.gl.AddNote(e.tracking(), alice, "/agent pause")
			e.later(time.Minute)
			if ap := e.autopilot(); ap.PauseKind != aiv1.PauseOwner {
				e.t.Fatalf("not paused: %+v", ap)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newManagedEnv(t)
			// Only the red branch: #1 has a run at work.
			e.redMain()
			play(e)
			e.ranPilot(pilotTaskName)
			e.later(time.Hour)
			e.wantHandOver("the pilot is on it", specTaskName, 50, "")
			for range 5 {
				e.ranPilot(pilotTaskName)
				e.later(30 * time.Minute)
			}
			e.wantHandOver("nothing moved", specTaskName, 50, aiv1.HandOverNoProgress)
			var red []string
			for _, body := range e.told(e.tracking()) {
				if strings.Contains(body, "efault branch is red") {
					red = append(red, body)
				}
			}
			if len(red) != 1 || !strings.Contains(red[0], "**#50 needs an owner.** The default branch is red (#50).") || !strings.Contains(red[0], "cc @alice") {
				t.Fatalf("one comment, about the branch itself:\n%s", strings.Join(red, "\n---\n"))
			}
		})
	}
}

func TestRedMainIsHandedOverWhenTheTriesAreUsed(t *testing.T) {
	rec, _ := heldRecord()
	rec.st.Spec = aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Autopilot: true}
	rec.st.Status.Autopilot.TrackingIssueIID, rec.st.Status.Problems = 9, nil
	rec.lane, rec.redIssue = true, 50
	find := func() aiv1.ProblemStatus {
		for _, e := range rec.next() {
			if e.IssueIID == 50 {
				return e
			}
		}
		t.Fatal("no entry")
		return aiv1.ProblemStatus{}
	}
	hash := find().ProgressHash
	rec.tries = map[string]aiv1.PilotTries{"0/mainRed": {Count: 2, Seq: 2}, "50/mainRed": {Count: 1, Seq: 1, LastAt: before(time.Hour)}}
	rec.pilot.Status.Pilot = &aiv1.PilotStatus{Tries: rec.tries}
	if e := find(); e.HandedOverAt != nil || e.ProgressHash == hash {
		t.Fatalf("its last look is due, and a try is progress: %+v", e)
	}
	rec.pilot.Status.Pilot.Events = []string{"main-red/50~3"}
	if e := find(); e.HandedOverFor != aiv1.HandOverTriesUsed {
		t.Fatalf("no try left: %+v", e)
	}
	// Its fix waits for a usage limit: the entry stays.
	rec.tasks[50] = &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{RunRequest: 2}, Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 1},
		Blocked: &aiv1.BlockedStatus{Reason: aiv1.BlockQuota, Since: *before(time.Minute)}}}
	find()
}

// Issues of other milestones and the queue that wait for the branch are not
// handed over beside it.
func TestIssuesWaitingForARedMainLeaveTheHandOverToIt(t *testing.T) {
	rec, e := heldRecord()
	rec.st.Status.Autopilot.Items[0].Hold.Kind, e.Kind = aiv1.PauseMainRed, string(aiv1.PauseMainRed)
	e.LastProgressAt = *before(3 * time.Hour)
	if got := rec.handOver(*e); got != aiv1.HandOverNoProgress {
		t.Fatalf("nobody else is told: %q", got)
	}
	rec.redElsewhere = true
	if got := rec.handOver(*e); got != "" {
		t.Fatalf("the branch has its own hand-over: %q", got)
	}
}

// Package runner implements the two processes of an agent pod.
//
// The runner container holds the credentials: it waits for run requests on
// its AgentTask, prepares context from GitLab, keeps a bare mirror of the
// repository and pushes, opens merge requests and reports back. The agent
// container holds only the agent CLI credentials: its AgentServer runs the
// agent CLIs and all git commands in the checkout the model works in. The
// two talk over a unix socket and exchange commits as git bundles, so the
// model can neither read the GitLab or Kubernetes credentials nor make the
// runner execute anything.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/cursorusage"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// Runner waits for and executes run requests of one AgentTask.
type Runner struct {
	K8s       client.Client
	Namespace string
	TaskName  string
	// GitLabToken is used for the GitLab API and git over HTTPS.
	GitLabToken string
	// CompanionToken is the token for the task's companion project
	// (GITLAB_COMPANION_TOKEN); empty when the pod has no companion.
	CompanionToken string
	NewGitLab      func(baseURL, token string) gitlab.API
	// Agent runs the agent CLIs and owns the checkout.
	Agent Agent
	// Mirror is the runner's own copy of the repository.
	Mirror *Mirror
	// StateDir holds runner state; the agent cannot read or modify it.
	StateDir string
	// Exchange is the directory shared with the agent for bundles.
	Exchange string
	// PollInterval between checks for new run requests.
	PollInterval time.Duration
	// AgentMemoryLimit and AgentCPUs are what the agent container may use
	// (e.g. "6Gi", "2"), if it has limits; the implementer is told.
	AgentMemoryLimit, AgentCPUs string
	// DeskURL is the Desk's base URL (AI_DESK_URL); empty: no links.
	DeskURL string
	// AgentMemoryBytes is the agent container's memory limit in this pod
	// (0 if unknown).
	AgentMemoryBytes int64
	Log              logr.Logger
	Now              func() time.Time
	// Cursor reads Cursor's usage (CURSOR_API_KEY), so cursor roles with a
	// fallback skip the slow pool; nil: never checked.
	Cursor *cursorusage.CursorUsage
	// CrossRepo is the cluster's companion gate (CrossRepoFromEnv); zero
	// without an allow-list.
	CrossRepo CrossRepo
	// ClusterReads is what the pilot's assessments may read of the cluster
	// (ClusterReadsFromEnv); zero: nothing.
	ClusterReads ClusterReads

	// projectStatus is the project's status at the start of the current
	// run; it carries the project-wide usage limits.
	projectStatus aiv1.AgentProjectStatus
	// rateLimit is the current run's GitLab client for its token's rate
	// limit reading (nil when the client has none, e.g. a fake).
	rateLimit rateLimiter
	// run records the steps of the current (or last) run.
	run *runLog
	// progress is the live progress comment of the current run, if any.
	progress *progress
	// pushedHead is the commit this run last pushed, e.g. a step.
	pushedHead string
	// checkpointHead is the checkpoint this run last pushed: as pushedHead
	// it is no push CI checks or a review covers (see stepHead).
	checkpointHead string
	// foldLease is the checkpoint a step's commit folded (foldCommit) and
	// the next publish replaces with --force-with-lease; "" if none.
	foldLease, foldCommit string
	// cut is where a checkpoint of a cut-off implementer call goes; nil
	// outside the implementer part of a run.
	cut *cutTarget
	// implLeft are the lines the last implementer call left uncommitted, 0
	// once a checkpoint pushed them; implCut says a cut checkpoint was tried
	// for it. leftLines are those a failed run left unsaved (endCut).
	implLeft, leftLines int64
	implCut             bool
	// companions are the current implement run's companion trees, in label
	// order, once their mirrors and checkouts are synced: every push of the
	// home branch checks all of them first (publish, checkCompanions).
	companions []*companionTree
	// lostAttempt is why the run's previous attempt ended without finishing
	// (cutPodLost, cutOOMKill), or "": its pod's implementer call may have
	// left work in the workspace (checkpointLostAttempt).
	lostAttempt string
	// changedPins are the pin files the run's branch changes; with any, every
	// agent call of the run gets per-run toolchain directories.
	changedPins []string
	// logPrompts is the project's agents.logPrompts during a run.
	logPrompts bool
	// pilot reports whether a comment is addressed to the milestone's pilot
	// during a run.
	pilot func(gitlab.Note) bool
	// blamedRestarts is the agent container's restart count of the last
	// termination a lost call was put down to.
	blamedRestarts int32
	// projectSpec is the project's spec (with defaults) during a run.
	projectSpec aiv1.AgentProjectSpec
	// usage is the task's newest usage reading per engine (recordUsage).
	usage []aiv1.EngineUsage
	// routed are the limits this task's runs went around with a fallback.
	routed []aiv1.UsageLimit
	// usageMu guards usage, routed, sessionEngines and the limits and
	// readings in projectStatus: reviewers call engines in parallel.
	usageMu sync.Mutex
	// sessionEngines maps the sessions of the current run to their engine,
	// so a fallback resumes only its own engine's sessions.
	sessionEngines map[string]aiv1.Engine
	// chatSessionKey is the "<role>/<engine>" of the open chat session, or
	// empty when none is open. Cleared when CloseSession runs before a run.
	chatSessionKey string
	// pendingCalls are engine calls not yet in status.run.calls; callsMu
	// guards them and serialises their status patches.
	pendingCalls []aiv1.AgentCall
	// pendingRounds are review rounds not yet in status.run.reviewRounds and
	// reviewFindings, lastRound the number of the run's last one; callsMu
	// guards them too.
	pendingRounds []pendingRound
	lastRound     int32
	callsMu       sync.Mutex
	// activity writes status.run.activity; activityTicks replaces its ticker
	// in tests.
	activity      activityWatch
	activityTicks <-chan time.Time
	// runNumber is the run in progress (status.run.runCount after it).
	runNumber int64
	// arm is the experiment arm of the run's issue while the project's
	// experiment still has it (see runArm); every call of the run records
	// it. stepSession is the step-session mode of a stepwise implement
	// run, recorded on its implement-kind calls; "" otherwise.
	arm, stepSession string
}

// Outcome is the result of one run.
type Outcome struct {
	Result  aiv1.RunResult
	Summary string
	CostUSD float64
	Branch  string
	// Base is the default branch the work branch started from.
	Base  string
	MRIID int64
	MRURL string
	// PushedSHA is set when the run pushed; CIRound goes with it.
	PushedSHA string
	CIRound   int32
	// CompanionPushed is set when the run pushed a new companion head (its
	// status.run.companions is written by the run); CIRound goes with it too.
	CompanionPushed bool
	// CIFixedPipelineID is set by CI fix runs.
	CIFixedPipelineID int64
	// MergedBaseFor is set by runs that merged the default branch.
	MergedBaseFor string
	// ReviewedFor is set by runs asked to review a head again.
	ReviewedFor string
	// Reviewed is set when the reviewers ran; BlockingFindings and
	// ReviewErrors go with it.
	Reviewed              bool
	BlockingFindings      int32
	ReviewErrors          int32
	ReviewErrorsTransient bool
	ReviewErrorKinds      []aiv1.ReviewError
	ReviewedSHA           string
	// AreasChecked is set when the areas file check ran without reviewers,
	// which is no review; AreaFindings is what it (or the check next to the
	// reviewers) left. ReviewSkipped: the project has reviewers, so the last
	// review's findings still stand.
	AreasChecked  bool
	ReviewSkipped bool
	AreaFindings  int32
	// NeedsInputCause and NeedsInputURL are set when the run put the issue
	// into needs-input; the final patch clears them otherwise.
	NeedsInputCause aiv1.NeedsInputCause
	NeedsInputURL   string
	// Dependency is the report of a dependency update run.
	Dependency *aiv1.DependencyRunReport
	// Change is the text last written into the home merge request's
	// description; nil keeps what the status has.
	Change *aiv1.MergeRequestChange
	// Questions are the agent's normalised questions (Implement runs).
	Questions []aiv1.QuestionDraft
	// Plan is set by spec runs: the plan in plan order.
	Plan []aiv1.PlannedIssue
}

// state is persisted on the runner's part of the workspace PVC, so it survives
// pod restarts and hibernation (but not archiving, after which everything
// starts fresh).
type state struct {
	// Sessions maps "<role>/<engine>" to the engine's session ID. Switching
	// a role to another engine simply starts a new session.
	Sessions        map[string]string `json:"sessions,omitempty"`
	LastIssueNoteID int64             `json:"lastIssueNoteID,omitempty"`
	LastMRNoteID    int64             `json:"lastMRNoteID,omitempty"`
	// RevisitNoteID is the newest comment whose revisits are handled; it
	// only moves once the run's decisions are posted.
	RevisitNoteID int64 `json:"revisitNoteID,omitempty"`
	// Ready is set when the runner last left the MR ready, so a draft after
	// that is a human holding it.
	Ready bool `json:"ready,omitempty"`
	// DescribedDiff is the hash of the diff the merge request description
	// was last written for.
	DescribedDiff string `json:"describedDiff,omitempty"`
	// DescribedCompanionDiffs is the same for each companion's merge
	// request, by project.
	DescribedCompanionDiffs map[string]string `json:"describedCompanionDiffs,omitempty"`
	// DescribedChange is the text last written into the home merge request's
	// description, for status.run.change: a run deferred or cut off after it described does
	// not describe the same diff again, the next one still writes it.
	DescribedChange *aiv1.MergeRequestChange `json:"describedChange,omitempty"`
	// MRTitle is the merge request title the runner last set from the
	// describer, without the draft prefix. A title that is neither it nor
	// the issue's is a human's rename and stays.
	MRTitle string `json:"mrTitle,omitempty"`
	// ImplementEngine is the engine of the last implementer session; a run
	// on another engine starts that engine's session fresh.
	ImplementEngine aiv1.Engine `json:"implementEngine,omitempty"`
	// PilotAnswered are the pilot's last answered messages (note IDs).
	PilotAnswered []int64 `json:"pilotAnswered,omitempty"`
	// PilotAssessed are the pilot's last assessed events ("key@request").
	PilotAssessed []string `json:"pilotAssessed,omitempty"`
	// PilotRefined are the pilot's last refined answers
	// ("prompt/message@request").
	PilotRefined []string `json:"pilotRefined,omitempty"`
	// PilotRound is the round of the queue's pilot its sessions belong to;
	// a new round drops them (enterRound).
	PilotRound int32 `json:"pilotRound,omitempty"`
	// ChatInFlight is the chat turn being sent (or last attempted), so a
	// restart can resend it with the stored session.
	ChatInFlight *chatInFlight `json:"chatInFlight,omitempty"`
	// ChatAnswered are the last answered chat message IDs, so a message
	// the operator hands over again is not answered twice.
	ChatAnswered []int64 `json:"chatAnswered,omitempty"`
	// PromptsDelivered are the last prompt ids whose answers reached the
	// implementer's session (spec.source.promptAnswers).
	PromptsDelivered []string `json:"promptsDelivered,omitempty"`
	// InFlight is the implementer call running (or last cut off with the
	// agent or the pod lost), so the next pod can save its work.
	InFlight *inFlight `json:"inFlight,omitempty"`
	// PlanSeen is the newest revision of each plan draft a plan turn sent,
	// by draft key.
	PlanSeen map[int64]int64 `json:"planSeen,omitempty"`
}

// inFlight marks an implementer call in progress (see state.InFlight).
type inFlight struct {
	Run    int64  `json:"run"`
	Step   int    `json:"step"`
	Branch string `json:"branch"`
	// Kind is the call's kind (implement, fix, ci, conflict).
	Kind string `json:"kind,omitempty"`
}

// chatInFlight is persisted before a chat turn is sent.
type chatInFlight struct {
	MessageID int64  `json:"messageID"`
	SessionID string `json:"sessionID,omitempty"`
	// Resent marks a plan turn sent again after a restart: plans resend once.
	Resent bool `json:"resent,omitempty"`
}

func sessionKey(role string, engine aiv1.Engine) string { return role + "/" + string(engine) }

func (s *state) session(role string, engine aiv1.Engine) string {
	return s.Sessions[sessionKey(role, engine)]
}

func (s *state) setSession(role string, engine aiv1.Engine, id string) {
	if s.Sessions == nil {
		s.Sessions = map[string]string{}
	}
	s.Sessions[sessionKey(role, engine)] = id
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) stateFile() string { return filepath.Join(r.StateDir, "state.json") }

// loadState reads the runner's state. A missing file is an empty state (a
// first run); an unreadable or corrupt one is an error, since an empty state
// would let steps post notes or decisions again.
func (r *Runner) loadState() (state, error) {
	var s state
	b, err := os.ReadFile(r.stateFile())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("reading the runner state %s: %w", r.stateFile(), err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return state{}, fmt.Errorf("parsing the runner state %s: %w", r.stateFile(), err)
	}
	return s, nil
}

func (r *Runner) saveState(s state) error {
	if err := os.MkdirAll(filepath.Dir(r.stateFile()), 0o755); err != nil { // #nosec G301 -- the runner's state dir holds no secret; the pod runs every container as uid/gid 1000
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	// Write and rename, so a crash or a concurrent read never sees half a
	// file (chat turns read the state while a turn saves it).
	tmp := r.stateFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.stateFile())
}

// syncWorkspace brings the mirror up to date and hands the agent's checkout
// exactly the commits it needs, then checks out branch. beforePrepare, if
// set, runs in between, while the workspace is still as the last run left it.
func (r *Runner) syncWorkspace(ctx context.Context, url, branch, base string, beforePrepare func(context.Context)) error {
	branches := []string{base}
	if branch != base {
		branches = append(branches, branch)
	}
	name := "fetch repository"
	if !r.Mirror.exists() {
		name = "clone repository"
	}
	s := r.step(ctx, name, "branches", branches)
	if err := r.Mirror.Sync(ctx, url, branches...); err != nil {
		return s.fail(err)
	}
	baseSHA, _ := r.Mirror.resolve(ctx, "refs/remotes/origin/"+base)
	result := fmt.Sprintf("%s at %s", base, shortSHA(baseSHA))
	kv := []any{"baseSHA", baseSHA}
	if branch != base {
		if sha, ok := r.Mirror.resolve(ctx, "refs/remotes/origin/"+branch); ok {
			result += fmt.Sprintf(", %s at %s", branch, shortSHA(sha))
			kv = append(kv, "branchSHA", sha)
			if r.changedPins = r.Mirror.ChangedPins(ctx, base, branch); len(r.changedPins) > 0 {
				result += ", changes " + strings.Join(r.changedPins, ", ")
				kv = append(kv, "changedPins", r.changedPins)
			}
		} else {
			result += fmt.Sprintf(", %s is new", branch)
		}
	}
	s.done(result, kv...)
	if beforePrepare != nil {
		beforePrepare(ctx)
	}
	return r.prepareCheckout(ctx, branch, base)
}

// prepareCheckout hands the agent's checkout the commits of the mirror it
// lacks and checks out branch.
func (r *Runner) prepareCheckout(ctx context.Context, branch, base string) error {
	return r.prepareTree(ctx, r.Mirror, homeTree, branch, base)
}

// prepareTree hands the agent's checkout of repo (homeTree or a companion's
// slug) the commits of its mirror m it lacks and checks out branch.
func (r *Runner) prepareTree(ctx context.Context, m *Mirror, repo, branch, base string) error {
	branches := []string{base}
	if branch != base {
		branches = append(branches, branch)
	}
	name, kv := "prepare checkout", []any{"branch", branch}
	if repo != homeTree {
		name, kv = "prepare companion checkout", append(kv, "repo", repo)
	}
	s := r.step(ctx, name, kv...)
	known, err := r.Agent.RemoteRefs(ctx, repo)
	if err != nil {
		return s.fail(err)
	}
	path := r.exchangePath("to-agent", repo)
	refs, written, err := m.Bundle(ctx, path, known, branches...)
	if err != nil {
		return s.fail(err)
	}
	req := PrepareRequest{Repo: repo, Refs: refs, Branch: branch, Base: base}
	if written {
		req.Bundle = path
		defer os.Remove(path)
	}
	if err := r.Agent.Prepare(ctx, req); err != nil {
		return s.fail(err)
	}
	result := "checked out " + branch + ", already up to date"
	if written {
		result = "checked out " + branch + ", new commits sent"
	}
	s.done(result, "bundle", written)
	return nil
}

// publish moves the agent's new commits on branch to the remote. It reports
// whether anything was pushed. With a companion, its change is imported and
// checked first: a violation pushes nothing (checkCompanions).
func (r *Runner) publish(ctx context.Context, branch, base string, skipCI bool) (bool, error) {
	if err := r.checkCompanions(ctx); err != nil {
		return false, err
	}
	if imported, err := r.importTree(ctx, r.Mirror, homeTree, branch, base); err != nil || !imported {
		return false, err
	}
	// The agent's checkout does not learn about the runner's pushes, so its
	// bundle still holds commits a step of this run pushed.
	head, _ := r.Mirror.resolve(ctx, "refs/heads/"+branch)
	if head != "" && head == r.pushedHead {
		return false, nil
	}
	if r.foldLease != "" {
		return r.publishFold(ctx, branch, base, head, skipCI)
	}
	if err := r.Mirror.Push(ctx, branch, skipCI); err != nil {
		return false, err
	}
	r.pushedHead = head
	return true, nil
}

// importTree moves the new commits on branch of the agent's checkout of
// repo into refs/heads/<branch> of its mirror m, without pushing. It
// reports false when the checkout has no commits origin lacks.
func (r *Runner) importTree(ctx context.Context, m *Mirror, repo, branch, base string) (bool, error) {
	path := r.exchangePath("from-agent", repo)
	written, err := r.Agent.Bundle(ctx, BundleRequest{Repo: repo, Branch: branch, Base: base, Path: path})
	if err != nil || !written {
		return false, err
	}
	defer os.Remove(path)
	if err := m.Import(ctx, path, branch); err != nil {
		return false, err
	}
	return true, nil
}

// exchangePath is the bundle file name of a tree in the exchange directory:
// "<name>.bundle" for the home tree, "<name>-<slug>.bundle" for a companion.
func (r *Runner) exchangePath(name, repo string) string {
	if repo != homeTree {
		name += "-" + repo
	}
	return filepath.Join(r.Exchange, name+".bundle")
}

// guardedGitLab is the GitLab client of the task's runs, behind the
// merge/push guard: the home project and the task's companions as
// the only targets (guardCompanions). The operator writes spec.companions
// only for projects the cluster allows (aiv1.ResolveCompanion), so their
// projects are the allow-list here and the runner needs no cluster lists; the home
// project is still refused as a companion.
func (r *Runner) guardedGitLab(spec aiv1.AgentProjectSpec, task *aiv1.AgentTask) gitlab.API {
	return r.guardedGitLabWith(spec, task, r.GitLabToken)
}

// guardedGitLabWith is guardedGitLab with another token (the companion's).
func (r *Runner) guardedGitLabWith(spec aiv1.AgentProjectSpec, task *aiv1.AgentTask, token string) gitlab.API {
	companions := guardCompanions(task)
	allowed := make([]string, len(companions))
	for i, c := range companions {
		allowed[i] = c.Project
	}
	policy := gitlab.NewPolicy(spec.GitLab.Project, allowed, nil).ForCompanions(companions)
	return gitlab.Guard(r.NewGitLab(spec.GitLab.URL, token), policy, r.Log.WithName("guard"))
}

// guardCompanions are the companions the guard allows writes in: the
// task's spec.companions, then each companion the run still records that
// is no longer in the spec. Such a companion was removed from the issue:
// the run closes its merge request and deletes its branch
// (removeCompanion), while the project is still a companion. Never merged.
func guardCompanions(task *aiv1.AgentTask) []aiv1.CompanionSpec {
	if task == nil {
		return nil
	}
	cs := slices.Clone(task.Spec.Companions)
	for _, run := range task.Status.Run.Companions {
		if task.Spec.CompanionSpecFor(run.Project) == nil {
			cs = append(cs, aiv1.CompanionSpec{Project: run.Project})
		}
	}
	return cs
}

// Loop processes chat turns and run requests until ctx is cancelled.
func (r *Runner) Loop(ctx context.Context) error {
	interval := r.PollInterval
	if interval == 0 {
		interval = 10 * time.Second
	}
	if !r.waitAgent(ctx) {
		return nil
	}
	// Wake on changes of this runner's AgentTask. The poll below remains the
	// fallback when the client cannot watch.
	wake := r.watchObject(ctx, &aiv1.AgentTaskList{}, r.TaskName)
	for {
		did, err := r.tick(ctx, wake)
		if err != nil && ctx.Err() == nil {
			// A step cut off by the pod stopping is not an error.
			r.Log.Error(err, "run step failed")
		}
		if did {
			continue // check for work that arrived during the turn/run
		}
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		case <-time.After(interval):
		}
	}
}

// waitAgent waits for the agent container, so a fresh pod picks up no work
// that would fail; false when ctx ended first.
func (r *Runner) waitAgent(ctx context.Context) bool {
	for {
		err := r.Agent.Ready(ctx)
		if err == nil {
			return true
		}
		r.Log.Info("waiting for the agent container", "error", err.Error())
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}

// tick handles one chat turn if any, otherwise one run request.
func (r *Runner) tick(ctx context.Context, wake <-chan struct{}) (bool, error) {
	task, project, err := r.load(ctx)
	if err != nil || task == nil {
		return false, err
	}
	if err := r.pruneChatReplies(ctx, task); err != nil {
		return false, err
	}
	st, err := r.loadState()
	if err != nil {
		// Treated as no message: the run steps below fail on it themselves.
		r.log().Error(err, "loading the state for chat messages")
	}
	if msg, ok := nextChatMessage(task.Spec.Source.ChatMessages, task.Status.Chat, st); ok && err == nil {
		// A failed turn (e.g. the agent container lost) is retried after
		// the poll interval, not at once.
		err := r.chatTurn(ctx, task, project, msg, wake)
		return err == nil, err
	}
	return r.Step(ctx)
}

// Step executes at most one pending run. It reports whether a run happened.
func (r *Runner) Step(ctx context.Context) (bool, error) {
	r.rateLimit = nil // set again for this run below; a stale one belongs to another start
	task, project, err := r.load(ctx)
	if err != nil || task == nil || !task.RunPending() {
		return false, err
	}
	if task.Spec.BudgetStop {
		return false, nil // the budget is used: waiting until it is raised
	}
	// A run resumes the session through the CLI; close the live chat one first.
	if err := r.Agent.CloseSession(ctx); err != nil {
		r.Log.Error(err, "closing the chat session before a run")
	}
	r.chatSessionKey = ""
	if d := task.Status.Run.DeferredUntil; d != nil && d.After(r.now()) {
		return false, nil // waiting for a usage limit to reset
	}
	if hold, held := aiv1.UsageCapHolds(task, project.Status, r.now()); held {
		return false, r.deferForUsageCap(ctx, hold) // the usage cap holds new runs
	}
	if task.Status.Run.OOMRetries > 0 && r.AgentMemoryBytes > 0 {
		// Started again after an OOM kill: only in a pod with the raised
		// limit, which the operator starts in place of this one.
		if want, ok := project.Spec.WithDefaults().Agents.EffectiveMemory(task.Status.AgentMemoryLimit); ok && r.AgentMemoryBytes < want.Value() {
			r.Log.V(1).Info("waiting for a pod with more memory", "has", r.AgentMemoryBytes, "wants", want.String())
			return false, nil
		}
	}
	if until, ok := projectGitLabLimit(project.Status, r.now()); ok {
		// Another run of the project is deferred on GitLab: wait with it.
		return false, r.deferForProjectLimit(ctx, until)
	}
	r.projectStatus = project.Status
	r.usage, r.routed, r.sessionEngines = task.Status.Run.EngineUsage, task.Status.Run.UsageLimits, nil
	request := task.Spec.RunRequest
	r.run = newRunLog(r.Log, task)
	r.blamedRestarts, r.pushedHead, r.checkpointHead, r.changedPins, r.cut, r.companions = 0, "", "", nil, nil, nil
	r.implLeft, r.leftLines, r.implCut = 0, 0, false
	r.foldLease, r.foldCommit = "", ""
	r.startRun(&task.Status.Run)
	ctx = withRunID(ctx, r.run.id)
	log := r.run.log
	// Every way a run ends sets the active request back to the observed
	// one, so one still ahead of it was cut off: the pod stopped mid-run.
	interrupted := task.Status.Run.ActiveRunRequest > task.Status.Run.ObservedRunRequest
	interruptions := task.Status.Run.Interruptions
	switch r.lostAttempt = ""; {
	case interrupted:
		r.lostAttempt = cutPodLost
	case task.Status.Run.OOMRetries > 0:
		r.lostAttempt = cutOOMKill
	}
	if interrupted {
		interruptions++
		r.run.restart = fmt.Sprintf("↻ Started again: the previous attempt was interrupted (its pod stopped before the run finished, e.g. evicted or the node went down). Restart %d of at most %d.",
			interruptions, aiv1.MaxInterruptions)
	}
	log.Info("starting run", "request", request, "previousRuns", task.Status.Run.RunCount, "deferrals", task.Status.Run.Deferrals,
		"interruptions", interruptions)
	if err := r.patchRun(ctx, func(s *aiv1.RunStatus) {
		s.Interruptions = interruptions
		s.BlockReason = "" // this attempt reports its own
		s.ActiveRunRequest = request
		s.CurrentStep = ""
		s.CurrentStepSince = nil
		s.Activity = nil
		s.LastActivityTime = &metav1.Time{Time: r.now()}
	}); err != nil {
		return false, err
	}

	spec := project.Spec.WithDefaults()
	r.projectSpec = spec
	r.logPrompts = spec.Agents.LogPrompts
	// The issue's arm from an earlier run; the first implement run assigns
	// it (buildPrompt).
	r.arm, r.stepSession = "", ""
	if task.Spec.Type == aiv1.TaskTypeImplement {
		if arm, ok := runArm(spec, task.Status.Experiment); ok {
			r.arm = arm.Name
		}
	}
	r.pilot = pilotAddressed(project, spec)
	gl := r.guardedGitLab(spec, task)
	r.rateLimit, _ = r.NewGitLab(spec.GitLab.URL, r.GitLabToken).(rateLimiter)
	if err := r.postGitLabLimitNote(ctx, gl, spec, task); err != nil {
		return false, err
	}
	var out *Outcome
	var block aiv1.BlockReason
	switch {
	case interruptions > aiv1.MaxInterruptions:
		// Something in the run keeps taking its pod down: not again.
		r.run.restart = ""
		if mr := task.Status.Run.MergeRequestIID; mr != 0 {
			removeLiveProgress(ctx, gl, spec.GitLab.Project, mr, project.Status.BotUserID)
		}
		err = fmt.Errorf("giving up: the run was interrupted %d times without finishing (its pod stopped each time, e.g. evicted or the node went down); something in it may keep taking the pod down", interruptions)
		block = aiv1.BlockInfra
	case task.Spec.Type == aiv1.TaskTypeSpec:
		out, err = r.runSpec(ctx, gl, task, project, spec)
	case task.Spec.Type == aiv1.TaskTypeImplement:
		out, err = r.runImplement(ctx, gl, task, project, spec)
	case task.Spec.Type == aiv1.TaskTypeCoordinate:
		out, err = r.runPilot(ctx, gl, task, project, spec)
	case task.Spec.Type == aiv1.TaskTypeDependencies:
		out, err = r.runAssess(ctx, gl, task, project, spec)
	case task.Spec.Type == aiv1.TaskTypeLessons:
		out, err = r.runLessons(ctx, gl, task, spec)
	default:
		err = fmt.Errorf("unknown task type %q", task.Spec.Type)
	}
	if out == nil {
		out = &Outcome{}
	}
	if lost := r.agentLost(ctx, err, r.run.start); lost != nil {
		// Lost outside an agent run (git calls, between calls): say why too.
		err = lost
	}
	r.run.finish(err)
	moreMemory := r.oomRetry(err, task, spec)
	var lost *AgentLostError
	_, usageLimited := asUsageLimit(err)
	onGitLab := gitLabTransient(err) && !errors.As(err, &lost) && !usageLimited && !isBudgetStop(err) && moreMemory == ""
	deferOnGitLab := onGitLab && task.Status.Run.Deferrals < MaxDeferrals
	if r.progress != nil && deferOnGitLab {
		// Nothing goes to GitLab while its limit holds; the next run removes
		// the live comment.
		r.progress.abandon()
		r.progress = nil
	}
	if r.progress != nil {
		// The report replaced the live view; otherwise say how it ended.
		// Also when the pod is stopping: the comment must not stay "working".
		headline := ""
		if _, ok := asUsageLimit(err); ok && task.Status.Run.Deferrals < MaxDeferrals {
			headline = "⏸️ Paused by a usage limit; the run continues once it resets."
		} else if isBudgetStop(err) {
			headline = "⏸️ Stopped between agent calls: the budget is used. The run continues once it is raised."
		} else if moreMemory != "" {
			headline = "⏸️ The agent container ran out of memory; the run starts again with " + moreMemory + "."
		} else if err != nil {
			headline = "❌ The run failed; the issue has the details."
		}
		if cp := r.run.checkpointText(); cp != "" && headline != "" {
			headline += "\n\n" + cp
		}
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if cerr := r.progress.close(cctx, headline); cerr != nil {
			log.Info("could not close the progress comment", "error", cerr.Error())
		}
		cancel()
		r.progress = nil
	}
	if moreMemory != "" {
		return false, r.retryWithMoreMemory(ctx, gl, spec, task, out, err, moreMemory)
	}
	if isBudgetStop(err) {
		return false, r.deferForBudget(ctx, gl, spec, task, out, err)
	}
	if lim, ok := asUsageLimit(err); ok {
		if task.Status.Run.Deferrals < MaxDeferrals {
			return false, r.deferRun(ctx, gl, spec, task, out, lim)
		}
		err = fmt.Errorf("giving up after %d usage limit deferrals: %w", task.Status.Run.Deferrals, err)
		block = aiv1.BlockQuota
	}
	if deferOnGitLab {
		return false, r.deferForGitLab(ctx, spec, task, out, err)
	}
	var failureKind aiv1.FailureKind
	if onGitLab {
		err = fmt.Errorf("giving up after %d deferrals for GitLab and usage limits: %w", task.Status.Run.Deferrals, err)
	}
	if block == "" && gitLabTransient(err) && !errors.As(err, &lost) {
		failureKind = aiv1.FailureGitLab
	}
	if errors.As(err, &lost) || failureKind == aiv1.FailureGitLab || task.Spec.Type == aiv1.TaskTypeSpec && block == "" && gitlab.IsTransient(err) {
		block = aiv1.BlockInfra // its pod or container was lost (or GitLab), not the work
	}
	if err != nil {
		log.Error(err, "run failed")
		out.Result = aiv1.RunResultFailed
		out.Summary = err.Error()
		switch {
		case task.Spec.Type == aiv1.TaskTypeImplement && task.Spec.Issue != nil:
			r.reportFailure(ctx, gl, spec, task, out, err, block)
		case task.Spec.Type == aiv1.TaskTypeSpec:
			r.reportSpecFailure(ctx, gl, spec, task, out, err, block)
		}
	}
	log.Info("run finished", "result", out.Result, "costUSD", out.CostUSD,
		"durationMs", time.Since(r.run.start).Milliseconds(), "steps", r.run.lines())
	if out.Plan != nil {
		if err := r.patchStatus(ctx, func(s *aiv1.AgentTaskStatus) { s.Plan = out.Plan }); err != nil {
			log.Error(err, "recording the plan")
		}
	}
	ahead := -1
	if task.Spec.Type == aiv1.TaskTypeImplement && out.Branch != "" && out.Base != "" {
		n, err := r.Mirror.CommitsAhead(ctx, out.Base, out.Branch)
		if err != nil {
			log.Error(err, "counting the commits ahead of the base")
		} else {
			ahead = n
		}
	}
	return true, r.patchRunWithCalls(ctx, func(s *aiv1.RunStatus) {
		if ahead >= 0 {
			s.CommitsAhead = int32(ahead) // #nosec G115 -- git's count of the pushed branch's commits over its base, far below 2^31
		}
		s.ObservedRunRequest = request
		s.CurrentStep = ""
		s.CurrentStepSince = nil
		s.Activity = nil
		s.RunCount++
		s.DeferredUntil = nil
		s.ClearDeferringLimit()
		s.Deferrals = 0
		s.BlockReason = block
		s.FailureKind = failureKind
		s.GitLabLimitedAt = nil
		s.OOMRetries = 0
		s.Interruptions = 0
		s.LastActivityTime = &metav1.Time{Time: r.now()}
		s.LastResult = out.Result
		s.Summary = textutil.Truncate(out.Summary, 2000)
		s.Questions = out.Questions
		s.NeedsInputCause, s.NeedsInputURL = out.NeedsInputCause, out.NeedsInputURL
		if out.Dependency != nil {
			s.Dependency = out.Dependency
		}
		s.UncommittedLines = r.leftLines // the next run's Prepare drops older ones
		s.CostUSD = aiv1.AddCost(s.CostUSD, out.CostUSD)
		if out.Branch != "" {
			s.Branch = out.Branch
		}
		if out.MRIID != 0 {
			s.MergeRequestIID = out.MRIID
			s.MergeRequestURL = out.MRURL
		}
		if out.Change != nil {
			s.Change = out.Change
		}
		if out.PushedSHA != "" {
			s.PushedSHA = out.PushedSHA
			s.PushedAt = &metav1.Time{Time: r.now()}
			s.CIRound = out.CIRound
			s.Checkpoint = nil // a regular head is on the branch now
		} else if out.CompanionPushed {
			s.CIRound = out.CIRound // the fix rounds are shared by both trees
		}
		if out.CIFixedPipelineID != 0 {
			s.CIFixedPipelineID = out.CIFixedPipelineID
		}
		if out.MergedBaseFor != "" {
			s.MergedBaseFor = out.MergedBaseFor
		}
		if out.ReviewedFor != "" {
			s.ReviewedFor = out.ReviewedFor
		}
		out.reviewStatus(s)
	})
}

// reviewStatus writes what the review and the check of the areas file left.
// Runs without a review (CI fix runs, questions) keep the result of the last
// review.
func (out *Outcome) reviewStatus(s *aiv1.RunStatus) {
	switch {
	case out.Reviewed:
		s.BlockingFindings = out.BlockingFindings
		s.ReviewErrors, s.ReviewErrorsTransient, s.ReviewErrorKinds = out.ReviewErrors, out.ReviewErrorsTransient, out.ReviewErrorKinds
		s.ReviewedSHA = out.ReviewedSHA
	case out.AreasChecked && out.ReviewSkipped:
		// A broken areas file holds the merge as well.
		s.BlockingFindings = max(s.BlockingFindings, out.AreaFindings)
	case out.AreasChecked:
		// Without reviewers nothing else counts: a clean check clears it.
		s.BlockingFindings = out.AreaFindings
	}
}

// deferRun postpones the current run request after a usage limit. The run is
// not counted and not reported as failed; the operator blocks the issue
// (quota) until the runner retries after DeferredUntil, and publishes the
// limit to the project so other tasks wait for it too.
func (r *Runner) deferRun(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, task *aiv1.AgentTask, out *Outcome, lim *UsageLimitError) error {
	now := r.now()
	deferrals := task.Status.Run.Deferrals + 1
	until := lim.ResetAt
	if !until.After(now) {
		until = now.Add(spec.Lifecycle.Backoff(deferrals))
	}
	// With the fallback limited too, the run resumes on whichever agent is
	// free first; the project keeps knowing both limits.
	own, resumeOn := until, agentName(lim.Engine, lim.Model)
	deferring := aiv1.UsageLimit{Engine: lim.Engine, Until: metav1.Time{Time: own}, Message: textutil.Truncate(lim.Message, 300)}
	if lim.FallbackEngine != "" {
		r.usageMu.Lock()
		r.routed = aiv1.MergeUsageLimit(r.routed, aiv1.UsageLimit{Engine: lim.FallbackEngine, Until: metav1.Time{Time: lim.FallbackUntil}})
		r.usageMu.Unlock()
		if lim.FallbackUntil.Before(until) {
			until, resumeOn = lim.FallbackUntil, agentName(lim.FallbackEngine, lim.FallbackModel)
		}
	}
	r.log().Info("usage limit reached, deferring run", "engine", lim.Engine, "until", until.UTC(), "resumeOn", resumeOn, "deferrals", deferrals,
		"message", lim.Message, "steps", r.run.lines())

	saved := r.run.checkpointText()
	if (deferrals == 1 || saved != "") && task.Spec.Type == aiv1.TaskTypeImplement && task.Spec.Issue != nil {
		body := fmt.Sprintf("⏳ `%s` reached its usage limit (until %s).", lim.Engine, timefmt.UTCMinute(own))
		if lim.FallbackEngine != "" {
			body = fmt.Sprintf("⏳ No agent has usage left: `%s` is limited until %s, its fallback `%s` until %s.",
				lim.Engine, timefmt.UTCMinute(own), lim.FallbackEngine, timefmt.UTCMinute(lim.FallbackUntil))
		}
		body += fmt.Sprintf(" The run is paused and resumes at %s on `%s`; until then the issue is blocked (`%squota`).",
			timefmt.UTCMinute(until), resumeOn, spec.Workflow.BlockedReasonPrefix)
		if saved != "" {
			body += "\n\n" + saved
		}
		if _, err := gl.CreateIssueNote(ctx, spec.GitLab.Project, task.Spec.Issue.IID, body); err != nil {
			r.log().Error(err, "posting usage limit note")
		}
	}
	routed := r.routed
	return r.patchRunWithCalls(ctx, func(s *aiv1.RunStatus) {
		s.UsageLimits = routed
		s.SetDeferringLimit(deferring)
		// The request stays pending, but nothing is in progress any more.
		s.ActiveRunRequest = s.ObservedRunRequest
		s.CurrentStep = ""
		s.CurrentStepSince = nil
		s.Activity = nil
		s.DeferredUntil = &metav1.Time{Time: until}
		s.Deferrals = deferrals
		s.BlockReason = aiv1.BlockQuota
		s.LastActivityTime = &metav1.Time{Time: now}
		s.LastResult = aiv1.RunResultDeferred
		s.Summary = textutil.Truncate(lim.Error(), 2000)
		s.CostUSD = aiv1.AddCost(s.CostUSD, out.CostUSD)
	})
}

func (r *Runner) load(ctx context.Context) (*aiv1.AgentTask, *aiv1.AgentProject, error) {
	var task aiv1.AgentTask
	if err := r.K8s.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: r.TaskName}, &task); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var project aiv1.AgentProject
	if err := r.K8s.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: task.Spec.ProjectRef}, &project); err != nil {
		return nil, nil, err
	}
	return &task, &project, nil
}

// patchRun merge-patches status.run. Only the fields changed by mutate are
// sent, so the operator's status fields are never overwritten.
func (r *Runner) patchRun(ctx context.Context, mutate func(*aiv1.RunStatus)) error {
	return r.patchStatus(ctx, func(s *aiv1.AgentTaskStatus) { mutate(&s.Run) })
}

// patchStatus merge-patches the fields of the task status changed by mutate.
func (r *Runner) patchStatus(ctx context.Context, mutate func(*aiv1.AgentTaskStatus)) error {
	var task aiv1.AgentTask
	if err := r.K8s.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: r.TaskName}, &task); err != nil {
		return err
	}
	orig := task.DeepCopy()
	mutate(&task.Status)
	return r.K8s.Status().Patch(ctx, &task, client.MergeFrom(orig))
}

// morePending reports whether another run was requested while this one ran.
func (r *Runner) morePending(ctx context.Context, request int64) bool {
	var task aiv1.AgentTask
	if err := r.K8s.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: r.TaskName}, &task); err != nil {
		return false
	}
	return task.Spec.RunRequest > request
}

package runner

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"

	"github.com/jonathanwiemers/ai-operator/internal/difflines"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// Mirror is the runner's bare copy of the repository. It is the only git
// repository that talks to GitLab, it lives on a volume the agent container
// cannot see, and it is only ever touched by the runner, so its config and
// hooks are trusted. Commits travel to and from the agent's Workspace as git
// bundles: fetching from a bundle cannot execute anything.
type Mirror struct {
	Dir   string
	Token string
	// AuthorName and AuthorEmail sign the start commit of a new branch.
	AuthorName, AuthorEmail string
	// Log receives every git command at debug level (V(1)). The token is
	// never part of the arguments.
	Log logr.Logger
	// Policy is what the mirror may push (the merge/push guard). Without
	// one, every push is refused.
	Policy *PushPolicy

	// remoteURL is origin's URL as the last Sync set it.
	remoteURL string
}

// PushPolicy is the push side of the merge/push guard: only agent/ branches
// of the project the mirror belongs to, never its default branch, no tags,
// no deletes, no forced pushes.
type PushPolicy struct {
	// Project is the GitLab project the mirror's remote belongs to.
	Project string
	// DefaultBranch is the project's default branch.
	DefaultBranch string
	// URL is the project's repository URL (GitLab's http_url_to_repo): a
	// push to a mirror whose origin is another URL is refused.
	URL string
}

// homePushPolicy is the push policy of the home mirror, from the project
// as GitLab returns it.
func homePushPolicy(project string, proj *gitlab.Project) *PushPolicy {
	return &PushPolicy{Project: project, DefaultBranch: proj.DefaultBranch, URL: proj.HTTPURLToRepo}
}

// checkPush refuses a push the policy does not allow; dst is the
// destination of the refspec src:dst.
func (m *Mirror) checkPush(ctx context.Context, src, dst string) error {
	p := m.Policy
	project, op := "", "push "+src+":"+dst
	if p != nil {
		project = p.Project
	}
	refuse := func(reason string) error { return gitlab.Refuse(m.Log, project, op, reason) }
	if p == nil {
		return refuse("the mirror has no push policy")
	}
	branch := strings.TrimPrefix(dst, "refs/heads/")
	switch {
	case src == "" || strings.HasPrefix(src, "+") || strings.HasPrefix(src, "-") || strings.Contains(src, ":"):
		return refuse("not a plain, unforced push of a commit (a delete, a forced push or a refspec)")
	case strings.HasPrefix(dst, "refs/") && !strings.HasPrefix(dst, "refs/heads/"),
		// A tag as the source of a bare destination would create a tag.
		strings.HasPrefix(src, "refs/") && !strings.HasPrefix(src, "refs/heads/"):
		return refuse("not a branch (e.g. a tag)")
	case !gitlab.IsAgentBranch(branch):
		return refuse("not an " + gitlab.AgentBranchPrefix + " branch")
	case p.DefaultBranch == "" || branch == p.DefaultBranch:
		return refuse("the project's default branch, or the default branch is unknown")
	}
	url := m.remoteURL
	if url == "" {
		// Synced by an earlier process: the mirror's own config says it.
		url, _ = m.run(ctx, false, "config", "--get", "remote.origin.url")
	}
	if p.URL == "" || url != p.URL {
		return refuse(fmt.Sprintf("the mirror's remote %q is not the project's repository", url))
	}
	return nil
}

// env is deliberately minimal: no GITLAB_TOKEN, no Kubernetes variables, no
// user or system git config. Credentials are added per remote command via
// GIT_CONFIG_* variables, so they never end up in a config file or argv.
func (m *Mirror) env(withAuth bool) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + filepath.Dir(m.Dir),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	}
	if v := os.Getenv("SSL_CERT_FILE"); v != "" {
		env = append(env, "SSL_CERT_FILE="+v)
	}
	if withAuth && m.Token != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("oauth2:" + m.Token))
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.extraHeader",
			"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic,
		)
	}
	return env
}

func (m *Mirror) run(ctx context.Context, withAuth bool, args ...string) (string, error) {
	return m.runInput(ctx, withAuth, "", args...)
}

// Timeouts of the remote commands (runRemote): a remote that accepts the
// connection and never answers must not block a run forever. Variables, so
// tests can shorten them.
var (
	pushTimeout     = 5 * time.Minute
	fetchTimeout    = 5 * time.Minute
	lsRemoteTimeout = time.Minute
	// gitWaitDelay bounds the wait for the pipes of a killed git whose
	// children (git-remote-http) keep them open.
	gitWaitDelay = 5 * time.Second
)

// runRemote runs a git command that talks to origin: with credentials and
// the low-speed abort (runInput), bounded by timeout. A command that runs
// out of time fails with "git <command> timed out after <timeout>".
func (m *Mirror) runRemote(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := m.runInput(tctx, true, "", args...)
	if err != nil && errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		d := timeout.String()
		if strings.HasSuffix(d, "m0s") {
			d = strings.TrimSuffix(d, "0s")
		}
		return "", fmt.Errorf("git %s timed out after %s", args[0], d)
	}
	return out, err
}

// runInput is run with stdin.
func (m *Mirror) runInput(ctx context.Context, withAuth bool, stdin string, args ...string) (string, error) {
	// Automatic gc and maintenance run in the foreground: a detached one
	// would still write to the mirror after the command returned (and
	// break the cleanup of test directories).
	global := []string{"-c", "core.hooksPath=/dev/null", "-c", "gc.autoDetach=false",
		"-c", "maintenance.autoDetach=false", "--git-dir", m.Dir}
	if withAuth {
		// Only remote commands carry credentials: abort a transfer slower
		// than 1000 bytes/s for 60s.
		global = append(global, "-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60")
	}
	cmd := exec.CommandContext(ctx, "git", append(global, args...)...) // #nosec G204 -- the fixed command git, no shell; outside branch names are checked (checkBranch) and refs follow --end-of-options (R12, lean-codebase spec)
	cmd.WaitDelay = gitWaitDelay
	cmd.Env = m.env(withAuth)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	m.Log.V(1).Info("git", "args", args, "durationMs", time.Since(start).Milliseconds(), "ok", err == nil)
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, tail(strings.TrimSpace(stderr.String()), 1000))
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// Sync makes refs/remotes/origin/<b> match the remote for each given branch
// (a branch missing on the remote is removed locally). Only these branches
// are fetched; the mirror stays on the persistent volume, so follow-up runs
// only transfer the delta.
func (m *Mirror) Sync(ctx context.Context, url string, branches ...string) error {
	// Every branch of a run enters the mirror here: refuse the names git
	// could read as an option or a ref expression (R12).
	if err := checkBranches(branches...); err != nil {
		return err
	}
	if !m.exists() {
		if err := os.MkdirAll(m.Dir, 0o755); err != nil { // #nosec G301 -- the mirror holds no credentials (the token goes in GIT_CONFIG_* variables); the pod runs every container as uid/gid 1000
			return err
		}
		if _, err := m.run(ctx, false, "init", "--quiet", "--bare"); err != nil {
			return err
		}
		if _, err := m.run(ctx, false, "remote", "add", "origin", url); err != nil {
			return err
		}
	} else if _, err := m.run(ctx, false, "remote", "set-url", "origin", url); err != nil {
		return err
	}
	m.remoteURL = url

	heads := make([]string, 0, len(branches))
	for _, b := range branches {
		heads = append(heads, "refs/heads/"+b)
	}
	out, err := m.runRemote(ctx, lsRemoteTimeout, append([]string{"ls-remote", "--end-of-options", "origin"}, heads...)...)
	if err != nil {
		return err
	}
	remote := map[string]bool{}
	var refspecs []string
	for _, line := range strings.Split(out, "\n") {
		if _, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			b := strings.TrimPrefix(ref, "refs/heads/")
			remote[b] = true
			refspecs = append(refspecs, fmt.Sprintf("+refs/heads/%s:refs/remotes/origin/%s", b, b))
		}
	}
	if len(refspecs) > 0 {
		if _, err := m.runRemote(ctx, fetchTimeout, append([]string{"fetch", "--quiet", "--no-tags", "--end-of-options", "origin"}, refspecs...)...); err != nil {
			return err
		}
	}
	for _, b := range branches {
		if !remote[b] && m.HasRemoteBranch(ctx, b) {
			if _, err := m.run(ctx, false, "update-ref", "-d", "refs/remotes/origin/"+b); err != nil {
				return err
			}
		}
	}
	return nil
}

// exists reports whether the mirror has been initialised; the first Sync
// clones, later ones fetch the delta.
func (m *Mirror) exists() bool {
	_, err := os.Stat(filepath.Join(m.Dir, "HEAD"))
	return err == nil
}

func (m *Mirror) resolve(ctx context.Context, ref string) (string, bool) {
	sha, err := m.run(ctx, false, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	return sha, err == nil
}

// HasRemoteBranch reports whether origin/<branch> exists after the last Sync.
func (m *Mirror) HasRemoteBranch(ctx context.Context, branch string) bool {
	_, ok := m.resolve(ctx, "refs/remotes/origin/"+branch)
	return ok
}

// Bundle prepares the transfer of origin/<b> for the given branches to the
// workspace. known are the commits the workspace already has; they are left
// out of the bundle. It returns the refs the workspace must end up with and
// whether a bundle was written (false if the workspace already has every
// commit it needs).
func (m *Mirror) Bundle(ctx context.Context, path string, known map[string]string, branches ...string) (map[string]string, bool, error) {
	refs := map[string]string{}
	var include []string
	for _, b := range branches {
		ref := "refs/remotes/origin/" + b
		if sha, ok := m.resolve(ctx, ref); ok {
			refs[ref] = sha
			include = append(include, ref)
		}
	}
	if len(include) == 0 {
		return refs, false, fmt.Errorf("none of %v exists on the remote", branches)
	}
	// Only exclude commits the mirror has, otherwise bundle creation fails.
	var exclude []string
	shas := make([]string, 0, len(known))
	for _, sha := range known {
		shas = append(shas, sha)
	}
	sort.Strings(shas)
	for _, sha := range shas {
		if _, ok := m.resolve(ctx, sha); ok {
			exclude = append(exclude, "^"+sha)
		}
	}
	args := append(append([]string{}, include...), exclude...)
	count, err := m.run(ctx, false, append([]string{"rev-list", "--count", "--end-of-options"}, args...)...)
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(count) == "0" {
		return refs, false, nil
	}
	_ = os.Remove(path)
	if _, err := m.run(ctx, false, append([]string{"bundle", "create", "--quiet", path, "--end-of-options"}, args...)...); err != nil {
		return nil, false, err
	}
	return refs, true, nil
}

// Import fetches refs/heads/<branch> from a bundle produced by the workspace.
func (m *Mirror) Import(ctx context.Context, path, branch string) error {
	if err := checkBranch(branch); err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	_, err := m.run(ctx, false, "fetch", "--quiet", "--no-tags", "--end-of-options", path, "+"+ref+":"+ref)
	return err
}

// Push pushes the imported branch. It is not forced: if someone pushed to
// the branch during the run, the push fails instead of losing their work.
func (m *Mirror) Push(ctx context.Context, branch string, skipCI bool) error {
	ref := "refs/heads/" + branch
	return m.push(ctx, ref, ref, skipCI)
}

// push pushes src to dst, with ci.skip if skipCI. A remote that takes no
// push options gets a plain push. The policy is checked first (checkPush).
// A one-off network error is tried again (retryOneOff): pushing the same
// commit again after a push that landed changes nothing.
func (m *Mirror) push(ctx context.Context, src, dst string, skipCI bool) error {
	if err := m.checkPush(ctx, src, dst); err != nil {
		return err
	}
	return retryOneOff(ctx, m.Log, "push "+dst, gitTransient, func() error {
		return m.pushArgs(ctx, skipCI, "", src+":"+dst)
	})
}

// pushArgs runs git push origin refspec, with the option lease unless it is
// "", with ci.skip if skipCI and without it where the remote takes no push
// options.
func (m *Mirror) pushArgs(ctx context.Context, skipCI bool, lease, refspec string) error {
	push := func(opts ...string) error {
		args := append([]string{"push", "--quiet"}, opts...)
		if lease != "" {
			args = append(args, lease)
		}
		_, err := m.runRemote(ctx, pushTimeout, append(args, "--end-of-options", "origin", refspec)...)
		return err
	}
	if skipCI {
		err := push("-o", "ci.skip")
		if err == nil || !strings.Contains(err.Error(), "push options") {
			return err
		}
	}
	return push()
}

// ErrLeaseRejected is the error of PushWithLease when the branch on the
// remote is no longer the commit it expected: someone pushed to it.
var ErrLeaseRejected = errors.New("the branch moved on the remote, the lease was rejected")

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// PushWithLease pushes the imported branch over expect, the checkpoint at
// the tip of the branch on the remote, with --force-with-lease: the fold of
// checkpoints into a step's commit, the only forced push there is. On top
// of the policy (checkPush) it refuses unless every commit it removes from
// the branch is a checkpoint. If the branch on the remote is no longer
// expect, nothing is pushed and the error is ErrLeaseRejected.
func (m *Mirror) PushWithLease(ctx context.Context, branch, expect string, skipCI bool) error {
	ref := "refs/heads/" + branch
	if err := m.checkPush(ctx, ref, ref); err != nil {
		return err
	}
	refuse := func(reason string) error {
		return gitlab.Refuse(m.Log, m.Policy.Project, "push --force-with-lease="+ref+":"+expect, reason)
	}
	if !fullSHA.MatchString(expect) {
		return refuse("the lease is not a commit ID")
	}
	out, err := m.run(ctx, false, "log", "--first-parent", "--format="+checkpointLogFormat, "--end-of-options", expect, "^"+ref)
	if err != nil {
		return refuse("the commits the push would remove are unknown: " + err.Error())
	}
	if _, _, all := checkpointRun(out, expect); !all {
		return refuse("the push would remove commits that are not checkpoints")
	}
	err = m.pushArgs(ctx, skipCI, "--force-with-lease="+ref+":"+expect, ref+":"+ref)
	if err != nil && strings.Contains(err.Error(), "stale info") {
		return fmt.Errorf("%w: %s", ErrLeaseRejected, err.Error())
	}
	return err
}

// StartBranch creates branch on the remote with one empty commit on top of
// origin/<base>, so a merge request can be opened before the agent changed
// anything. The push skips CI (ci.skip): there is nothing to check yet.
func (m *Mirror) StartBranch(ctx context.Context, branch, base, message string) (string, error) {
	if err := checkBranches(branch, base); err != nil {
		return "", err
	}
	baseRef := "refs/remotes/origin/" + base
	sha, err := m.run(ctx, false, "-c", "user.name="+m.AuthorName, "-c", "user.email="+m.AuthorEmail,
		"commit-tree", baseRef+"^{tree}", "-p", baseRef, "-m", message)
	if err != nil {
		return "", err
	}
	// Without push options (GitLab over HTTPS always takes them) a pipeline
	// for an empty commit does no harm.
	if err := m.push(ctx, sha, "refs/heads/"+branch, true); err != nil {
		return "", err
	}
	if _, err := m.run(ctx, false, "update-ref", "refs/remotes/origin/"+branch, sha); err != nil {
		return "", err
	}
	return sha, nil
}

// StartBranchAt creates branch on the remote at sha, a commit of from (a
// branch Sync fetched), with no commit of its own: a dependency update
// starts from Renovate's assessed head. sha must be from's head or one of its
// ancestors; a head Renovate replaced since is fetched by its ID and taken
// if the remote still has it. The push is plain and unforced, and runs CI:
// the head may be the one the merge gate checks.
func (m *Mirror) StartBranchAt(ctx context.Context, branch, sha, from string) error {
	if err := checkBranches(branch, from); err != nil {
		return err
	}
	if !fullSHA.MatchString(sha) {
		return fmt.Errorf("start commit %q is not a commit ID", sha)
	}
	if _, ok := m.resolve(ctx, sha); !ok {
		if _, err := m.runRemote(ctx, fetchTimeout, "fetch", "--quiet", "--no-tags", "--end-of-options", "origin", sha); err != nil {
			return fmt.Errorf("commit %s is not on the remote: %w", shortSHA(sha), err)
		}
		if _, ok := m.resolve(ctx, sha); !ok {
			return fmt.Errorf("commit %s is not on the remote", shortSHA(sha))
		}
	}
	if _, err := m.run(ctx, false, "merge-base", "--is-ancestor", "--end-of-options", sha, "refs/remotes/origin/"+from); err != nil {
		m.Log.Info("the start commit is no longer on its branch, it was replaced", "sha", sha, "branch", from)
	}
	if err := m.push(ctx, sha, "refs/heads/"+branch, false); err != nil {
		return err
	}
	_, err := m.run(ctx, false, "update-ref", "refs/remotes/origin/"+branch, sha)
	return err
}

// CommitsAhead counts the commits on branch beyond origin/<base>. It reads
// refs/heads/<branch> when the mirror has it (an imported or pushed head, as
// publish does), else origin/<branch>.
func (m *Mirror) CommitsAhead(ctx context.Context, base, branch string) (int, error) {
	head := "refs/remotes/origin/" + branch
	if _, ok := m.resolve(ctx, "refs/heads/"+branch); ok {
		head = "refs/heads/" + branch
	}
	out, err := m.run(ctx, false, "rev-list", "--count", "--end-of-options", "refs/remotes/origin/"+base+".."+head)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// HasChanges reports whether head changes anything compared with where it
// branched off origin/<base>. git diff --quiet exits non-zero on changes; any
// other error counts as a change too.
func (m *Mirror) HasChanges(ctx context.Context, base, head string) bool {
	_, err := m.run(ctx, false, "diff", "--quiet", "--end-of-options", "refs/remotes/origin/"+base+"..."+head)
	return err != nil
}

// ProductionLines counts the added plus deleted lines of production files
// (difflines.Category) between the commit base and branch, as git diff
// --numstat reports them. It reads refs/heads/<branch> when the mirror has it,
// else origin/<branch>. Binary files count nothing; a rename counts its new
// path.
func (m *Mirror) ProductionLines(ctx context.Context, base, branch string) (int, error) {
	head := "refs/remotes/origin/" + branch
	if _, ok := m.resolve(ctx, "refs/heads/"+branch); ok {
		head = "refs/heads/" + branch
	}
	out, err := m.run(ctx, false, "diff", "--numstat", "-z", "--end-of-options", base+".."+head)
	if err != nil {
		return 0, err
	}
	return productionLines(out), nil
}

// productionLines sums git diff --numstat -z output over production files.
// A record is "added\tdeleted\tpath\0", or for a rename
// "added\tdeleted\t\0old\0new\0".
func productionLines(numstat string) int {
	fields := strings.Split(numstat, "\x00")
	n := 0
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(fields[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		path := parts[2]
		if path == "" && i+2 < len(fields) {
			path, i = fields[i+2], i+2
		}
		if difflines.Category(path) != difflines.Production {
			continue
		}
		added, _ := strconv.Atoi(parts[0]) // "-" for a binary file
		deleted, _ := strconv.Atoi(parts[1])
		n += added + deleted
	}
	return n
}

// pinFiles are the toolchain pins the implementer installs (toolchainsNote).
var pinFiles = []string{".mise.toml", "mise.toml", ".tool-versions", "rust-toolchain.toml", "rust-toolchain"}

// PinFiles returns the toolchain pin files at the root of origin/<base>.
func (m *Mirror) PinFiles(ctx context.Context, base string) []string {
	out, err := m.run(ctx, false, append([]string{"ls-tree", "--name-only", "--end-of-options", "refs/remotes/origin/" + base, "--"}, pinFiles...)...)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// ChangedPins returns the toolchain pin files that origin/<branch> changes
// (adds, edits or deletes) compared with where it branched off origin/<base>.
// A branch that does not exist yet changes nothing.
func (m *Mirror) ChangedPins(ctx context.Context, base, branch string) []string {
	out, err := m.run(ctx, false, append([]string{"diff", "--name-only", "--end-of-options",
		"refs/remotes/origin/" + base + "...refs/remotes/origin/" + branch, "--"}, pinFiles...)...)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

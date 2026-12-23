package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// Bounds of a follow-up milestone created from the Desk: GitLab's title
// limit, and the owner's description without the operator's lines.
const (
	maxFollowUpTitle       = 255
	maxFollowUpDescription = 64 << 10
)

// FollowUpMilestoneView is the follow-up milestone created from the Desk.
type FollowUpMilestoneView struct {
	IID    int64  `json:"iid"`
	WebURL string `json:"webURL"`
}

// followUpRequest asks for a follow-up milestone of the follow-ups
// FollowUps, with the owner's title and description.
type followUpRequest struct {
	FollowUps   []int  `json:"followUps"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// followUpSource is what a follow-up milestone takes from its source: its
// owners (GitLab usernames), owner subjects and follow-ups, by number
// whether they are open.
type followUpSource struct {
	owners, subjects []string
	open             map[int]bool
}

// addFollowUps adds the follow-ups of r: one is open only while every
// source that has it says so.
func (f *followUpSource) addFollowUps(r *RetrospectiveView) {
	if r == nil {
		return
	}
	for _, fu := range r.FollowUps {
		open, seen := f.open[fu.Number]
		f.open[fu.Number] = fu.State == store.FollowUpOpen && (open || !seen)
	}
}

// createFollowUp creates the follow-up milestone of some of a milestone's
// follow-ups with the user's GitLab token: the owner's text, then the
// operator's lines (spec and autopilot markers, the source's owners and
// owner subjects, followup-of). Only the source's owner subjects with the
// steer grant may; follow-ups not open are refused. The operator settles
// them once it reads the followup-of line; the UI writes nothing.
func (s *Server) createFollowUp(w http.ResponseWriter, r *http.Request) {
	if !s.granted(w, r, s.authz.CanSteer, "steering") {
		return
	}
	req, ok := readFollowUp(w, r)
	if !ok {
		return
	}
	ap, tasks, iid, ok := s.loadMilestoneIID(w, r)
	if !ok {
		return
	}
	src, ok := s.followUpSource(w, r, ap, tasks, iid)
	if !ok {
		return
	}
	p := principalOf(r)
	if !slices.Contains(src.subjects, p.Username) {
		writeError(w, http.StatusForbidden, "only the milestone's owners may create a follow-up milestone")
		return
	}
	var unknown, taken []int
	for _, n := range req.FollowUps {
		switch open, ok := src.open[n]; {
		case !ok:
			unknown = append(unknown, n)
		case !open:
			taken = append(taken, n)
		}
	}
	if len(unknown) > 0 {
		writeErrorResponse(w, http.StatusBadRequest, ErrorResponse{Error: "the retrospective has no such follow-up", Unknown: unknown})
		return
	}
	if len(taken) > 0 {
		writeErrorResponse(w, http.StatusConflict, ErrorResponse{Error: "follow-ups already opened, taken or dismissed", Taken: taken})
		return
	}
	gl, tok, ok := s.writingGitLab(w, r, ap)
	if !ok {
		return
	}
	desc := followUpDescription(ap.Spec, req.Description, iid, req.FollowUps, src)
	m, err := gl.CreateMilestone(r.Context(), ap.Spec.GitLab.Project, gitlab.CreateMilestoneOptions{Title: req.Title, Description: desc})
	if err != nil {
		s.writeCreateMilestoneError(w, err, tok, "creating a follow-up milestone failed",
			"user", p.Username, "gitlabUser", tok.Username,
			"project", ap.Namespace+"/"+ap.Name, "milestone", iid)
		return
	}
	// Who created what from where, never the text.
	s.log.Info("audit", "action", "milestone.followup", "user", p.Username, "gitlabUser", tok.Username,
		"namespace", ap.Namespace, "project", ap.Name, "milestone", iid, "followUps", req.FollowUps, "created", m.IID)
	writeJSON(w, http.StatusCreated, FollowUpMilestoneView{IID: m.IID, WebURL: milestoneURL(ap, m)})
}

// writingGitLab returns the user's GitLab client for a write from the Desk,
// within the user's rate limit. It answers the request itself when not.
func (s *Server) writingGitLab(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject) (gitlab.API, *GitLabToken, bool) {
	gl, tok, ok := s.userGitLab(w, r, ap)
	if !ok {
		return nil, nil, false
	}
	if ok, _ := s.notes.Allow(principalOf(r).Username, time.Now()); !ok {
		writeError(w, http.StatusTooManyRequests, "too many requests, try again in a minute")
		return nil, nil, false
	}
	return gl, tok, true
}

// readFollowUp reads a follow-up request: a title of 1 to 255 characters
// on one line, a description of 1 byte to 64 KiB (both trimmed), at least
// one follow-up (deduplicated and sorted). It answers 400 itself.
func readFollowUp(w http.ResponseWriter, r *http.Request) (followUpRequest, bool) {
	var req followUpRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*maxFollowUpDescription))
	dec.DisallowUnknownFields()
	bad := func(msg string) (followUpRequest, bool) {
		writeError(w, http.StatusBadRequest, msg)
		return req, false
	}
	if err := dec.Decode(&req); err != nil {
		return bad("invalid request")
	}
	if !milestoneText(w, &req.Title, &req.Description) {
		return req, false
	}
	slices.Sort(req.FollowUps)
	if req.FollowUps = slices.Compact(req.FollowUps); len(req.FollowUps) == 0 {
		return bad("name at least one follow-up")
	}
	return req, true
}

// milestoneText trims a new milestone's title and description and checks
// them: a title of 1 to 255 characters on one line, a description of 1 byte
// to 64 KiB. It answers 400 itself.
func milestoneText(w http.ResponseWriter, title, description *string) bool {
	*title, *description = strings.TrimSpace(*title), strings.TrimSpace(*description)
	if n := utf8.RuneCountInString(*title); n == 0 || n > maxFollowUpTitle || strings.ContainsAny(*title, "\r\n") {
		badRequest(w, fmt.Sprintf("the title must have 1 to %d characters on one line", maxFollowUpTitle))
		return false
	}
	if *description == "" || len(*description) > maxFollowUpDescription {
		badRequest(w, fmt.Sprintf("the description must have 1 byte to %d KiB", maxFollowUpDescription>>10))
		return false
	}
	return true
}

// milestoneURL is the web page of the project's new milestone m.
func milestoneURL(ap *aiv1.AgentProject, m *gitlab.Milestone) string {
	return cmp.Or(m.WebURL, fmt.Sprintf("%s/-/milestones/%d", gitLabRef(ap).WebURL, m.IID))
}

// followUpSource reads the owners and follow-ups of the project's milestone
// iid: from its live tasks, else from its snapshot. A live milestone's
// snapshot adds what the operator settled there. It answers the request
// itself (404 without either, 500 when the database fails for a milestone
// without tasks).
func (s *Server) followUpSource(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject, tasks []aiv1.AgentTask, iid int64) (followUpSource, bool) {
	src := followUpSource{open: map[int]bool{}}
	web := gitLabRef(ap).WebURL
	st, coord := milestoneTasks(tasks, iid)
	if st != nil {
		src.owners, src.subjects = st.Spec.Owners, st.Spec.OwnerSubjects
		src.addFollowUps(liveRetrospective(web, nil, st, coord))
	}
	var d store.MilestoneDetail
	err := store.ErrNotFound
	if ds := s.milestoneDetailStore(); ds != nil {
		d, err = ds.Milestone(r.Context(), store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}, iid, time.Now())
	}
	switch {
	case err == nil:
		if st == nil {
			src.owners, src.subjects = d.Owners, d.OwnerSubjects
		}
		src.addFollowUps(storedRetrospective(web, nil, d))
	case st != nil:
		if !errors.Is(err, store.ErrNotFound) {
			s.log.Error(err, "cannot read the milestone's snapshot", "namespace", ap.Namespace, "project", ap.Name, "milestone", iid)
		}
	case errors.Is(err, store.ErrNotFound):
		notFound(w)
		return src, false
	default:
		s.internalError(w, err)
		return src, false
	}
	return src, true
}

// milestoneHeaderOpts chooses which /agent header lines milestoneHeader emits.
type milestoneHeaderOpts struct {
	Spec, Autopilot  bool
	Owners, Subjects []string
	// Repos are the companion repo lines, in order.
	Repos []milestoneRepo
}

// milestoneRepo is one "<prefix> repo <project> [merge]" line.
type milestoneRepo struct {
	Project string `json:"project"`
	Merge   bool   `json:"merge"`
}

// milestoneHeader is the operator's header lines for a new milestone: the
// chosen markers, then owners and owner-subjects, then the repo lines.
// Spec is omitted when it matches the autopilot marker (same rule as
// follow-ups today).
func milestoneHeader(spec aiv1.AgentProjectSpec, h milestoneHeaderOpts) []string {
	prefix := spec.Workflow.WithDefaults().CommandPrefix
	var lines []string
	if h.Spec {
		if m := spec.Milestones.Marker(); m != "" && m != spec.Milestones.Autopilot() {
			lines = append(lines, m)
		}
	}
	if h.Autopilot {
		if m := spec.Milestones.Autopilot(); m != "" {
			lines = append(lines, m)
		}
	}
	if owners := notify.Usernames(h.Owners); len(owners) > 0 {
		lines = append(lines, prefix+" owners @"+strings.Join(owners, " @"))
	}
	if len(h.Subjects) > 0 {
		lines = append(lines, prefix+" owner-subjects "+strings.Join(h.Subjects, " "))
	}
	for _, r := range h.Repos {
		line := prefix + " repo " + r.Project
		if r.Merge {
			line += " merge"
		}
		lines = append(lines, line)
	}
	return lines
}

// stripOperatorLines removes the owners, owner-subjects and followup-of
// lines the operator reads, so a create can rewrite them.
func stripOperatorLines(text, prefix string) string {
	text = notify.WithoutOwnerSubjects(notify.WithoutOwners(text, prefix), prefix)
	return strings.TrimSpace(rules.WithoutFollowUpOf(text, prefix))
}

// writeCreateMilestoneError maps a gl.CreateMilestone error to the Desk
// response. kv are extra log fields; status is appended.
func (s *Server) writeCreateMilestoneError(w http.ResponseWriter, err error, tok *GitLabToken, msg string, kv ...any) {
	s.writeCreateError(w, err, tok, "a milestone", "GitLab refused the milestone; is the title taken?", msg, kv...)
}

// writeCreateError maps the error of creating what ("a milestone") in GitLab
// to the Desk response, refused when GitLab did not take the content.
func (s *Server) writeCreateError(w http.ResponseWriter, err error, tok *GitLabToken, what, refused, msg string, kv ...any) {
	code := gitlab.StatusCode(err)
	s.log.Info(msg, append(append([]any{}, kv...), "status", code)...)
	switch code {
	case http.StatusUnauthorized:
		s.gitlabRejected(w, tok)
	case http.StatusForbidden, http.StatusNotFound:
		writeError(w, http.StatusForbidden, "GitLab did not let you create "+what)
	case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
		writeError(w, http.StatusConflict, refused)
	default:
		_, noun, _ := strings.Cut(what, " ")
		writeError(w, http.StatusBadGateway, "GitLab did not create the "+noun)
	}
}

// followUpDescription is the description of a follow-up milestone of the
// source's follow-ups numbers: the owner's text without the lines the
// operator reads from it here (owners, owner subjects, followup-of), a
// blank line, then the spec and autopilot markers, the source's owners
// and owner subjects and the followup-of line, each on its own line.
func followUpDescription(spec aiv1.AgentProjectSpec, text string, iid int64, numbers []int, src followUpSource) string {
	prefix := spec.Workflow.WithDefaults().CommandPrefix
	lines := append(milestoneHeader(spec, milestoneHeaderOpts{
		Spec: true, Autopilot: true, Owners: src.owners, Subjects: src.subjects,
	}), rules.FollowUpOfLine(prefix, iid, numbers))
	return withHeader(stripOperatorLines(text, prefix), lines)
}

// withHeader is text, a blank line, then the operator's lines, one per line.
func withHeader(text string, lines []string) string {
	if text == "" {
		return strings.Join(lines, "\n")
	}
	return text + "\n\n" + strings.Join(lines, "\n")
}

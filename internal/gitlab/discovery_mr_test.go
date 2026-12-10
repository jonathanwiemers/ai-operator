package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

const projectsField = `projects(includeSubgroups: true, first: 100, after: $pCursor) {
      nodes { fullPath archived lastActivityAt milestones(state: active, first: 20) { nodes { iid title description updatedAt } } }
      pageInfo { hasNextPage endCursor }
    }`

const issuesField = `issues(includeSubgroups: true, state: opened, labelName: [$label], first: 100, after: $iCursor) {
      nodes { reference(full: true) }
      pageInfo { hasNextPage endCursor }
    }`

const mrsField = `mergeRequests(includeSubgroups: true, state: opened, first: 100, after: $mCursor) {
      nodes { sourceBranch author { username } project { fullPath } sourceProject { fullPath } }
      pageInfo { hasNextPage endCursor }
    }`

func TestDiscoveryQueryGolden(t *testing.T) {
	open := connection{open: true}
	without, _ := discoveryQuery("g", "agent::ready", open, open, connection{})
	// The query without merge requests, as it was before they were added.
	want := "query($group: ID!, $pCursor: String, $label: String!, $iCursor: String) {\n" +
		"  queryComplexity { score limit }\n  group(fullPath: $group) {\n    " +
		projectsField + "\n    " + issuesField + "\n  }\n}"
	if without != want {
		t.Errorf("query without merge requests:\n%s\nwant:\n%s", without, want)
	}
	with, vars := discoveryQuery("g", "agent::ready", open, open, open)
	want = "query($group: ID!, $pCursor: String, $label: String!, $iCursor: String, $mCursor: String) {\n" +
		"  queryComplexity { score limit }\n  group(fullPath: $group) {\n    " +
		projectsField + "\n    " + issuesField + "\n    " + mrsField + "\n  }\n}"
	if with != want {
		t.Errorf("query with merge requests:\n%s\nwant:\n%s", with, want)
	}
	if v, ok := vars["mCursor"]; !ok || v != nil {
		t.Errorf("mCursor = %v (%v), want null", v, ok)
	}
}

func mrNode(project, source, branch, author string) map[string]any {
	n := map[string]any{"sourceBranch": branch, "project": map[string]any{"fullPath": project}}
	if source != "" {
		n["sourceProject"] = map[string]any{"fullPath": source}
	}
	if author != "" {
		n["author"] = map[string]any{"username": author}
	}
	return n
}

func TestDiscoverGroupMergeRequestsPaginate(t *testing.T) {
	c, reqs := gqlServer(t, func(n int, req gqlRequest, w http.ResponseWriter) {
		switch n {
		case 1:
			writeData(w, 90, map[string]any{
				"projects": page(projectNodes(0, 2), false, "p1"),
				"mergeRequests": page([]any{
					mrNode("jo.wiemers/p0", "jo.wiemers/p0", "renovate/zod-4.x", "renovate-bot"),
					mrNode("jo.wiemers/p1", "", "renovate/x", ""),
				}, true, "m1"),
			})
		case 2:
			if req.Variables["mCursor"] != "m1" {
				t.Errorf("mCursor = %v", req.Variables["mCursor"])
			}
			writeData(w, 30, map[string]any{"mergeRequests": page([]any{
				mrNode("jo.wiemers/p1", "someone/p1", "renovate/y", "dev"),
			}, false, "m2")})
		default:
			t.Errorf("request %d", n)
		}
	})
	got, err := c.DiscoverGroup(context.Background(), "jo.wiemers", DiscoverOptions{MergeRequests: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(*reqs))
	}
	if q := (*reqs)[0].Query; !strings.Contains(q, "mergeRequests(") || strings.Contains(q, "issues(") {
		t.Errorf("first query:\n%s", q)
	}
	if q := (*reqs)[1].Query; strings.Contains(q, "projects(") || !strings.Contains(q, "mergeRequests(") {
		t.Errorf("second query should ask for merge requests only:\n%s", q)
	}
	want := []DiscoveredMR{
		{Project: "jo.wiemers/p0", SourceProject: "jo.wiemers/p0", SourceBranch: "renovate/zod-4.x", Author: "renovate-bot"},
		{Project: "jo.wiemers/p1", SourceBranch: "renovate/x"},
		{Project: "jo.wiemers/p1", SourceProject: "someone/p1", SourceBranch: "renovate/y", Author: "dev"},
	}
	if fmt.Sprint(got.MergeRequests) != fmt.Sprint(want) {
		t.Errorf("merge requests = %+v, want %+v", got.MergeRequests, want)
	}
}

func TestDiscoverGroupWithoutMergeRequests(t *testing.T) {
	c, _ := gqlServer(t, func(_ int, _ gqlRequest, w http.ResponseWriter) {
		writeData(w, 20, map[string]any{"projects": page(projectNodes(0, 1), false, "")})
	})
	_, err := c.DiscoverGroup(context.Background(), "jo.wiemers", DiscoverOptions{MergeRequests: true})
	if err == nil || !strings.Contains(err.Error(), "answer without merge requests") {
		t.Errorf("err = %v", err)
	}
}

// estimateComplexity scores a query like GitLab does in outline: every field
// counts 1 plus its children, and a connection with first: n multiplies its
// children by 1 + n/100.
func estimateComplexity(q string) float64 {
	q = q[strings.IndexByte(q, '{'):]
	type frame struct {
		sum, mult float64
	}
	stack := []frame{{mult: 1}}
	mult := 1.0 // of the last field read, for the block it opens
	for i := 0; i < len(q); i++ {
		switch ch := q[i]; {
		case ch == '(':
			end := strings.IndexByte(q[i:], ')') + i
			if j := strings.Index(q[i:end], "first: "); j >= 0 {
				n, _ := strconv.Atoi(strings.Fields(q[i+j+len("first: ") : end])[0])
				mult = 1 + float64(n)/100
			}
			i = end
		case ch == '{':
			stack = append(stack, frame{mult: mult})
			mult = 1
		case ch == '}':
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			stack[len(stack)-1].sum += top.sum * top.mult
		case ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z':
			for i+1 < len(q) && (q[i+1] >= 'a' && q[i+1] <= 'z' || q[i+1] >= 'A' && q[i+1] <= 'Z') {
				i++
			}
			stack[len(stack)-1].sum++
			mult = 1
		}
	}
	return stack[0].sum
}

// TestDiscoveryComplexityWithMergeRequests decides that the merge requests
// share the POST: GitLab scored the projects and issues query 68 (measured
// on gitlab.com, docs/specs/group-projects.spec.md), and the estimate scaled
// to that measurement stays well under the set's limit of 200.
func TestDiscoveryComplexityWithMergeRequests(t *testing.T) {
	open := connection{open: true}
	base, _ := discoveryQuery("g", "l", open, open, connection{})
	with, _ := discoveryQuery("g", "l", open, open, open)
	score := 68 * estimateComplexity(with) / estimateComplexity(base)
	if score >= 150 {
		t.Errorf("estimated complexity %.0f for 100 projects with merge requests, want under 150 to keep room below 200", score)
	}
	t.Logf("estimated complexity %.0f (base %.0f, with %.0f)", score, estimateComplexity(base), estimateComplexity(with))
}

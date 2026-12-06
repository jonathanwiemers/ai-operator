package runner

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// Limits of the web sources a plan turn stores (aiv1.TurnWeb and
// aiv1.PlanWebSource).
const (
	maxTurnSearches = 10
	maxTurnSources  = 30
	maxPlanSources  = 50
	maxWebTitleLen  = 200
	maxWebUsedFor   = 300
	maxWebHostLen   = 255
)

// normalizeWebURL is a web source's identity: scheme and host lowercased,
// user info, fragment, default port and trailing slashes removed, query
// kept. ok is false for anything but an http or https URL with a host, and
// for a result over 2048 bytes. host is the lowercased host name.
func normalizeWebURL(raw string) (norm, host string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" {
		return "", "", false
	}
	u.Host = strings.ToLower(u.Host)
	host = u.Hostname()
	if host == "" || len(host) > maxWebHostLen {
		return "", "", false
	}
	if p := u.Port(); (u.Scheme == "http" && p == "80") || (u.Scheme == "https" && p == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+p)
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), strings.TrimRight(u.RawPath, "/")
	norm = u.String()
	if len(norm) > maxWebURLLen {
		return "", "", false
	}
	return norm, host, true
}

// webText makes untrusted web text inert and cuts it to n characters.
func webText(s string, n int) string {
	return textutil.Truncate(notify.Inert(s), n-1)
}

// turnWeb merges the sources the agent rated with the web calls the turn's
// stream showed: listed sources keyed by normalized URL, marked opened by a
// successful fetch, plus pages fetched but not listed with rating 0. It
// returns nil when the turn has neither sources nor searches.
func turnWeb(sources []planTurnSource, calls []WebCall) *aiv1.TurnWeb {
	var list []aiv1.WebSource
	index := map[string]int{}
	for _, s := range sources {
		norm, host, ok := normalizeWebURL(s.URL)
		if !ok {
			continue
		}
		helpful := min(max(s.Helpful, 1), 3)
		title, usedFor := webText(s.Title, maxWebTitleLen), webText(s.UsedFor, maxWebUsedFor)
		if i, seen := index[norm]; seen { // one page is one source: the highest rating wins
			e := &list[i]
			e.Helpful, e.Title, e.UsedFor = max(e.Helpful, helpful), cmp.Or(e.Title, title), cmp.Or(e.UsedFor, usedFor)
			continue
		}
		index[norm] = len(list)
		list = append(list, aiv1.WebSource{URL: norm, Title: title, Host: host, Helpful: helpful, UsedFor: usedFor})
	}
	var searches []string
	for _, c := range calls {
		switch {
		case c.Tool == "WebSearch":
			if q := webText(c.Query, maxWebQueryLen); q != "" && len(searches) < maxTurnSearches && !slices.Contains(searches, q) {
				searches = append(searches, q)
			}
		case c.Tool == "WebFetch" && !c.Failed:
			norm, host, ok := normalizeWebURL(c.URL)
			if !ok {
				continue
			}
			i, seen := index[norm]
			if !seen {
				i, index[norm] = len(list), len(list)
				list = append(list, aiv1.WebSource{URL: norm, Host: host})
			}
			e := &list[i]
			e.Opened = true
			if c.Subagent {
				e.By = "web" // the subagent path was used, even when the planner opened it too
			} else if e.By == "" {
				e.By = "planner"
			}
		}
	}
	if len(list) == 0 && len(searches) == 0 {
		return nil
	}
	for i := range list {
		list[i].Title = cmp.Or(list[i].Title, webText(list[i].Host, maxWebTitleLen))
	}
	slices.SortStableFunc(list, func(a, b aiv1.WebSource) int { return cmp.Compare(b.Helpful, a.Helpful) })
	return &aiv1.TurnWeb{Searches: searches, Sources: list[:min(len(list), maxTurnSources)]}
}

// foldWebSources adds a turn's sources at at to the plan's ranking: by
// score, then turns, then latest use, all descending, at most 50. A turn
// without sources returns list unchanged.
func foldWebSources(list []aiv1.PlanWebSource, web *aiv1.TurnWeb, at metav1.Time) []aiv1.PlanWebSource {
	if web == nil || len(web.Sources) == 0 {
		return list
	}
	out := slices.Clone(list)
	for _, s := range web.Sources {
		i := slices.IndexFunc(out, func(e aiv1.PlanWebSource) bool { return e.URL == s.URL })
		if i < 0 {
			i, out = len(out), append(out, aiv1.PlanWebSource{URL: s.URL})
		}
		e := &out[i]
		e.Score, e.Turns, e.Best, e.LastAt, e.Host = e.Score+s.Helpful, e.Turns+1, max(e.Best, s.Helpful), at, s.Host
		if s.Helpful >= 1 {
			e.Title = s.Title // a listed turn's title; an opened-only turn's is just the host
		} else {
			e.Title = cmp.Or(e.Title, s.Title)
		}
		e.UsedFor = cmp.Or(s.UsedFor, e.UsedFor)
	}
	slices.SortStableFunc(out, func(a, b aiv1.PlanWebSource) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.Turns, a.Turns), b.LastAt.Compare(a.LastAt.Time))
	})
	return out[:min(len(out), maxPlanSources)]
}

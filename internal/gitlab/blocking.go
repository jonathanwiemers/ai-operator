package gitlab

import (
	"context"
	"errors"
	"strings"
)

// NoBlockingLinks reports whether GitLab refused a blocking link because the
// instance has none (GitLab Free), as opposed to, say, a missing permission.
func NoBlockingLinks(err error) bool {
	var gerr *Error
	if !errors.As(err, &gerr) {
		return false
	}
	switch gerr.StatusCode {
	case 400, 422:
		return true
	case 403:
		body := strings.ToLower(gerr.Body)
		return strings.Contains(body, "blocked issues") || strings.Contains(body, "subscription") || strings.Contains(body, "licen")
	}
	return false
}

// LinkBlocked links issue iid of project as blocked by issue on, or as related
// to it where the instance has no blocking links. An existing link stays.
func LinkBlocked(ctx context.Context, gl API, project string, iid, on int64) error {
	err := gl.CreateIssueLink(ctx, project, iid, on, LinkIsBlockedBy)
	if NoBlockingLinks(err) {
		err = gl.CreateIssueLink(ctx, project, iid, on, LinkRelatesTo)
	}
	if StatusCode(err) == 409 {
		return nil
	}
	return err
}

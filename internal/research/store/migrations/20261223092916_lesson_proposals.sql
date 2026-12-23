-- One row per proposal of a project's lessons run (#1164). The operator
-- writes them as the owner; the Desk, as the reader login, may update only
-- the decision columns (state, decided_*, reason, baseline, issue_*; see
-- grant in migrate.go), so it cannot change what was proposed. An open
-- proposal is accepted, dismissed or, after 30 days, expired. An accepted
-- one without issue_url is a claim: its issue is not created yet.
-- issue_namespace and issue_project name the AgentProject the issue landed
-- in, which can differ from the proposal's. Title, change, why and evidence
-- are untrusted agent text. Retention deletes expired rows.

CREATE TABLE lesson_proposals (
    id              bigserial PRIMARY KEY,
    namespace       text NOT NULL,
    project         text NOT NULL,
    run             text NOT NULL,
    created_at      timestamptz NOT NULL,
    title           text NOT NULL,
    target          text NOT NULL,
    files           text[] NOT NULL DEFAULT '{}',
    change          text NOT NULL,
    why             text NOT NULL DEFAULT '',
    evidence        jsonb NOT NULL DEFAULT '[]',
    metric          text NOT NULL,
    state           text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'accepted', 'dismissed', 'expired')),
    decided_by      text NOT NULL DEFAULT '',
    decided_at      timestamptz,
    reason          text NOT NULL DEFAULT '',
    baseline        jsonb,
    issue_url       text NOT NULL DEFAULT '',
    issue_namespace text NOT NULL DEFAULT '',
    issue_project   text NOT NULL DEFAULT '',
    issue_iid       bigint NOT NULL DEFAULT 0,
    expires_at      timestamptz NOT NULL,
    UNIQUE (namespace, project, run, title)
);
CREATE INDEX lesson_proposals_project_idx ON lesson_proposals (namespace, project, id DESC);
CREATE INDEX lesson_proposals_open_idx ON lesson_proposals (namespace, project, created_at) WHERE state = 'open';
CREATE INDEX lesson_proposals_expires_idx ON lesson_proposals (expires_at);

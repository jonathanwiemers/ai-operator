-- Cases and what was done about them (#1173), written by the operator as the
-- owner. A case is a problem or question that stopped the work: one issue
-- (NULL: the milestone) with one kind; it is open while closed_at is NULL. An
-- action is one thing done about it, with the hint given and whether it
-- worked. The keys make writes idempotent. cause and hint are free text of
-- users and agents: untrusted, and stored in these two tables only, cut to
-- 500 and 2000 characters. case_key has no foreign key: a case and its
-- actions expire on their own. Retention deletes expired rows.

CREATE TABLE pilot_cases (
    id            bigserial PRIMARY KEY,
    key           text NOT NULL UNIQUE,
    namespace     text NOT NULL,
    project       text NOT NULL,
    milestone_iid bigint,
    issue_iid     bigint,
    queue         boolean NOT NULL DEFAULT false,
    kind          text NOT NULL,
    cause         text NOT NULL DEFAULT '',
    fingerprint   text NOT NULL DEFAULT '',
    failed_jobs   jsonb NOT NULL DEFAULT '[]',
    opened_at     timestamptz NOT NULL,
    reopened_at   timestamptz,
    closed_at     timestamptz,
    handled_by    text NOT NULL DEFAULT '' CHECK (handled_by IN ('', 'owner', 'pilot', 'operator')),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX pilot_cases_kind_idx ON pilot_cases (namespace, project, kind, opened_at);
CREATE INDEX pilot_cases_expires_idx ON pilot_cases (expires_at);
-- A problem has one open case at most, also with two writers.
CREATE UNIQUE INDEX pilot_cases_open_idx ON pilot_cases
    (namespace, project, coalesce(milestone_iid, 0), queue, coalesce(issue_iid, 0), kind) WHERE closed_at IS NULL;

CREATE TABLE pilot_case_actions (
    id         bigserial PRIMARY KEY,
    key        text NOT NULL UNIQUE,
    case_key   text NOT NULL,
    at         timestamptz NOT NULL,
    by         text NOT NULL CHECK (by IN ('owner', 'pilot', 'operator')),
    actor      text NOT NULL DEFAULT '',
    action     text NOT NULL,
    hint       text NOT NULL DEFAULT '',
    result     text NOT NULL DEFAULT 'pending' CHECK (result IN ('pending', 'worked', 'failed')),
    expires_at timestamptz NOT NULL
);
CREATE INDEX pilot_case_actions_case_idx ON pilot_case_actions (case_key);
CREATE INDEX pilot_case_actions_expires_idx ON pilot_case_actions (expires_at);

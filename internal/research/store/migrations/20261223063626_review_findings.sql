-- One row per finding of a review round (#1158), written by the operator as
-- the owner from the AgentTasks' status.run.reviewFindings and read by the
-- UI's metrics. The key (finding/<task UID>/<run>/<round>/<index>, index the
-- position in its round from 0) makes writes idempotent: a finding seen twice
-- is one row. Detail and suggestion stay in the merge request comments.
-- The IIDs are NULL when the task has none. Retention deletes expired rows.

CREATE TABLE review_findings (
    id            bigserial PRIMARY KEY,
    key           text NOT NULL UNIQUE,
    at            timestamptz NOT NULL,
    namespace     text NOT NULL,
    project       text NOT NULL,
    milestone_iid bigint,
    issue_iid     bigint,
    mr_iid        bigint,
    task          text NOT NULL,
    run           bigint NOT NULL,
    round         integer NOT NULL,
    reviewer      text NOT NULL DEFAULT '',
    severity      text NOT NULL DEFAULT '',
    blocking      boolean NOT NULL,
    title         text NOT NULL DEFAULT '',
    file          text NOT NULL DEFAULT '',
    line          bigint NOT NULL DEFAULT 0,
    expires_at    timestamptz NOT NULL
);
CREATE INDEX review_findings_project_at_idx ON review_findings (namespace, project, at);
CREATE INDEX review_findings_expires_idx ON review_findings (expires_at);

-- The jobs of other apps after their end (docs/specs/desk-jobs-page.spec.md),
-- written by the operator as the owner when a job has ended and again before
-- it is deleted. uid makes writes idempotent. title, link and message are
-- texts of the app or its agent: untrusted, and shown to the project's owners
-- only. A job's instructions and tokens are never stored. cost_usd is NULL
-- when the cost is unknown. Its engine calls are in agent_calls under the key
-- job/<uid>/<seq>. Retention deletes expired rows.

CREATE TABLE agent_jobs (
    id                bigserial PRIMARY KEY,
    uid               text NOT NULL UNIQUE,
    namespace         text NOT NULL,
    project           text NOT NULL,
    client            text NOT NULL,
    name              text NOT NULL,
    title             text NOT NULL DEFAULT '',
    link              text NOT NULL DEFAULT '',
    phase             text NOT NULL CHECK (phase IN ('Succeeded', 'Failed', 'Cancelled')),
    message           text NOT NULL DEFAULT '',
    engine            text NOT NULL DEFAULT '',
    model             text NOT NULL,
    web_search        boolean NOT NULL DEFAULT false,
    mcp_host          text NOT NULL DEFAULT '',
    cost_usd          numeric(12,4),
    max_cost_usd      numeric(12,4) NOT NULL,
    timeout_seconds   integer NOT NULL,
    created_at        timestamptz NOT NULL,
    started_at        timestamptz,
    finished_at       timestamptz NOT NULL,
    callback          text NOT NULL DEFAULT '' CHECK (callback IN ('', 'pending', 'delivered', 'failed')),
    callback_error    text NOT NULL DEFAULT '',
    expires_at        timestamptz NOT NULL
);
CREATE INDEX agent_jobs_created_idx ON agent_jobs (created_at DESC, uid DESC);
CREATE INDEX agent_jobs_client_idx ON agent_jobs (namespace, project, client, finished_at DESC);
CREATE INDEX agent_jobs_expires_idx ON agent_jobs (expires_at);

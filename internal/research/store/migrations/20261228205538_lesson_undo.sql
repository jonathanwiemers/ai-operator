-- The undo of a lesson that got worse (#1254), an issue like the one of an
-- accept. undo_by and undo_at without undo_url are a claim: the issue is not
-- created yet. undo_namespace and undo_project name the AgentProject it
-- landed in. The Desk's login writes these columns (see
-- lessonDecisionColumns in migrate.go).

ALTER TABLE lesson_proposals
    ADD COLUMN undo_by        text NOT NULL DEFAULT '',
    ADD COLUMN undo_at        timestamptz,
    ADD COLUMN undo_url       text NOT NULL DEFAULT '',
    ADD COLUMN undo_namespace text NOT NULL DEFAULT '',
    ADD COLUMN undo_project   text NOT NULL DEFAULT '',
    ADD COLUMN undo_iid       bigint NOT NULL DEFAULT 0;

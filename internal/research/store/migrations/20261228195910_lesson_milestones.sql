-- What the weekly runs found out about a lesson without CI job names, per
-- milestone (#1252), written by the operator as the owner. seen_at is when
-- the first run saw all of the finished milestone's evidence, NULL until
-- then: only a seen milestone counts. evidence is what the runs marked as the
-- lesson's problem in it, a list of store.MarkedEvidence, [] when they saw
-- the milestone without it; its texts are untrusted. Rows go with their
-- lesson.

CREATE TABLE lesson_milestones (
    lesson_id     bigint NOT NULL REFERENCES lesson_proposals (id) ON DELETE CASCADE,
    milestone_iid bigint NOT NULL,
    seen_at       timestamptz,
    evidence      jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY (lesson_id, milestone_iid)
);

-- The run that proposed a lesson has seen the finished milestones of the 90
-- days it looked back on.
INSERT INTO lesson_milestones (lesson_id, milestone_iid, seen_at)
SELECT l.id, m.iid, l.created_at
FROM lesson_proposals l JOIN desk_milestones m USING (namespace, project)
WHERE cardinality(l.jobs) = 0 AND m.done_at < l.created_at AND m.started_at >= l.created_at - interval '90 days';

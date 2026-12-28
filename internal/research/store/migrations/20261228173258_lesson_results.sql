-- A lesson is judged by its own problem instead of a general metric (#1248).
-- problem names it, jobs are the CI jobs the change should keep green (their
-- names, empty when the weekly run counts the lesson). The operator writes
-- the result: when the issue landed, when the lesson was live, when it was
-- last counted, when its verdict became final, the verdict and its counts.
-- The Desk's login may update none of these columns (see
-- lessonDecisionColumns in migrate.go). problem is untrusted agent text.

ALTER TABLE lesson_proposals
    ADD COLUMN problem    text NOT NULL DEFAULT '',
    ADD COLUMN jobs       text[] NOT NULL DEFAULT '{}',
    ADD COLUMN landed_at  timestamptz,
    ADD COLUMN live_at    timestamptz,
    ADD COLUMN checked_at timestamptz,
    ADD COLUMN final_at   timestamptz,
    ADD COLUMN verdict    text NOT NULL DEFAULT '',
    ADD COLUMN counts     jsonb,
    ALTER COLUMN metric SET DEFAULT '';

-- Existing lessons count by the CI jobs they cite, each once in its first
-- spelling, in the order of the evidence.
UPDATE lesson_proposals l SET jobs = j.jobs
FROM (
    SELECT id, array_agg(job ORDER BY n) AS jobs
    FROM (
        SELECT DISTINCT ON (p.id, lower(e.item->>'text')) p.id, e.item->>'text' AS job, e.n
        FROM lesson_proposals p, jsonb_array_elements(p.evidence) WITH ORDINALITY AS e (item, n)
        WHERE e.item->>'kind' = 'ciJob' AND e.item->>'text' <> ''
        ORDER BY p.id, lower(e.item->>'text'), e.n
    ) once
    GROUP BY id
) j
WHERE l.id = j.id;

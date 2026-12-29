-- The events of one kind in a time range. The spend queries (spendWith) read
-- the run.finished and checkpoint events of every scope, the Metrics page the
-- merged, companion.merged, paused and resumed events of its range: without
-- an index that starts with kind each of them read all events.
CREATE INDEX history_events_kind_at_idx ON history_events (kind, at);

-- The configured model of a call when it differs from model, the model
-- that ran as the engine reports it (#1154): e.g. "opus" for a call that
-- ran claude-opus-5-6. NULL: they agree, the engine reported no models, or
-- rows from before this column.
ALTER TABLE agent_calls ADD COLUMN requested_model TEXT NULL;

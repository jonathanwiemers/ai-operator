-- Prompt and guide version of a call (#1158): hashes (12 hex characters) of
-- its system prompt with the role's instructions, and of the repository's
-- CLAUDE.md and AGENTS.md at the commit the call started on. NULL: nothing
-- to hash, or rows from before these columns.
ALTER TABLE agent_calls
	ADD COLUMN prompt_version TEXT NULL,
	ADD COLUMN guide_version TEXT NULL;

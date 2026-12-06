-- Web sources of a plan chat turn: the pages and searches the turn used, as
-- JSON {searches, sources}. NULL on every other row and on old rows. The
-- operator writes it with the agent reply, like decisions; the policies are
-- unchanged.
ALTER TABLE chat_messages ADD COLUMN web jsonb;

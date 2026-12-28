-- When the operator's built-in prompts changed (#1250), written by the
-- operator as the owner: a row each time the running operator has another
-- prompt for a role than the role's newest row. hash is the version of the
-- role's built-in system prompts without role instructions. A lesson for a
-- built-in prompt is live from the first change after its issue landed. The
-- first row of a role is from the first start with this table. Rows are few
-- and do not expire.

CREATE TABLE builtin_prompts (
    role  text NOT NULL,
    hash  text NOT NULL,
    since timestamptz NOT NULL,
    PRIMARY KEY (role, since)
);

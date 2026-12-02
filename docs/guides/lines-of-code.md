# Lines of code

The Desk shows the lines the agents wrote and merged next to the cost, so
you can tell what a dollar bought. This page explains the two kinds of
lines and where you see them. Cost and budgets are in
[Budgets and spend](budgets-and-spend.md).

The Desk counts two kinds of lines next to the cost. Both show as
`+added/−deleted`, for example `+40/−5`, and neither replaces the other.

- **[Written lines](../concepts/glossary.md#written-lines)** measure effort:
  the lines of every step commit the implementer calls left, rewrites and
  fix rounds included. Every file counts, tests and docs too.
- **[Merged lines](../concepts/glossary.md#merged-lines)** measure the
  outcome: the final diff of the issue's merge requests, counted once from
  GitLab when each one merges on an autopilot milestone. They are split
  into four categories.

A file's category comes from its new path, or the old path of a deleted
file. The first match wins:

| Category | Paths |
|---|---|
| generated | `zz_generated*`, the web UI's generated types, the CRD and RBAC manifests, `charts/*/files/**`, protobuf Go code, `go.sum`, `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock` |
| tests | Go test files, `**/test/**`, `**/tests/**`, `**/testdata/**`, `*.test.*`, TypeScript spec files |
| docs | `docs/**`, `*.md` |
| production | everything else |

So a Go test file under `docs/` is tests, and a Markdown file among the
generated web types is generated. The same list applies to every
repository, companions included, and you cannot change it. The exact
patterns are in [Merged lines](../contributing/design.md#merged-lines).

**Companions count to the home issue.** The merged lines of an issue's
[companion](../concepts/glossary.md#companion-repository) merge requests add
to the issue's merged lines, and per project they count under the home
project. A companion that merges later does not move the issue's merge
time. In a milestone's *Issues* table, *Merged* shows the production lines;
its tooltip lists the four categories and each companion's share, for
example `group/infra +12/−3`.

**Cost per 100 merged production lines.** The cost of all calls of the
issues merged in the scope or range, calls before the range included,
divided by their merged production lines (added plus deleted, companions
included), times 100. Only measured issues count, on both sides: an issue
without merged lines adds neither cost nor lines, and the figure says
which share was measured, for example "2 of 3 measured". It carries the
same notes as the cost (unmetered calls, old token basis).

**What the signs mean.**

- `—`: not measured. The issue merged before the Desk counted merged
  lines, or GitLab's diff could not be read at merge. For the cost per 100
  lines: the cost is unknown or there are no production lines.
- `≥ +A/−D`: a partial count. GitLab sent some file's diff without its
  content (collapsed or too large); those lines are not guessed, so the
  real count is higher.
- `≤ $1.20`: a cost per 100 lines over a partial count, so the real figure
  is lower.

There is no backfill: merged lines start with the first merge after the
release that added them, and older issues show `—`. Written lines exist
for every call the research database still keeps.

## Next

- [Budgets and spend](budgets-and-spend.md): the cost these lines belong to.
- [Cost levers](cost-levers.md): compare the cost per merged line.

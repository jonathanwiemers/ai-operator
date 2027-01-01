# CLAUDE.md

## Development

- Merge requests are opened on GitLab
  (`https://gitlab.com/jo.wiemers/ai-operator`). The GitLab pipeline
  (`.gitlab-ci.yml`) must be green before merge. GitHub mirrors `main`.
  Both GitLab (release jobs, registry.gitlab.com, what the cluster runs) and
  GitHub (`release.yml`, ghcr.io) build releases; see `docs/contributing/releasing.md`.
- Go 1.27. After changing types or kubebuilder markers in `api/` or
  `internal/controller/`, run `make generate manifests`. CI fails if the
  generated files (deepcopy, CRDs, RBAC, the chart's `files/`) are out of date.
- Before pushing: `gofmt`, `go vet ./...`, `make helm-lint`, and the tests of
  the packages you changed only: `go test ./internal/<pkg>/...`, narrowed with
  `-run` in big packages such as `internal/runner`, without `-race`. Do not
  run `make test` (the whole suite with `-race`) locally: on the shared agent
  node it takes up to an hour. CI runs the suite on merge requests that
  change Go (without `-race`) and with `-race` in the nightly pipeline. After changing
  Markdown or a `docs/….md` ref, also run `go test ./internal/docscheck/`
  (links, anchors, page caps); a change to docs only needs no other tests.
  As the last step after changing Go code, `api/` types, `internal/ui`
  views or the chart, run `git add -A && mise run check`. It is the CI
  `check` job: gofmt, vet, drift, build, deadcode, vulncheck and helm-lint,
  with the failed steps named at the end. Stage first: the `drift` step
  regenerates the files and then runs `git diff --exit-code`, so with
  unstaged changes it always fails on your own edits. Once everything is
  staged, a diff it prints is a generated file that was out of date: keep
  the regenerated file, stage it and run `mise run check drift` again.
  Staging is not committing. After a later fix, repeat only the steps it can
  affect, e.g. `mise run check vet deadcode`.
  After changing `web/` or a view in `internal/ui/`, run all steps of the
  CI `web:check` job:
  1. `make ui-e2e-journey`: runs `make ui` (unit tests, type-check, build,
     bundle budget), then the journey checks at 1280 px;
  2. `cd web && npm run knip`: unused files, exports and dependencies;
  3. `cd web && git add -A && npm run e2e:changed`: the browser checks whose
     lines you changed, at every width. It reads `git diff`, so a new spec
     file is skipped until it is staged; staging is not committing.
  CI on merge requests runs no other browser checks, so also run the spec
  files that cover the view or component you changed, at every width:
  `cd web && npx playwright test e2e/<file>.spec.ts`. Otherwise a check you
  broke turns `main` red in the nightly full set. A new check of a daily
  journey gets `journeyAt` from `web/e2e/journey.ts`.
  Your container should run the `agent-web` image, which brings Chromium. If
  Chromium does not start (for example `libglib-2.0` is missing), that is an
  exception to report, and the browser checks did not run: never report them
  as passed. Then:
  1. run what needs no browser: `make ui`, `npm run knip`, and
     `npx tsc -p e2e/tsconfig.json --noEmit` in `web/`;
  2. read the specs that cover the view you changed, and compare each
     expectation (text, role, order, position) with your new markup;
  3. check by hand what fails most easily unseen: text and badges reach a
     contrast of 4.5:1 on their own background in light and dark, and a part
     that loads late moves nothing around it at 375 px;
  4. name the spec files that did not run in your summary and handoff notes;
  5. report it on an issue, or in your summary when you cannot write to one:
     the error message, `echo "$PLAYWRIGHT_BROWSERS_PATH"` and
     `ls /opt/ms-playwright` (see "Checks" in `docs/contributing/web-ui.md`).
  When CI reports `web:check` red, start from the failing test's name, width
  and line in the job log, and find the element it names. Fix that cause in
  the view. Do not loosen the check or add a known-failure entry for it.
- CI measures Go statement coverage per package against
  `hack/coverage-baseline.txt` and fails when a package drops more than 0.2
  points. A test may be deleted only if its package's coverage stays the
  same. A baseline line may only rise (`make coverage-baseline` from the
  `test-coverage` job's `coverage.out`), except for a package that is deleted, or
  code that moves to a new package: then re-measure the old and the new one.
- `make gosec` is a one-off audit target, not a CI job: it flags the
  operator's intended git and engine subprocess calls. Fix what it reports,
  or justify it with `// #nosec G<nnn> -- <reason>`: every `#nosec` names a
  rule and a reason.
- New research-store migrations (`internal/research/store/migrations/`) are
  named by the UTC time they were created,
  `$(date -u +%Y%m%d%H%M%S)_name.sql`, never by the next number: parallel
  branches would pick the same number. `0001`–`0009` keep their names.
- The web UI's view types (`web/src/generated/`) are generated from Go by
  tygo (`tygo.yaml`). After changing view structs in `internal/ui` or the CRD
  types the views embed, run `make ts-types` (`make ui` does it when Go is
  installed); the drift step of the CI `check` job fails on stale files.
  Do not mirror Go views in `web/src/types.ts`, it keeps only web-only types.
- The web UI's service account is defined by hand in the chart
  (`templates/ui-rbac.yaml`): never put kubebuilder RBAC markers into
  `internal/ui`, `make manifests` would grant them to the operator.
- A merge to `main` does not release. A release is a decision: the operator
  creates a tag `YEAR.MONTH.N` and GitLab release through the API (planner,
  pilot, owner's `/agent release`, a milestone's final release, the sweep), or
  a human creates one in the UI or with `glab release create`. The tag's
  pipeline builds it (`image:*` and `chart:publish` jobs). The push mirror carries the tag to
  GitHub, where `release.yml` builds the same version for ghcr.io. See
  `docs/contributing/releasing.md`.
- Docs layout (map in `docs/README.md`): `getting-started/` install and first
  milestone; `guides/` one task per page; `reference/` commands, fields,
  labels, Desk API; `concepts/` how it works, roles, security, glossary;
  `contributing/` design and internals; `specs/` archived specs with an
  index. Chart values stay in `charts/ai-operator/README.md`.
- User pages (`getting-started/`, `guides/`, `reference/`, `concepts/`):
  "you", active voice, short sentences; open with what the page is for and
  end with `Next` links; link terms to `docs/concepts/glossary.md`;
  examples before tables; a complete example on every configuration page;
  Desk first. Stay under 400 lines and name no source files (CRD fields,
  commands, labels, Helm values and URLs are fine). Internals go in
  `contributing/`. Defaults are stated once, in `reference/`. Enforced by
  `go test ./internal/docscheck/`.
- Docs say what the code does, not what the spec planned. Before you finish a
  change to docs:
  1. For each sentence you wrote about behaviour, find the code or test that
     makes it true. Check words like "always", "never", "only" and "nothing"
     against the other branches of that code, and name the exception or drop
     the word.
  2. When you remove or rename a control, view, command, field or image,
     search all of `docs/` and the chart README for its old name, and fix or
     delete each hit outside `docs/specs/`.
  3. For a list that claims to be complete (who gets a mention, where a secret
     is stored, which rights are needed), search the code for every case.
  4. Go through an example or a sequence of steps in order: each step may use
     only what an earlier one created, and URLs and names must match.
  5. On a security page, name the worst a right allows, not only its intended
     use.
- When you add a page, update that folder's README and `docs/README.md`.
  List a new spec in `docs/specs/README.md`. Keep the chart README in sync
  when Helm values change.
- Desk UI is built from Nuxt UI components: use one whenever it fits, even
  with small compromises in look. A custom component is allowed only when
  nothing in Nuxt UI fits; it is listed with its reason in the
  [UI kit](docs/contributing/web-ui.md#ui-kit) section, and `npm test`
  (`raw-control`) fails on raw controls elsewhere; and keep the axe check
  green (`docs/contributing/accessibility.md`).
- Desk pages have one vertical scroller, the page body; no card, pane, chat or
  log scrolls on its own (`raw-scroll`). Chats and growing lists read from the
  top: text box first and not pinned, newest first, 20 entries, *Show older*
  at the bottom; logs stay oldest first
  ([Scrolling and order](docs/contributing/web-ui.md#scrolling-and-order)).
- Write and review milestone specs with the `milestone-spec` skill
  (`skills/milestone-spec/`).

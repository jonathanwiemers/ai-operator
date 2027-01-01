# Releasing

Releases are built twice: by the release jobs in
[`.gitlab-ci.yml`](../../.gitlab-ci.yml) to `registry.gitlab.com` (what the
cluster deploys) and by
[`.github/workflows/release.yml`](../../.github/workflows/release.yml) to
`ghcr.io`.

**A release is a decision, not a side effect of a merge.** A merge to `main`
runs the checks and releases nothing. The cluster follows every GitLab
release, so a release is a deploy: the operator releases ai-operator like
any other project it manages, when the planner, the pilot, an owner or the
end of a milestone decides so, and says why
([Releases](../guides/releases.md)). GitHub builds the same release again when
the tag arrives (see [GitHub releases](#github-releases)).

## Where the code lives

**The work happens in GitLab:** merge requests, review, the agents and the
day-to-day pipeline (`.gitlab-ci.yml`) run in a GitLab project, and
everything is mirrored to GitHub.

**GitHub is the public repository**
([jonathanwiemers/ai-operator](https://github.com/jonathanwiemers/ai-operator)):
issues, pull requests ([CONTRIBUTING.md](../../CONTRIBUTING.md)), releases and
security advisories. GitLab push-mirrors `main` and every tag to it. Each
release tag that arrives starts
[`release.yml`](../../.github/workflows/release.yml), which publishes that
version to `ghcr.io` and as a GitHub release.

The owner sets the mirror up by hand: in GitLab, *Settings → Repository →
Mirroring repositories*, push direction, with a fine-grained GitHub token for
this repository only with **Contents** and **Workflows** read and write
(without Workflows, GitHub refuses every push that changes
`.github/workflows/`). A push with this token starts workflows, unlike one
with `GITHUB_TOKEN`. Tick both:

* **Mirror only protected branches**, so only `main` (and the tags) are
  pushed;
* **Keep divergent refs**, so the mirror never deletes or rewrites refs that
  exist only on GitHub.

Before release tags came from GitLab, GitHub counted its own; the tags of
that time that name a different commit than GitLab's tag of the same name
stay as they are (divergent refs), and GitLab shows the mirror's last update
as failed for them. New tags are not affected.

## Versioning

Calendar versions `YEAR.MONTH.N`:

* `N` starts at `1` every month and increases with each release of that
  month: `2026.10.1`, `2026.10.2`, `2026.10.3`, then `2026.11.1`.
* Months have no leading zero (`2026.1.1`, not `2026.01.1`), so every version
  is valid SemVer, which Helm requires.
* The operator computes the next version from the project's GitLab tags when
  it creates a release. GitHub never picks a version: it builds the tag it
  gets.

## GitHub releases

`release.yml` runs when a tag `YEAR.MONTH.N` is pushed (by the mirror) and by
hand (*Actions → Release → Run workflow*, with the tag to publish). GitHub
starts no workflows when more than three tags arrive in one push, so a
missed release is published by hand:

```sh
gh workflow run release.yml -R jonathanwiemers/ai-operator -f tag=2026.11.256
```

If a GitHub release for the tag exists already, the run ends without
building, so a second run of the same tag does nothing. It runs no tests:
GitLab tags only commits of `main` whose pipeline passed. It needs no secret
beyond the built-in `GITHUB_TOKEN` (the optional Renovate trigger below has
its own). Runs never overlap (`concurrency`). A
release:

1. checks out the tag
2. builds and pushes multi-arch (amd64, arm64) images
   * `ghcr.io/jonathanwiemers/ai-operator:<version>` and `:latest`
   * `ghcr.io/jonathanwiemers/ai-operator-agent:<version>` and `:latest`
3. packages the chart with `version` = `appVersion` = `<version>` and pushes it
   to `oci://ghcr.io/jonathanwiemers/charts/ai-operator`
4. creates a GitHub release for the existing tag with the chart attached

After the agent image push, the release asks a renovate-operator webhook for a
Renovate run on projects that build their agent image `FROM`
`ghcr.io/jonathanwiemers/ai-operator-agent` (or look its tags up there), so
their base bump opens right away. It is optional and never fails the release:

| Name | Kind | Value |
|------|------|-------|
| `RENOVATE_WEBHOOK_URL` | variable | `https://<host>/webhook/v1/schedule?job=<RenovateJob>&namespace=<ns>` |
| `RENOVATE_PROJECTS` | variable | space-separated project paths, e.g. `jo.wiemers/Bloop` |
| `RENOVATE_WEBHOOK_TOKEN` | secret | the RenovateJob's `spec.webhook.authentication` token |

The chart's default image tags are its `appVersion`, so a chart version always
deploys the operator and agent images built from the same commit.

The operator binary knows its release: the Dockerfile's `ARG VERSION`
(default `dev`) is linked in as `main.version`, which the operator logs at
start and compares with the tags of `--self-project` (a companion of the
operator's own project lands once the running release contains the merge,
see [Cross-repo changes](../guides/cross-repo-changes.md#how-a-companion-lands)). GitHub passes it as a build argument; the
GitLab job writes it into its copy of the Dockerfile before the build. A
local `make docker-build` is `dev`, which never counts as a release.

## GitLab releases

A GitLab release is a tag `YEAR.MONTH.N` on `main` with a GitLab release.
Nothing in CI decides or tags: the release exists first, and the tag's
pipeline builds it.

* **The operator** creates it through the API (`POST /projects/:id/releases`,
  like for every project it manages, see [Releases](../guides/releases.md)) when
  a release decision is due: the planner's after an issue, the pilot's, an
  owner's `/agent release [reason]` on the tracking issue, a companion
  waiting for its home release, the sweep outside milestones, and the final
  release of every milestone. It tags `main`'s green head with the next
  version and writes the notes (why, the milestone, the issues and merge
  requests it contains) into the release. Then it follows the tag pipeline:
  success is released, a failed one is retried once.
* **A human** creates one in the GitLab UI (*Deploy → Releases → New
  release*, a new tag on `main`) or with the API:

  ```sh
  glab release create 2026.11.3 -R jo.wiemers/ai-operator --ref main --notes "Why this release"
  ```

  The operator sees the tag like its own (a pending decision whose commit it
  contains is *already released*). To release with a reason the operator
  records, comment `/agent release [reason]` on a milestone's tracking issue
  instead.

The release jobs in [`.gitlab-ci.yml`](../../.gitlab-ci.yml) (devops/ci
`docker-image` and `helm-chart` components) are the only jobs in the
pipeline of a tag `YEAR.MONTH.N`: the tagged commit is on `main`, and its
merge request and push pipelines ran the checks already, so the tag
pipeline does not run them again. Tag only commits of `main` whose pipeline
passed (the operator tags `main`'s green head). A push to `main` (a merge)
runs the checks only. Each job runs in a resource group of its own
(`image-root`, `image-agent`, `chart-publish`, `image-agent-web`), so two
releases never build the same artifact in parallel, and none is
interruptible: a newer pipeline cancels only interruptible jobs
(`on_new_commit: interruptible` of the devops/ci `workflow` component), so
it never cancels a release, running or queued. With the version from the
tag (`CI_COMMIT_TAG`):

1. `image:root` and `image:agent` build and push the images (amd64 only;
   the cluster has no arm64 agents; `VERSION` = the tag for the operator)
   * `registry.gitlab.com/jo.wiemers/ai-operator:<version>` and `:latest`
   * `registry.gitlab.com/jo.wiemers/ai-operator/agent:<version>` and `:latest`
2. after both, `chart:publish` packages the chart and pushes it to
   `oci://registry.gitlab.com/jo.wiemers/ai-operator/charts/ai-operator`,
   then appends [`.gitlab/release-install.md`](../../.gitlab/release-install.md)
   to the tag's GitLab release once, keeping its notes, or creates the
   release for a bare tag. The notes are untrusted text: the job only
   passes them on as JSON, never evaluates them.

The job `image:agent-web` runs after `image:agent` (`needs`), on GitLab
only, with `allow_failure: true`. It sets the build arg `AGENT_IMAGE` to
the agent image of the same version, builds it for amd64 and publishes
`registry.gitlab.com/jo.wiemers/ai-operator/agent-web:<version>` and
`:latest`. The image is the agent image plus Chromium at the Playwright
version of `web/package.json`, its libraries and fonts, and `cwebp`. The
last build step starts that Chromium on a page with text. If it does not
start, the build fails before anything is pushed, and `agent-web:latest`
stays the last image that worked.

The agent image installs an exact `claude` CLI version, the build argument
`CLAUDE_CODE_VERSION` in `Dockerfile.agent`. Renovate opens a merge request
in its own group ("claude code CLI") for each npm release. To update by
hand, change the argument. The new CLI ships with the agent image of the
next release; check it with `claude --version` in that image.

A failure of `image:agent-web` never blocks the operator image, the agent
image, the chart or the release notes. To retry it, use the job's Retry
button in the tag pipeline. That helps after a failed download. When the log
shows that Chromium does not start, fix `Dockerfile.agent-web`: the next
release builds it again.

ai-operator's own agents pull `agent-web:latest` with
`imagePullPolicy: Always`. Both are set in `jo.wiemers/infra/cluster`, in
the `spec.projects` entry `ai-operator` of the `AgentProjectSet`; without
them the pods run the plain agent image, which has no browser. Their runner
can be a release ahead of the operator until the cluster deploys the new
operator. A failed `image:agent-web` leaves them on the last image that
worked until a retry or a later release succeeds. To see which image a pod
runs, see [Checks](web-ui.md#checks).

Everything uses `CI_JOB_TOKEN`; no project CI/CD variables are needed. The
operator's token needs the Developer role or more, enough to create tags on
`main` (Maintainer if tags are protected). The chart's
default image repositories stay on ghcr.io, so a GitLab install sets
`image.repository` and `agent.image.repository` (the release notes show how).
The cluster pulls with the GitLab deploy token in `image-pull-secret`.

GitLab and GitHub build the same tag, so a version names the same commit on
both registries (apart from the older tags described in
[Where the code lives](#where-the-code-lives)).

## First release checklist

* GitHub Packages created by Actions are **private** by default. The
  `ai-operator`, `ai-operator-agent` and `charts/ai-operator` packages are
  made public once by hand (*Package settings → Change visibility*); there is
  no API for it.
* The workflow uses the built-in `GITHUB_TOKEN` (permissions `contents: write`,
  `packages: write`); no extra secrets are needed.

## Local builds

```sh
make docker-build IMG=… AGENT_IMG=…        # images
make helm-package VERSION=2026.10.1        # dist/ai-operator-2026.10.1.tgz
```

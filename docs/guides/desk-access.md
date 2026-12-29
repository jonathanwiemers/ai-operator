# Desk access: login claims and research rules

This page is for whoever sets up access to the [Desk](../concepts/glossary.md#desk):
how it reads user names and roles from your identity provider, and how you
grant the *Research* section. What a rule grants on projects is in
[Who sees what](desk.md#who-sees-what).

For example, these chart values read the roles from a `groups` claim. They let
admins do everything, developers see one project, and readers see the news
flashes:

```yaml
ui:
  oidc:
    claims:
      username: claims.preferred_username
      roles: claims.groups
  research:
    allowCreate: true
    namespace: agents                   # where one-off researches are created
  authorization:
    rules:
      - roles: [ai-operator-admin]      # every project, every grant
        transcript: true
        steer: true
        conversation: true
        chat: true
      - roles: [ai-operator-admin]      # every research, and one-offs
        research: write
      - roles: [shop-devs]              # one project, read only
        projects: ["agents/shop"]
      - roles: [news-readers]           # only the news flashes
        research: read
        researches: ["agents/news-*"]
```

## Map your provider's claims

Two chart values read your user name and roles from the login token:
`ui.oidc.claims.username` and `ui.oidc.claims.roles`. Each is a
[CEL](https://cel.dev) expression over `claims`, the token's claims plus
those only the provider's userinfo endpoint returns. `username` must give a
string. `roles` may give a list of strings, one string, or a map whose keys
are the roles. If the roles claim is missing, the user has no roles. If the
user name cannot be read, the login fails, and the Desk's log says why. The
expressions for common providers are in
[Turn on the Desk](../getting-started/turn-on-the-desk.md#other-providers).

## Research rules

With the research database the Desk also has a *Research* section. A rule
with `research` set is a research rule: `research: read` shows researches
and their results, `research: write` also lets you start one-off researches
and delete your own (with `ui.research.allowCreate`). `researches` are
`namespace/name` patterns like `projects`.

Project rules and research rules are kept apart: a research rule grants no
project and must not set `projects`, `transcript`, `steer`, `conversation`
or `chat`, and a project rule grants no research. So add a rule for each:

```yaml
ui:
  research:
    allowCreate: true
    namespace: agents                   # where one-off researches are created
  authorization:
    rules:
      - roles: [ai-operator-admin]      # every project
        transcript: true
      - roles: [ai-operator-admin]      # every research, and one-offs
        research: write
      - roles: [news-readers]           # only the news flashes
        research: read
        researches: ["agents/news-*"]
```

One-off researches are created in `ui.research.namespace` only, so the write rule must
match names there (for example `agents/*`). A user may start 10 per hour and delete only
their own. Scheduled researches are managed with `kubectl`.

## Next

- [The Desk](desk.md): what each grant shows, and what each view shows.
- [Turn on the Desk](../getting-started/turn-on-the-desk.md): the login, the
  chat writer and the rest of the setup.
- [Research](research.md): turn research on and ask for a report.

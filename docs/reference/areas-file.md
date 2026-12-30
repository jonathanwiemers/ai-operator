# Areas file

This page describes `.ai-operator/areas.yaml`, the file a project adds to
its default branch to name the [areas](../concepts/glossary.md#area) of the project a
[plan](../concepts/glossary.md#milestone) can be about. On the Desk's **New
plan** page the **Area** field lists them. General, the default, stores no
area.

## Example

```yaml
areas:
  - name: Billing
    description: Invoices, payments and the billing page.
    paths:
      - app/billing
      - app/pages/billing*.vue
  - name: Search
    description: The search box and its index.
    paths:
      - app/search
  - name: Docs
    description: The user guides and reference.
    paths:
      - docs
```

## Fields and limits

| Field | Required | Limits |
|-------|----------|--------|
| `areas` | yes | A list in display order. At most 50 areas. The file is at most 64 KiB. |
| `name` | yes | One line, 1 to 60 characters, unique without regard to case, and not `General`. |
| `description` | no | One line, at most 200 characters. |
| `paths` | no | At most 20, each at most 200 characters, relative to the repo, with no leading `/` and no `..`. |

A path is a file or a folder; a folder means everything below it. A path
may use `*`, `?` and `[…]` within one segment, as in Go's `path.Match`.
`**` is not supported.

No other keys are allowed.

## When the file breaks a rule

One broken entry does not hide the others. New plan keeps the valid areas
and shows a warning below the **Area** field:

| What is wrong | What New plan offers |
|---------------|----------------------|
| Only the description is too long | The area, with its description shortened. |
| Any other rule of an entry, such as no name, a path with a leading `/` or an unknown key | Every area but this one. |
| Two areas have the same name | The first one it can offer. |
| Too many areas | The first ones, up to the limit. |
| An unknown key next to `areas` | All areas. |
| The YAML is not valid, a key appears twice, `areas` is not a list, or the file is too large | General only. |

You can start a plan in every case.

For example, this file has a second area without a name:

```yaml
areas:
  - name: Billing
  - description: The search box and its index.
  - name: Docs
```

New plan offers Billing and Docs, and the warning says:

> Some areas in .ai-operator/areas.yaml have a problem
>
> Entry 2: name is empty. Left out.

To repair it, give the entry a name on the default branch and pick the
project again. New plan reads the file each time.

When GitLab does not show the project to your account, New plan says so. Ask
for access to the project; the file may be fine.

## What an area does

The plan keeps the area it was started with, and you cannot change it
later. The plan agent is told the area's name, description and paths. It
reads those paths first and keeps the milestone inside the area, unless
your message says otherwise. The plan page shows the area as a badge.

The plan stores a copy. Changing the file later never changes an existing
plan.

## Keeping the file current

When the checkout has this file and a milestone adds a user-visible
feature or moves the code of one, the planner adds a requirement that
updates the file. The planner never creates the file unless you ask for it.
The Desk never writes the file: only the project's merge requests change it.

Agents that can change the file are told its limits. When an
[implementing agent](../concepts/glossary.md#implementer) changes the file, the run checks
it, in a [companion repository](../concepts/glossary.md#companion-repository) too. Every broken rule
goes back to the agent, for as many fix rounds as
[`maxIterations`](agents-and-models.md) allows. If the file is still broken
then, the merge request stays a draft and its report names the entry and the
rule. A file the change does not touch is not checked.

## Next

- [Write a milestone](../guides/write-a-milestone.md)
- [Desk API](desk-api.md)

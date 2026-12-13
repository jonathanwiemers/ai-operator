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

Unknown keys are an error. Any error means the whole file is ignored: New
plan then offers General only, with a warning that names the first error.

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

## Next

- [Write a milestone](../guides/write-a-milestone.md)
- [Desk API](desk-api.md)

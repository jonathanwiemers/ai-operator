import type { HandlingItem } from './generated/views'
import { inboxRoute, type InboxRoute } from './inboxRoute.ts'

// The Inbox's section "The operator is on it": how a row of what the
// operator works on (GET /api/v1/inbox, handling) names its subject and
// where it leads. Pure: no Vue, no DOM.

// handlingSubject is "#N" for an issue's row, "Milestone" for the
// milestone's own; empty for the loose issues queue's, whose title says it.
export function handlingSubject(item: HandlingItem): string {
  if (item.issueIID) return `#${item.issueIID}`
  return item.queue ? '' : 'Milestone'
}

// handlingKey tells the rows of one load apart and is stable across loads.
export function handlingKey(item: HandlingItem): string {
  return [item.namespace, item.project, item.milestoneIID ?? 0, item.issueIID ?? 0, item.task ?? '', item.promptID ?? ''].join('/')
}

// onImplementTask: the row's prompt is a question of the issue's agent. The
// view has no prompt kind, but only such a prompt is held by the issue's
// implement task, which the operator names "<project slug>-<issue>[-<title>]"
// (internal/naming); the spec and Queue tasks hold the others.
function onImplementTask(item: HandlingItem): boolean {
  if (!item.task || !item.issueIID) return false
  const name = `${item.project.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-${item.issueIID}`
  return item.task === name || item.task.startsWith(`${name}-`)
}

// handlingRoute leads where the open Inbox item of the same problem or
// question does (inboxRoute): with a prompt to its card, where an owner
// answers it, else to the problem.
export function handlingRoute(item: HandlingItem): InboxRoute {
  const { namespace, project, milestoneIID, issueIID, queue, title, task, promptID } = item
  const base = { namespace, project, milestoneIID, issueIID, queue, title, task, key: '' }
  if (!promptID) return inboxRoute({ ...base, kind: 'problem', reason: '' })
  return inboxRoute({ ...base, kind: 'prompt', promptID, reason: onImplementTask(item) ? 'needsInput' : '' })
}

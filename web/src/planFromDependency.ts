import { verdictBadge } from './dependencies.ts'
import type { DependencyRow } from './generated/views'

// Plan a milestone from a Renovate merge request (R5 of "Plan a milestone
// from a Renovate merge request"): the New plan page's title and first
// message, filled in from the row's assessment. Pure, for node --test.

const titleMax = 255

// renovateTitle matches Renovate's usual titles: an optional conventional
// commit prefix, "update", an optional "dependency"/"module"/"package", the
// name, optional kind words ("action", "docker tag", ...) and "to <version>".
const renovateTitle =
  /^(?:[a-z]+(?:\([^)]*\))?!?:\s*)?update\s+(?:(?:dependency|module|package)\s+)?(\S+?)(?:\s+(?:action|actions|docker\s+tag|digest|image|orb|monorepo))*\s+to\s+\S+/i

// dependencyName is the dependency a Renovate title updates, e.g. "chore(deps):
// update dependency typescript to v7" → "typescript"; any other title as it is.
export function dependencyName(title: string): string {
  const t = title.trim()
  return renovateTitle.exec(t)?.[1] ?? t
}

type PrefillRow = Pick<
  DependencyRow,
  'mr' | 'title' | 'webURL' | 'state' | 'verdict' | 'reason' | 'assessedSHA' | 'answers' | 'extraBumps' | 'estimatedLines' | 'pipelineStatus'
>

// planTitle: "Plan <dependency> update (Renovate !N)", the name cut with an
// ellipsis so the title stays within 255 characters.
function planTitle(r: PrefillRow): string {
  const tail = ` update (Renovate !${r.mr})`
  let name = dependencyName(r.title || `!${r.mr}`)
  const room = titleMax - 'Plan '.length - tail.length
  if (name.length > room) name = `${name.slice(0, room - 1)}…`
  return `Plan ${name}${tail}`
}

// planPrefill is the New plan page's title and first message: Renovate's
// merge request, its assessment, extra bumps, the estimate and CI, ending
// with an empty line for the owner's own words.
export function planPrefill(r: PrefillRow): { title: string; message: string } {
  const sha = r.assessedSHA ? ` of ${r.assessedSHA.slice(0, 8)}` : ''
  const bumps = r.extraBumps?.length
    ? r.extraBumps.map((b) => `${b.name} ${b.from} → ${b.to}${b.mr ? ` (!${b.mr})` : ''}`).join(', ')
    : 'none'
  const lines = [
    `Renovate's !${r.mr}: ${r.title || '(no title)'}`,
    ...(r.webURL ? [r.webURL] : []),
    '',
    `Assessment${sha}: ${verdictBadge(r).label}`,
    `- Does it make sense? ${r.answers?.sense || '—'}`,
    `- Behaviour: ${r.answers?.behaviour || '—'}`,
    `- Feasibility: ${r.answers?.feasibility || '—'}`,
    `Extra bumps: ${bumps}`,
    `Estimated lines of a fix: ${r.estimatedLines ?? '—'}`,
    `CI: ${r.pipelineStatus || 'none'}`,
  ]
  return { title: planTitle(r), message: `${lines.join('\n')}\n\n` }
}

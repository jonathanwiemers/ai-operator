// The alert below New plan's Area field (spec areas-file-problems, R3): why
// areas are missing or changed. Names and messages come from a file anyone in
// the project can edit; the page shows them as plain text.
import type { Problem } from './generated/planarea'
import type { PlanAreasView } from './generated/views'

// AreasAlert is what the alert shows. doc: link to the areas file's reference.
export interface AreasAlert {
  title: string
  lines: string[]
  doc: boolean
}

// How many problems the alert lists before "and N more".
const maxLines = 10

const effects = { shortened: ' Shortened here.', leftOut: ' Left out.' }

// problemLine is one problem as a sentence, with what happened to the area.
export function problemLine(p: Problem): string {
  if (!p.entry) return `The file: ${p.message}.`
  const where = p.name ? `${p.name} (entry ${p.entry})` : `Entry ${p.entry}`
  return `${where}: ${p.message}.${p.effect ? effects[p.effect] : ''}`
}

// areasAlert is the alert of a loaded answer, null when there is nothing to say.
export function areasAlert(v: Pick<PlanAreasView, 'problems' | 'warning'>): AreasAlert | null {
  if (v.warning) return { title: 'The areas file could not be read', lines: [v.warning], doc: true }
  if (!v.problems.length) return null
  const lines = v.problems.slice(0, maxLines).map(problemLine)
  if (v.problems.length > maxLines) lines.push(`and ${v.problems.length - maxLines} more`)
  return { title: 'Some areas in .ai-operator/areas.yaml have a problem', lines, doc: true }
}

// areasFailed is the alert of a failed request. The reference does not help
// with a missing GitLab connection or an outage, so it has no link.
export function areasFailed(message: string): AreasAlert {
  return { title: 'The areas could not be loaded', lines: [message], doc: false }
}

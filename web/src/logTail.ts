// maxFollowLines is how many lines the followed log keeps (D496-P1): a
// phone must not grow memory without bound; Download covers more.
export const maxFollowLines = 2000

// appendLog appends chunk to text and keeps the last max lines; an
// unfinished last line counts as one.
export function appendLog(text: string, chunk: string, max = maxFollowLines): string {
  const all = text + chunk
  const lines = all.split('\n')
  const extra = lines.length - (lines.at(-1) === '' ? max + 1 : max)
  return extra > 0 ? lines.slice(extra).join('\n') : all
}

// windowStep is how many lines the log shows first and how many more
// Show earlier lines adds (R2 of "Desk: one scroll").
export const windowStep = 200

// lineWindow says which lines of a log of `lines` lines to show when the
// last `shown` are asked for: `from` is the index of the first shown line,
// `earlier` how many lines are hidden above it. `shown` is raised to step and
// capped at the total.
export function lineWindow(lines: number, shown: number, step = windowStep): { from: number; earlier: number } {
  const n = Math.max(0, Math.min(lines, Math.max(shown, step)))
  const from = Math.max(0, lines) - n
  return { from, earlier: from }
}

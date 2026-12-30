// The names of the Desk's routes (web/src/main.ts types its route records
// against RouteName, so a route whose name is missing here does not
// compile). Kept free of Vue imports so node --test can iterate it:
// crumbs.test.mjs fails for a route without breadcrumbs; crumbs.ts names
// the top-level ones, which show none.
export const routeNames = [
  'overview',
  'map',
  'inbox',
  'metrics',
  'all-plans',
  'dependencies',
  'dependency',
  'jobs',
  'lessons',
  'plan-new',
  'stream-project',
  'stream-milestone',
  'problem',
  'plans',
  'plans-list',
  'issue',
  'task',
  'researches',
  'research-new',
  'research',
  'research-runs',
  'research-run',
  'not-found',
] as const

export type RouteName = (typeof routeNames)[number]

export function isRouteName(v: unknown): v is RouteName {
  return typeof v === 'string' && (routeNames as readonly string[]).includes(v)
}

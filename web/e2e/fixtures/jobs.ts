import type { JobDetail, JobRow, JobsView } from '../../src/generated/views'
import { ago } from './clock'

// job is a row of the app art whose owner is looking, started some minutes ago.
const job = (uid: string, minutes: number, more: Partial<JobRow> = {}): JobRow => ({
  uid,
  name: `art-${uid}`,
  client: 'art',
  namespace: 'agents',
  project: 'art',
  state: 'succeeded',
  owner: true,
  title: `Postcard ${uid}`,
  link: `https://art.example.com/projects/${uid}`,
  message: 'Saved three sketches.',
  model: 'sonnet',
  costUSD: 0.21,
  maxCostUSD: 1.5,
  timeoutSeconds: 600,
  createdAt: ago(minutes),
  startedAt: ago(minutes),
  finishedAt: ago(minutes - 1.3),
  ...more,
})

// jobRows are 26 jobs of two apps, newest first: more than a page.
export const jobRows: JobRow[] = [
  job('waiting1', 1, { state: 'waiting', title: 'Birthday card for Ida', message: 'waiting for a free slot (3 of 3 in use)', costUSD: undefined, startedAt: undefined, finishedAt: undefined }),
  job('running1', 2, { state: 'running', title: 'Sketches for the garden party <b>invitation</b>', message: undefined, costUSD: undefined, finishedAt: undefined }),
  job('failed01', 60, { state: 'failed', title: 'Poster', message: 'The image could not be saved: the server answered 503 three times.', costUSD: 1.4 }),
  job('cancel01', 90, { state: 'cancelled', message: 'cancelled by the app', costUSD: undefined }),
  job('0bd3ff71-9d4e', 120, { client: 'shop', project: 'shop', owner: false, title: undefined, link: undefined, message: undefined }),
  ...Array.from({ length: 21 }, (_, i) => job(`old${String(i).padStart(2, '0')}`, 1000 + i * 60)),
]

export const jobApps: JobsView['apps'] = [
  { name: 'art', namespace: 'agents', project: 'art', slots: 3, running: 1, waiting: 1, day: { jobs: 12, costUSD: 3.71, costUnknown: 1 }, week: { jobs: 25, costUSD: 6.44, costUnknown: 1 }, failing: true },
  { name: 'shop', namespace: 'agents', project: 'shop', slots: 1, running: 0, waiting: 0, day: { jobs: 0, costUSD: 0, costUnknown: 0 }, week: { jobs: 1, costUSD: 0.21, costUnknown: 0 }, failing: false },
]

// jobDetail is GET /jobs/{uid}: the instructions of a job younger than a day.
export function jobDetail(row: JobRow): JobDetail {
  const ended = !!row.finishedAt
  return {
    ...row,
    engine: 'claude',
    turns: ended ? 14 : 0,
    tools: ended ? [{ name: 'mcp__art__get_page', calls: 9 }, { name: 'mcp__art__save_image', calls: 3 }] : [],
    webSearch: false,
    mcpHost: 'art.example.com',
    callback: ended ? (row.state === 'failed' ? 'failed' : 'delivered') : undefined,
    callbackError: row.owner && row.state === 'failed' ? 'HTTP 502' : undefined,
    prompt: row.owner && !row.uid.startsWith('old') ? 'Draw three sketches.\nKeep the <b>colours</b> warm.' : undefined,
  }
}

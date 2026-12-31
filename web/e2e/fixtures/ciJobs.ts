import type { CIJob } from '../../src/generated/api'
import type { MapPipelineJobs } from '../../src/generated/views'
import { ago } from './clock'

const names = ['lint', 'test', 'build', 'e2e', 'audit', 'docs', 'types', 'unit', 'image', 'chart', 'scan', 'deploy']
const order = ['Failed', 'Running', 'Waiting', 'MayFail', 'Passed', 'NotRun'] as const
type States = Partial<Record<(typeof order)[number], number>>

// pipelineJobs is a pipeline with so many jobs in each state, as the server sends
// it: at most 30 of them in the order of the list. ids are
// theirs in that order, when it is not 1, 2, 3.
export function pipelineJobs(states: States, { id = 7001, project, ids }: { id?: number; project?: string; ids?: number[] } = {}): MapPipelineJobs {
  let n = 0
  const items = order.flatMap((state) =>
    Array.from({ length: states[state] ?? 0 }, (): CIJob => {
      n++
      const job = ids?.[n - 1] ?? n
      const began = state !== 'Waiting' && state !== 'NotRun'
      return { id: job, name: names[job - 1] ?? `test-${job}`, stage: 'test', state, ...(began && { startedAt: ago(6) }), ...(began && state !== 'Running' && { finishedAt: ago(3) }) }
    }),
  )
  const count = (s: (typeof order)[number]) => states[s] ?? 0
  return {
    project,
    url: `https://gitlab.example.com/team-a/${project?.split('/').at(-1) ?? 'shop'}/-/pipelines/${id}`,
    jobs: { pipelineID: id, failed: count('Failed'), running: count('Running'), waiting: count('Waiting'), mayFail: count('MayFail'), passed: count('Passed'), notRun: count('NotRun'), items: items.slice(0, 30) },
  }
}

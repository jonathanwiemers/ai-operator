// Tests of src/planFromDependency.ts (Plan a milestone's prefill): npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { dependencyName, planPrefill } from '../src/planFromDependency.ts'

test('dependencyName: Renovate titles, and the whole title otherwise', () => {
  assert.equal(dependencyName('chore(deps): update dependency typescript to v7'), 'typescript')
  assert.equal(dependencyName('Update actions/checkout action to v7'), 'actions/checkout')
  assert.equal(dependencyName('chore(deps): update node docker tag to v26'), 'node')
  assert.equal(dependencyName('fix(deps)!: update module github.com/a/b to v2 (major)'), 'github.com/a/b')
  assert.equal(dependencyName('Update dependency @types/node to v24.1.0'), '@types/node')
  assert.equal(dependencyName('Update typescript-eslint monorepo to v9'), 'typescript-eslint')
  assert.equal(dependencyName('  Lock file maintenance '), 'Lock file maintenance')
})

test('planPrefill: title and the full message of a Risky row, ending with an empty line', () => {
  const p = planPrefill({
    mr: 750,
    title: 'chore(deps): update dependency typescript to v7',
    webURL: 'https://gitlab.example.com/a/shop/-/merge_requests/750',
    state: 'assessed',
    verdict: 'risky',
    assessedSHA: '0123456789abcdef',
    answers: { sense: 'Yes, v6 ends support.', behaviour: 'No: stricter checks.', feasibility: 'Needs @types/node 24.' },
    extraBumps: [
      { name: '@types/node', from: '22.0.0', to: '24.0.0', mr: 749 },
      { name: 'tslib', from: '2.6.0', to: '2.8.0' },
    ],
    estimatedLines: 420,
    pipelineStatus: 'failed',
  })
  assert.equal(p.title, 'Plan typescript update (Renovate !750)')
  assert.equal(
    p.message,
    [
      "Renovate's !750: chore(deps): update dependency typescript to v7",
      'https://gitlab.example.com/a/shop/-/merge_requests/750',
      '',
      'Assessment of 01234567: Risky',
      '- Does it make sense? Yes, v6 ends support.',
      '- Behaviour: No: stricter checks.',
      '- Feasibility: Needs @types/node 24.',
      'Extra bumps: @types/node 22.0.0 → 24.0.0 (!749), tslib 2.6.0 → 2.8.0',
      'Estimated lines of a fix: 420',
      'CI: failed',
      '',
      '',
    ].join('\n'),
  )
})

test('planPrefill: no bumps, no CI, and the title capped at 255 characters', () => {
  const p = planPrefill({ mr: 9, title: 'x'.repeat(400), state: 'assessed', verdict: 'harmless' })
  assert.equal(p.title.length, 255)
  assert.ok(p.title.endsWith('… update (Renovate !9)'))
  assert.match(p.message, /\nExtra bumps: none\n/)
  assert.match(p.message, /\nCI: none\n\n$/)
  assert.match(p.message, /\nAssessment: Harmless\n/)
})

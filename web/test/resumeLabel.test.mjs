// Tests of src/resumeLabel.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { resumeAriaLabel, resumeLabel, resumeRefusal } from '../src/resumeLabel.ts'

test("resumeLabel: a ciRed hold's Resume names the remedy it starts", () => {
  assert.equal(resumeLabel('retryJobs'), 'Retry failed jobs')
  assert.equal(resumeLabel('rebase'), 'Rebase')
  assert.equal(resumeLabel(''), 'Resume')
  assert.equal(resumeLabel(undefined), 'Resume')
  assert.equal(resumeLabel('constructor'), 'Resume')
  assert.equal(resumeAriaLabel('retryJobs', 912), 'Retry failed jobs of #912')
  assert.equal(resumeAriaLabel('rebase', 912), 'Rebase #912')
  assert.equal(resumeAriaLabel(undefined, 912), 'Resume #912')
})

test('resumeRefusal: the hold reason, else the pause reason without a hold', () => {
  assert.equal(resumeRefusal({ resumeRefused: ' no new push ' }, { resumeRefused: 'pause' }), 'no new push')
  assert.equal(resumeRefusal({}, { resumeRefused: 'pause' }), '')
  assert.equal(resumeRefusal(undefined, { resumeRefused: 'pause' }), 'pause')
  assert.equal(resumeRefusal(undefined, undefined), '')
})

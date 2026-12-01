// Tests of src/deskVersion.ts: npm test (node --test).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { loadedVersion, versionOffer } from '../src/deskVersion.ts'

test('versionOffer', () => {
  assert.equal(versionOffer('2026.11.3', '2026.11.3', null), null, 'equal')
  assert.equal(versionOffer('2026.11.3', '2026.11.4', null), '2026.11.4', 'different')
  assert.equal(versionOffer('2026.11.5', '2026.11.4', null), '2026.11.4', 'older server')
  assert.equal(versionOffer('', '2026.11.4', null), null, 'no loaded version')
  assert.equal(versionOffer('2026.11.3', '', null), null, 'empty about')
  assert.equal(versionOffer('2026.11.3', null, null), null, 'no about')
  assert.equal(versionOffer('dev', 'dev', null), null, 'dev vs dev')
  assert.equal(versionOffer('2026.11.3', '2026.11.4', '2026.11.4'), null, 'dismissed')
  assert.equal(versionOffer('2026.11.3', '2026.11.5', '2026.11.4'), '2026.11.5', 'yet another version')
})

test('loadedVersion reads the meta', () => {
  const doc = (c) => ({ querySelector: () => (c === undefined ? null : { getAttribute: () => c }) })
  assert.equal(loadedVersion(doc('2026.11.3')), '2026.11.3')
  assert.equal(loadedVersion(doc('')), '')
  assert.equal(loadedVersion(doc(undefined)), '')
})

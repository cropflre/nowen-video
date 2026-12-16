import assert from 'node:assert/strict'
import { test } from 'node:test'
import { build } from 'esbuild'

const bundle = await build({
  entryPoints: [new URL('../src/utils/playerPreferences.ts', import.meta.url).pathname],
  bundle: true, platform: 'node', format: 'esm', write: false,
})
const { chooseSubtitle, defaultBindings, downloadLanguages, parsePlayerPreferences, playerAction, playerDefaults } =
  await import(`data:text/javascript;base64,${Buffer.from(bundle.outputFiles[0].contents).toString('base64')}`)

test('device preferences never enable downloads from malformed values', () => {
  assert.deepEqual(parsePlayerPreferences('garbage'), playerDefaults)
  assert.deepEqual(parsePlayerPreferences(JSON.stringify({
    autoDownload: 'true', webVolume: -1, mpvVolume: 130, seekStep: 0, bindings: { ...defaultBindings, mute: 'f' },
  })), playerDefaults)
  assert.equal(parsePlayerPreferences('{"webVolume":0}').webVolume, 0)
})

test('remapping replaces defaults without taking over system shortcuts', () => {
  const bindings = { ...defaultBindings, forward: 'x' }
  assert.equal(playerAction({ key: 'ArrowRight' }, bindings), undefined)
  assert.equal(playerAction({ key: 'X' }, bindings), 'forward')
  assert.equal(playerAction({ key: 'x', metaKey: true }, bindings), undefined)
  assert.equal(playerAction({ key: 'f', ctrlKey: true }, bindings), undefined)
})

test('automatic search respects language order and skips weak or unrelated matches', () => {
  const matches = [
    { id: '1', source: 'subtitlecat', language: 'zh-CN', match_score: 60 },
    { id: '2', source: 'subtitlecat', language: 'zh-TW', match_score: 45 },
    { id: '3', source: 'subtitlecat', language: 'zh-TW', match_type: 'episode', match_score: 50 },
    { id: '4', source: 'opensubtitles', language: 'zh-TW', match_score: 99 },
    { id: '5', source: 'subtitlecat', language: 'en', match_score: 20 },
  ]
  assert.equal(chooseSubtitle(matches, downloadLanguages('auto', true)).id, '2')
  assert.equal(chooseSubtitle(matches, downloadLanguages('zh', false)).id, '1')
  assert.equal(chooseSubtitle([matches[0]], downloadLanguages('zh', true)).id, '1')
  for (const lang of ['en', 'ja', 'off']) assert.equal(chooseSubtitle(matches, downloadLanguages(lang, false)), undefined)
})

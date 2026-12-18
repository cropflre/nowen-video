import assert from 'node:assert/strict'
import { test } from 'node:test'
import { build } from 'esbuild'

const bundle = await build({
  entryPoints: [new URL('../src/utils/playerPreferences.ts', import.meta.url).pathname],
  bundle: true, platform: 'node', format: 'esm', write: false,
})
const { chooseSubtitle, defaultBindings, downloadLanguages, parsePlayerPreferences, playerAction, playerDefaults, resolvePlayer } =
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
    { id: '1', source: 'subtitlecat', language: 'zh-CN', match_score: 60, auto_eligible: true },
    { id: '2', source: 'subtitlecat', language: 'zh-TW', match_score: 45, auto_eligible: true },
    { id: '3', source: 'subtitlecat', language: 'zh-TW', match_type: 'episode', match_score: 50 },
    { id: '4', source: 'opensubtitles', language: 'zh-TW', match_score: 99 },
    { id: '5', source: 'subtitlecat', language: 'en', match_score: 20 },
  ]
  assert.equal(chooseSubtitle(matches, downloadLanguages('auto', true)).id, '2')
  assert.equal(chooseSubtitle(matches, downloadLanguages('zh', false)).id, '1')
  assert.equal(chooseSubtitle([matches[0]], downloadLanguages('zh', true)).id, '1')
  assert.equal(chooseSubtitle([{ id: 'title-only', source: 'subtitlecat', language: 'zh-CN', match_score: 100 }], ['zh-CN']), undefined)
  for (const lang of ['en', 'ja', 'off']) assert.equal(chooseSubtitle(matches, downloadLanguages(lang, false)), undefined)
})

test('system playback is opt-in and keeps legacy defaults and child restrictions', () => {
  assert.equal(resolvePlayer(playerDefaults.defaultPlayer, false, true), 'web')
  assert.equal(resolvePlayer(playerDefaults.defaultPlayer, true, true), 'mpv')
  assert.equal(parsePlayerPreferences('{"preferWeb":true}').defaultPlayer, 'web')
  assert.equal(parsePlayerPreferences('{"preferWeb":false}').defaultPlayer, 'mpv')
  assert.equal(parsePlayerPreferences('{"helperCode":"invalid"}').helperCode, '')
  const prefs = parsePlayerPreferences('{"defaultPlayer":"system","helperCode":"ABCDEFGHIJKLMNOP"}')
  assert.equal(prefs.helperCode, 'ABCDEFGHIJKLMNOP')
  for (const desktop of [true, false]) {
    assert.equal(resolvePlayer(prefs.defaultPlayer, desktop, true), 'system')
    assert.equal(resolvePlayer(prefs.defaultPlayer, desktop, false), 'web')
  }
})

test('browser app links preserve exactly the single-media ticket, with platform-specific schemes', async () => {
  const result = await build({
    entryPoints: [new URL('../src/utils/browserPlayer.ts', import.meta.url).pathname],
    bundle: true, platform: 'node', format: 'esm', write: false,
  })
  const { browserPlayerHref, browserPlayers } =
    await import(`data:text/javascript;base64,${Buffer.from(result.outputFiles[0].contents).toString('base64')}`)
  const stream = 'https://video.example.org:8443/api/stream/movie-1/player-helper/video?ticket=ABCDEFGHIJKLMNOPQRSTUVWXYZ'
  const mac = browserPlayers('Macintosh', 0)
  assert.deepEqual(mac, ['iina', 'infuse', 'mpv', 'vlc'])
  assert.deepEqual(browserPlayers('Macintosh', 5), ['infuse', 'iosVlc'])
  assert.deepEqual(browserPlayers('Linux Android', 1), ['android'])
  assert(browserPlayers('Windows NT', 0).includes('potplayer'))
  for (const id of ['iina', 'infuse', 'iosVlc']) {
    assert.equal(new URL(browserPlayerHref(id, stream)).searchParams.get('url'), stream)
  }
  for (const id of ['mpv', 'vlc', 'potplayer']) assert.equal(browserPlayerHref(id, stream), id + '://' + stream)
  for (const bad of [stream + '&token=secret', stream.replace('https:', 'file:'), stream + '#Intent;end']) {
    assert.throws(() => browserPlayerHref('mpv', bad))
  }
  assert.equal(parsePlayerPreferences('{"browserPlayer":"javascript"}').browserPlayer, 'auto')
})

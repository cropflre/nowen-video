import assert from 'node:assert/strict'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { pathToFileURL } from 'node:url'
import { test } from 'node:test'
import { build } from 'esbuild'

const temp = await mkdtemp(path.join(tmpdir(), 'nowen-detail-title-'))
const outfile = path.join(temp, 'title.mjs')
let getMediaDetailTitles, getCollectionTitle, getCollectionOriginLabel
try {
  await build({
    entryPoints: [new URL('../src/utils/mediaDetailTitle.ts', import.meta.url).pathname],
    format: 'esm',
    outfile,
  })
  ;({ getMediaDetailTitles, getCollectionTitle, getCollectionOriginLabel } = await import(pathToFileURL(outfile).href))
} finally {
  await rm(temp, { recursive: true, force: true })
}

const movie = (title, orig_title = '') => ({ title, orig_title, media_type: 'movie' })
test('Chinese UI prefers the existing Chinese alias and keeps the stored original as subtitle', () => {
  const aliases = '月光下的小马 / 月の下のポニー／A Pony Under the Moon'
  assert.deepEqual(getMediaDetailTitles(movie('月の下のポニー', aliases), 'zh-CN'),
    { title: '月光下的小马', originalTitle: '月の下のポニー' })
  assert.equal(getMediaDetailTitles(movie('月の下のポニー', '月の下のポニー｜月光下的小马'), 'zh-CN').title, '月光下的小马')
})

test('already localized title stays first; duplicate subtitle is omitted', () => {
  assert.deepEqual(getMediaDetailTitles(movie('月光下的小马', '月光下的小马'), 'zh-CN'),
    { title: '月光下的小马', originalTitle: '' })
  assert.equal(getMediaDetailTitles(movie('月光下的小马', '另一个片名'), 'zh-CN').title, '月光下的小马')
})

test('absent translation never promotes Japanese-only aliases, synopsis, or tagline', () => {
  assert.deepEqual(getMediaDetailTitles({
    ...movie('月の下のポニー', '月の下のポニー / 月とポニー / Moon Pony'),
    overview: '关于一匹小马的故事', outline: '电影剧情', tagline: '一部剧情片',
  }, 'zh-CN'), {
    title: '月の下のポニー',
    originalTitle: '月の下のポニー / 月とポニー / Moon Pony',
  })
  assert.equal(getMediaDetailTitles(movie('The Night', 'ﾅｲﾄ 夜 / The Night'), 'zh-CN').title, 'The Night')
})

test('episodes and other UI languages keep the existing display', () => {
  const media = movie('月の下のポニー', '月光下的小马')
  assert.equal(getMediaDetailTitles(media, 'ja-JP').title, media.title)
  assert.equal(getMediaDetailTitles(media, 'en-US').title, media.title)
  assert.equal(getMediaDetailTitles({ ...media, media_type: 'episode' }, 'zh-CN').title, media.title)
})

test('Chinese collection display supports an alias, bilingual names, and original fallback', () => {
  assert.equal(getCollectionTitle({ name: 'Moon Pony', name_zh: '月光小马' }, 'zh-CN'), '月光小马')
  assert.equal(getCollectionTitle({ name: 'Moon Pony', name_zh: '月光小马' }, 'ja-JP'), 'Moon Pony')
  assert.equal(getCollectionTitle({ name: 'Moon Pony ｜ 月光小马' }, 'zh-CN'), '月光小马')
  assert.equal(getCollectionTitle({ name: 'Moon Pony', overview: '关于月光小马的故事' }, 'zh-CN'), 'Moon Pony')
})

test('existing automatic collections do not display a legacy origin badge', () => {
  assert.equal(getCollectionOriginLabel({ auto_matched: true }), '')
  assert.equal(getCollectionOriginLabel({ auto_matched: true, source: '' }), '')
  assert.equal(getCollectionOriginLabel({ auto_matched: false, source: 'manual' }), '手动创建')
  assert.ok(getCollectionOriginLabel({ auto_matched: true, source: 'bangumi' }))
})

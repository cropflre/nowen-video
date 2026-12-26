import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import path from 'node:path'
import ts from 'typescript'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const enginePath = path.resolve(__dirname, '../src/utils/danmakuEngine.ts')
const source = readFileSync(enginePath, 'utf8')
const transpiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 },
}).outputText
const mod = await import(`data:text/javascript;base64,${Buffer.from(transpiled).toString('base64')}`)

test('prepareDanmakuTimeline assigns non-overlapping scroll lanes and shifts only external sources', () => {
  const comments = [
    { id: 'e1', media_id: 'm1', source: 'dandanplay', source_id: '1', author: '', content: '第一条外部滚动弹幕', rating: 0, likes: 0, position: 10, color: '#ffffff', mode: 'scroll', imported_at: '', created_at: '' },
    { id: 'e2', media_id: 'm1', source: 'dandanplay', source_id: '2', author: '', content: '第二条同时刻滚动弹幕', rating: 0, likes: 0, position: 10.2, color: '#ffffff', mode: 'scroll', imported_at: '', created_at: '' },
    { id: 'l1', media_id: 'm1', source: 'local', source_id: '3', author: 'me', content: '站内实时弹幕', rating: 0, likes: 0, position: 10, color: '#ffd166', mode: 'top', imported_at: '', created_at: '' },
  ]

  const prepared = mod.prepareDanmakuTimeline(comments, 5, 6, 4)
  const localItem = prepared.find((p) => p.item.id === 'l1')
  const ext1 = prepared.find((p) => p.item.id === 'e1')
  const ext2 = prepared.find((p) => p.item.id === 'e2')

  assert.equal(localItem.effectivePos, 10, 'local danmaku must not shift by external deltaOffset')
  assert.equal(ext1.effectivePos, 15, 'external danmaku must shift by +5s')
  assert.equal(ext2.effectivePos, 15.2)
  assert.notEqual(ext1.lane, ext2.lane, 'simultaneous scroll items should get distinct lanes')
})

test('queryActiveDanmaku uses binary search window and respects mode durations and maxVisible', () => {
  const comments = Array.from({ length: 1000 }, (_, i) => ({
    id: `c-${i}`,
    media_id: 'm1',
    source: 'dandanplay',
    source_id: String(i),
    author: '',
    content: `弹幕 ${i}`,
    rating: 0,
    likes: 0,
    position: i * 0.5,
    color: '#ffffff',
    mode: i % 10 === 0 ? 'top' : 'scroll',
    imported_at: '',
    created_at: '',
  }))

  const prepared = mod.prepareDanmakuTimeline(comments, 0, 8, 4)
  const active = mod.queryActiveDanmaku(prepared, 250, 12)
  assert.equal(active.length, 12)
  for (const entry of active) {
    assert.ok(entry.elapsed >= 0 && entry.elapsed < entry.duration)
  }
})

test('isLowQualityDanmaku filters legacy noise fragments while keeping normal comments', () => {
  assert.equal(mod.isLowQualityDanmaku('+58'), true)
  assert.equal(mod.isLowQualityDanmaku('6u (..卜...../←'), true)
  assert.equal(mod.isLowQualityDanmaku('你)是。'), true)
  assert.equal(mod.isLowQualityDanmaku('星爷牛逼'), false)
  assert.equal(mod.isLowQualityDanmaku('没有一帧是多余的'), false)
  assert.equal(mod.isLowQualityDanmaku('666'), false)
  assert.equal(mod.formatDanmakuAuthor('2be67bab'), '')
  assert.equal(mod.formatDanmakuAuthor('阿星'), '阿星')
})

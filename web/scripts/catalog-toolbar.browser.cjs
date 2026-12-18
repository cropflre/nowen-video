const assert = require('node:assert/strict')
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright')

const base = process.env.LIBRARIES_BASE_URL || 'http://127.0.0.1:28888'
const library = { id: 'catalog', name: '测试片库', type: 'movie', content_mode: 'jav', media_count: 1 }
const profile = { id: 'editor', username: 'editor', role: 'admin', child_mode: false }
const actor = {
  person_id: 'person-1', name: '测试演员', chinese_name: '', roman_name: '', aliases: [],
  has_avatar: false, work_count: 1, height_cm: 0, cup: 'C', is_favorite: true,
}
const caps = { schema_version: 2, profile: 'nowen-video', capabilities: {
  adult_scraper: { available: true, enabled: true, configured: true },
} }

async function testViewport(browser, width) {
  const context = await browser.newContext({ locale: 'zh-CN', viewport: { width, height: 840 }, reducedMotion: 'reduce' })
  try {
    await context.addInitScript(profile => {
      localStorage.setItem('nowen-auth', JSON.stringify({ state: { token: 'fixture', isAuthenticated: true, user: profile }, version: 0 }))
      localStorage.setItem('nowen-i18n', JSON.stringify({ state: { locale: 'zh-CN' }, version: 0 }))
    }, profile)
    await context.route('**/api/**', async route => {
      const u = new URL(route.request().url())
      if (u.pathname === '/api/ws') return route.abort()
      if (route.request().method() !== 'GET') return route.fulfill({ status: 403, json: { error: 'read-only fixture' } })
      const responses = {
        '/api/auth/status': { data: { initialized: true } },
        '/api/capabilities': { data: caps },
        '/api/health': { data: { ...caps, status: 'ok', version: '1.3.8' } },
        '/api/users/me': { data: profile },
        '/api/users/me/device-status': { data: { current_id: 'fixture' } },
        '/api/libraries': { data: [library] },
        '/api/media/mixed': { data: [], total: 0 },
        '/api/collections': { data: [], total: 0 },
        '/api/jav/translate/prefs': { data: { series_auto: false, title_auto: false } },
        '/api/jav/idols': { data: [actor], total: 1, cup_counts: { C: 1 } },
        '/api/jav/studios': { data: [], total: 0 },
        '/api/jav/series': { data: [], total: 0 },
        '/api/jav/works': { data: [], total: 0, page: 1, size: 24 },
        '/api/jav/facets': { data: { years: [{ value: '2025', count: 1 }] } },
      }
      return route.fulfill({ json: responses[u.pathname] || { data: [] } })
    })
    const page = await context.newPage()
    const bar = page.locator('.nv-library-toolbar')
    const tabs = page.getByRole('group', { name: '媒体库内容类型' })
    await page.goto(base + '/library/catalog?tab=collections')
    await bar.getByRole('searchbox', { name: '搜索合集名称' }).waitFor()
    const measure = () => bar.evaluate(el => {
      const tabs = document.querySelector('.nv-library-type-tabs').getBoundingClientRect()
      const box = el.getBoundingClientRect()
      return [Math.round(box.left - tabs.left), Math.round(box.top - tabs.bottom), Math.round(box.width), getComputedStyle(el).backgroundColor]
    })
    const standard = await measure()
    const waitForAPI = (path, key, value, action) => Promise.all([
      page.waitForResponse(res => {
        const url = new URL(res.url())
        return url.pathname === path && url.searchParams.get(key) === value
      }),
      action(),
    ])
    await tabs.getByRole('button', { name: '演员', exact: true }).click()
    await bar.getByRole('searchbox').waitFor()
    assert.deepEqual(await measure(), standard, 'actor toolbar anchors should match collections')
    assert.equal(await page.getByRole('group', { name: '目录筛选' }).count(), 0)
    await page.getByRole('button', { name: '补全档案', exact: true }).waitFor()
    assert.equal(await bar.getByRole('button', { name: '补全档案', exact: true }).count(), 0)
    await bar.getByRole('button', { name: '筛选', exact: true }).click()
    const filters = page.getByRole('group', { name: '目录筛选' })
    await waitForAPI('/api/jav/idols', 'cup', 'C', () => filters.getByRole('button', { name: /C Cup/ }).click())
    await waitForAPI('/api/jav/idols', 'favorite_only', 'true', () => filters.getByRole('button', { name: '仅看收藏' }).click())
    await waitForAPI('/api/jav/idols', 'sort', 'name_asc', () => bar.getByRole('combobox', { name: '演员排序' }).selectOption('name_asc'))
    await bar.getByRole('button', { name: '列表视图' }).click()
    assert.equal(await bar.getByRole('button', { name: '列表视图' }).getAttribute('aria-pressed'), 'true')
    await bar.getByRole('button', { name: '海报墙视图' }).click()
    assert.equal(await bar.getByRole('button', { name: '海报墙视图' }).getAttribute('aria-pressed'), 'true')

    for (const [name, path] of [['片商', '/api/jav/studios'], ['系列', '/api/jav/series']]) {
      await tabs.getByRole('button', { name, exact: true }).click()
      await bar.getByRole('searchbox', { name: new RegExp('搜' + name) }).waitFor()
      assert.deepEqual(await measure(), standard, name + ' toolbar anchors should match collections')
      await bar.getByRole('button', { name: '筛选', exact: true }).click()
      await waitForAPI(path, 'favorite_only', 'true', () => filters.getByRole('button', { name: '仅看收藏' }).click())
    }
    await tabs.getByRole('button', { name: '作品', exact: true }).click()
    const workSearch = bar.getByRole('searchbox', { name: /搜番号/ })
    await workSearch.waitFor()
    assert.deepEqual(await measure(), standard, 'works toolbar anchors should match collections')
    await waitForAPI('/api/jav/works', 'q', '测试词', () => workSearch.fill('测试词'))
    await bar.getByRole('button', { name: '筛选', exact: true }).click()
    const workFilters = page.getByRole('group', { name: '作品筛选' })
    await workFilters.getByRole('button', { name: '标签', exact: true }).waitFor()
    await workFilters.getByRole('button', { name: '番号前缀', exact: true }).waitFor()
    await workFilters.getByRole('button', { name: '横版大封面', exact: true }).waitFor()
    await waitForAPI('/api/jav/works', 'has_chn_sub', 'true', () => workFilters.getByRole('button', { name: '中文字幕', exact: true }).click())
    await tabs.getByRole('button', { name: '系列合集', exact: true }).click()
    await bar.getByRole('searchbox', { name: '搜索合集名称' }).waitFor()
    assert.deepEqual(await measure(), standard)
    console.log(`PASS: ${width}px, catalog tools match the collection toolbar without losing search, sort, favorites, filters or view switching.`)
  } finally {
    await context.close()
  }
}

;(async () => {
  const browser = await chromium.launch({ ...(process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : {}), headless: true })
  try {
    await testViewport(browser, 1280)
    await testViewport(browser, 390)
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })

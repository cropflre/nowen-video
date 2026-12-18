const assert = require('node:assert/strict')
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright')

const base = process.env.LIBRARIES_BASE_URL || 'http://127.0.0.1:28888'
const libraries = ['电影甲库', '电影乙库', '剧集丙库', '纪录丁库'].map((name, index) => ({
  id: ['a', 'b', 'c', 'd'][index], name, type: index === 2 ? 'tvshow' : 'movie', media_count: 2,
}))
const items = libraries.flatMap((library, index) => [
  { type: 'movie', media: { id: 'movie-' + library.id, library_id: library.id, title: '样例影片' + library.id, media_type: 'movie', genres: '', poster_path: '', created_at: '2026-01-0' + (index + 1) } },
  { type: 'series', series: { id: 'show-' + library.id, library_id: library.id, title: '同名剧集', season_count: 1, episode_count: 1, genres: '', poster_path: '', created_at: '2025-01-01' } },
])
const collectionFixture = (id, library_id, name, media_count, name_zh = '') => ({
  id, library_id, name, name_zh, media_count, file_count: media_count, year_range: '', poster_path: '', overview: '', source: 'manual',
})
const sharedGenres = ['动画', '冒险', '喜剧', '奇幻', '家庭']
const collectionRows = [
  collectionFixture('same', 'a', 'Same Set', 2, '同名合集'),
  collectionFixture('same', 'b', 'Same Set', 3, '同名合集'),
  ...Array.from({ length: 31 }, (_, i) => collectionFixture('set-' + (i + 1), 'b', '样例系列 ' + (i + 1), 2)),
]
const re = /片库 · 电影乙库/
const routePath = (page) => new URL(page.url()).pathname

async function checkTabSurface(group, mobile = false) {
  await group.page().mouse.move(0, 0)
  const state = await group.evaluate(el => {
    const style = getComputedStyle(el)
    const active = el.querySelector('button[aria-pressed="true"]')
    const inactive = el.querySelector('button[aria-pressed="false"]')
    const selected = getComputedStyle(active)
    const unselected = getComputedStyle(inactive)
    return {
      background: style.backgroundColor, image: style.backgroundImage, shadow: style.boxShadow,
      topBorder: style.borderTopWidth, activeFill: selected.background, inactiveFill: unselected.background,
      buttonHeight: active.getBoundingClientRect().height, fits: el.scrollWidth <= el.clientWidth,
      firstOffset: el.firstElementChild.getBoundingClientRect().left - el.getBoundingClientRect().left,
    }
  })
  assert.equal(state.background, 'rgba(0, 0, 0, 0)', 'The full tab row must be transparent')
  assert.equal(state.image, 'none')
  assert.equal(state.shadow, 'none')
  assert.equal(state.topBorder, '0px')
  assert.notEqual(state.activeFill, state.inactiveFill, 'Only the active tab keeps its selected surface')
  assert.ok(state.buttonHeight >= (mobile ? 44 : 32) && state.fits)
  assert.equal(state.firstOffset, 0, 'The left edge must align with the content')
  return { buttonHeight: state.buttonHeight, selectedFill: state.activeFill, unselectedFill: state.inactiveFill }
}

async function setup(browser, { id = 'viewer', allowed = ['a', 'b', 'c', 'd'], width = 1280, visits = [], child = false, large = false, mixedLibraries = false } = {}) {
  const context = await browser.newContext({ locale: 'zh-CN', viewport: { width, height: 830 }, reducedMotion: 'reduce' })
  await context.addInitScript(({ id, visits, child }) => {
    localStorage.setItem('nowen-auth', JSON.stringify({ state: { token: 'fixture', isAuthenticated: true, user: { id, username: id, role: 'user', child_mode: child } }, version: 0 }))
    localStorage.setItem('nowen-i18n', JSON.stringify({ state: { locale: 'zh-CN' }, version: 0 }))
    const key = 'nowen-recent-libraries:' + id
    if (!localStorage.getItem(key)) localStorage.setItem(key, JSON.stringify(visits))
  }, { id, visits, child })
  const requests = []
  await context.route('**/api/**', async (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname, scope = url.searchParams.get('library_id')
    requests.push({ path, scope, q: url.searchParams.get('q'), size: url.searchParams.get('size'), catalog: url.searchParams.get('catalog') })
    if (path === '/api/ws') return route.abort()
    let body = { data: [] }
    if (path === '/api/auth/status') body = { data: { initialized: true } }
    if (path === '/api/capabilities') body = { data: { schema_version: 1, profile: 'lite', capabilities: {} } }
    if (path === '/api/health') body = { status: 'ok', version: '1.3.8' }
    if (path === '/api/users/me') body = { data: { id, username: id, role: 'user', child_mode: child } }
    if (path === '/api/users/me/device-status') body = { data: { current_id: 'current' } }
    if (path === '/api/libraries') body = { data: libraries.filter(x => allowed.includes(x.id)).map(x => ({
      ...x, ...(mixedLibraries && x.id === 'd' ? { content_mode: 'jav' } : {}),
    })) }
    if (path === '/api/media/recent/mixed') body = { data: items.filter(x => x.media?.library_id === 'a') }
    if (path === '/api/collections') {
      if (url.searchParams.get('scope') === 'library' && !child) {
        const keyword = (url.searchParams.get('keyword') || '').toLowerCase()
        const page = Number(url.searchParams.get('page') || 1)
        const size = Number(url.searchParams.get('size') || 24)
        const decade = Number(url.searchParams.get('decade') || 0)
        const minimum = Number(url.searchParams.get('min_count') || 0)
        const rows = collectionRows.filter(row => allowed.includes(row.library_id) && (!scope || scope === row.library_id)
          && [row.name, row.name_zh].some(name => name.toLowerCase().includes(keyword))
          && (!decade || decade === (row.id === 'same' ? 2000 : 2020))
          && row.media_count >= minimum)
        body = { data: rows.slice((page - 1) * size, page * size).map(row => ({
          ...row,
          ...(url.searchParams.get('include_genres') === '1' && row.id === 'same'
            ? { genres: row.library_id === 'a' ? sharedGenres : ['悬疑'] } : {}),
        })), total: rows.length }
      } else body = { data: [], total: 0 }
    }
    if (path.startsWith('/api/collections/')) {
      const row = collectionRows.find(item => path.endsWith('/' + item.id) && item.library_id === scope && allowed.includes(item.library_id))
      if (!row || child) return route.fulfill({ status: 404, json: { error: 'not found' } })
      body = { data: { collection: row, media: [] } }
    }
    if (path === '/api/search/mixed') {
      const q = url.searchParams.get('q') || ''
      const media = items.flatMap(({ media }) => media && allowed.includes(media.library_id) && media.title.includes(q) ? [media] : [])
      const series = items.flatMap(({ series }) => series && allowed.includes(series.library_id) && series.title.includes(q) ? [series] : [])
      body = { media, series, media_total: media.length, series_total: series.length, page: 1, size: 500 }
    }
    if (path === '/api/persons/search' && url.searchParams.get('q') === '样例影片') {
      body = { data: [{ id: 'actor-1', name: '样例演员', orig_name: '', profile_path: '' }] }
    }
    if (path === '/api/media/mixed' || path === '/api/series') {
      if (scope && !allowed.includes(scope)) return route.fulfill({ status: 403, json: { error: 'not allowed' } })
      const rows = items.filter((item) => {
        const record = item.media || item.series
        const q = url.searchParams.get('q')
        return allowed.includes(record.library_id) && (!scope || scope === record.library_id) && (!q || record.title.includes(q))
      })
      if (path === '/api/media/mixed') {
        const size = Number(url.searchParams.get('size')) || 30
        body = { data: rows.slice(0, size), total: large && !url.searchParams.get('q') ? 3011 : rows.length, movie_count: rows.filter(x => x.type === 'movie').length, series_count: rows.filter(x => x.type === 'series').length }
      } else body = { data: rows.flatMap(item => item.series ? [item.series] : []) }
    }
    await route.fulfill({ json: body })
  })
  return { context, page: await context.newPage(), requests }
}

async function checkHomeScope({ page, requests }) {
  await page.goto(base)
  await page.getByRole('region', { name: '影院迎宾' }).waitFor()
  await page.getByRole('heading', { name: '最近访问的片库' }).waitFor()
  assert.equal(await page.getByRole('group', { name: '首页内容范围' }).count(), 0)
  assert.equal(await page.getByRole('button', { name: '全部媒体', exact: true }).count(), 0)
  assert.equal(await page.getByRole('button', { name: '常规影视', exact: true }).count(), 0)
  for (const path of ['/api/media/recent/mixed', '/api/media/continue', '/api/recommend']) {
    const scopes = requests.filter(request => request.path === path).map(request => request.catalog)
    assert.ok(scopes.length > 0 && scopes.every(scope => scope === 'home'), `Home must keep the default content scope for ${path}`)
  }
}

async function checkSearchToolbar(page, mobile = false) {
  const read = (locator) => locator.evaluate(el => {
    const toolbar = el.closest('.nv-browser-toolbar')
    const field = el.closest('.nv-search')
    const style = getComputedStyle(field)
    return {
      height: field.getBoundingClientRect().height,
      width: field.getBoundingClientRect().width,
      background: style.backgroundColor,
      border: style.borderColor,
      radius: style.borderRadius,
      font: getComputedStyle(el).fontSize,
      left: field.getBoundingClientRect().left,
      toolbarFill: getComputedStyle(toolbar).backgroundColor,
    }
  })
  const expected = {}
  await page.goto(base + '/browse')
  const browse = page.getByRole('searchbox', { name: '搜索片名', exact: true })
  await browse.waitFor()
  await page.addStyleTag({ content: '.nv-search, .nv-search * { transition: none !important; }' })
  for (const theme of ['light', 'dark']) {
    await page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
    expected[theme] = await read(browse)
  }
  await page.goto(base + '/search')
  const form = page.getByRole('search')
  const input = form.getByRole('searchbox', { name: '搜索媒体库', exact: true })
  await input.waitFor()
  await page.addStyleTag({ content: '.nv-search, .nv-search * { transition: none !important; }' })
  for (const theme of ['light', 'dark']) {
    await page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
    assert.deepEqual(await read(input), expected[theme], 'Search and Find must share the same toolbar surface, field tokens and left edge')
  }
  assert.equal(expected.light.toolbarFill, 'rgba(0, 0, 0, 0)')
  if (mobile) assert.ok(expected.light.height >= 44)
  await page.keyboard.press('/')
  assert.ok(await input.evaluate(el => el === document.activeElement))
  await input.fill('样例影片')
  await input.press('Enter')
  await page.waitForURL(url => url.searchParams.get('q') === '样例影片')
  await page.getByText('“样例影片” · 4 个影视结果 · 1 位人物', { exact: true }).waitFor()
  await page.getByRole('link', { name: '查看人物 样例演员', exact: true }).waitFor()
  const toggle = form.getByRole('button', { name: /^筛选/ })
  await toggle.click()
  const filter = page.locator('#search-filter-panel')
  await filter.getByRole('button', { name: '≥7分', exact: true }).click()
  await page.waitForURL(url => url.searchParams.get('rating') === '7')
  assert.equal(await toggle.getAttribute('aria-expanded'), 'true')
  assert.equal(await filter.getByRole('button', { name: '≥7分', exact: true }).getAttribute('aria-pressed'), 'true')
  const clearFilter = filter.getByRole('button', { name: /清除.*筛选|重置.*筛选/ })
  await clearFilter.click()
  await page.waitForURL(url => !url.searchParams.has('rating'))
  await form.getByRole('button', { name: '清空搜索', exact: true }).click()
  await page.waitForURL(url => !url.searchParams.has('q'))
  assert.equal(await input.inputValue(), '')
  await input.fill('样例影片')
  await form.getByRole('button', { name: '搜索', exact: true }).click()
  await page.waitForURL(url => url.searchParams.get('q') === '样例影片')
  assert.ok(await page.evaluate(() => document.querySelector('main').scrollWidth <= document.querySelector('main').clientWidth))
}

;(async () => {
  const browser = await chromium.launch({ ...(process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : {}), headless: true })
  try {
    const desktop = await setup(browser, { mixedLibraries: true })
    let { page } = desktop
    await checkHomeScope(desktop)
    assert.equal(await page.locator('.nv-home-library-section .nv-home-library-tile').count(), 0)
    await page.getByRole('link', { name: '查看全部片库' }).click()
    await page.waitForURL(base + '/library')
    const rail = page.getByRole('complementary', { name: '主导航' })
    assert.equal(await rail.getByRole('link', { name: '片库', exact: true }).getAttribute('aria-current'), 'page')
    const a = page.locator('.nv-home-library-tile').filter({ hasText: '电影甲库' })
    await a.waitFor()
    assert.equal(await page.locator('.nv-home-library-tile').count(), 4)
    await a.click()
    await page.getByRole('heading', { name: '电影甲库' }).waitFor()
    const toolbarShape = () => page.locator('.nv-library-toolbar').locator('input, select, button').evaluateAll(controls => controls.map(control => [
      control.tagName, control.tagName === 'BUTTON' ? control.getAttribute('aria-label') || control.textContent.trim() : control.getAttribute('type'),
    ]))
    const allToolbar = await toolbarShape()
    await Promise.all([
      page.waitForResponse(res => {
        const url = new URL(res.url())
        return url.pathname === '/api/collections' && url.searchParams.get('library_id') === 'a'
      }),
      page.getByRole('button', { name: '系列合集', exact: true }).click(),
    ])
    await page.waitForURL(base + '/library/a?tab=collections')
    assert.ok(desktop.requests.some(r => r.path === '/api/collections' && r.scope === 'a'))
    assert.equal(await rail.getByRole('link', { name: '片库', exact: true }).getAttribute('aria-current'), 'page')
    const libraryTab = page.getByRole('region', { name: '系列合集', exact: true })
    await libraryTab.getByRole('searchbox', { name: '搜索合集名称' }).waitFor()
    assert.deepEqual(await toolbarShape(), allToolbar)
    const tabReference = {}
    for (const theme of ['light', 'dark']) {
      await page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
      tabReference[theme] = await checkTabSurface(page.getByRole('group', { name: '媒体库内容类型', exact: true }))
    }
    const sort = libraryTab.getByRole('combobox', { name: '媒体库排序' })
    assert.deepEqual(await sort.locator('option').allTextContents(), ['最近添加', '评分最高', '年份最新', '年份最早', '名称 A-Z', '名称 Z-A'])
    await sort.selectOption('year_desc')
    await page.waitForURL(url => url.searchParams.get('sort') === 'year_desc')
    await libraryTab.getByRole('button', { name: '列表视图', exact: true }).click()
    await libraryTab.locator('.nv-collection-list-card').first().waitFor()
    const collectionRow = libraryTab.locator('.nv-collection-list-card').first()
    for (const genre of sharedGenres.slice(0, 3)) await collectionRow.getByText(genre, { exact: true }).waitFor()
    assert.equal(await collectionRow.getByText('奇幻', { exact: true }).count(), 0)
    const listUrl = page.url()
    await collectionRow.getByRole('button', { name: '+2 类型', exact: true }).click()
    await collectionRow.getByText('奇幻', { exact: true }).waitFor()
    await collectionRow.getByText('家庭', { exact: true }).waitFor()
    assert.equal(page.url(), listUrl)
    await collectionRow.getByRole('button', { name: '收起类型', exact: true }).click()
    assert.equal(await collectionRow.getByText('奇幻', { exact: true }).count(), 0)

    await libraryTab.getByRole('button', { name: '海报墙视图', exact: true }).click()
    const posterCard = libraryTab.locator('.nv-browse-poster-card').first()
    await posterCard.waitFor()
    await posterCard.hover()
    assert.equal(await posterCard.locator('.nv-browse-poster-overlay').count(), 0)
    await posterCard.getByText('2 部', { exact: true }).waitFor()
    await libraryTab.getByRole('button', { name: '网格视图', exact: true }).click()
    await libraryTab.getByRole('searchbox', { name: '搜索合集名称' }).fill('同名')
    await page.waitForURL(url => url.searchParams.get('cq') === '同名')
    assert.equal(await libraryTab.getByRole('button', { name: '2020 年代', exact: true }).count(), 0)
    await libraryTab.getByRole('button', { name: '筛选', exact: true }).click()
    await libraryTab.getByRole('button', { name: '2020 年代', exact: true }).click()
    await libraryTab.getByText('没有匹配的合集', { exact: true }).waitFor()
    await libraryTab.getByRole('button', { name: '2000 年代', exact: true }).click()
    await libraryTab.getByRole('button', { name: '至少 3 部', exact: true }).click()
    await libraryTab.getByText('没有匹配的合集', { exact: true }).waitFor()
    await libraryTab.getByRole('button', { name: '至少 2 部', exact: true }).click()
    await libraryTab.getByText('当前库 · 1 个合集', { exact: true }).waitFor()
    await libraryTab.getByRole('link', { name: '同名合集', exact: true }).click()
    await page.waitForURL(url => url.pathname === '/collections/same' && url.searchParams.get('library_id') === 'a')
    await page.getByRole('button', { name: '返回', exact: true }).click()
    await page.waitForURL(url => url.pathname === '/library/a' && url.searchParams.get('tab') === 'collections'
      && url.searchParams.get('cq') === '同名' && url.searchParams.get('cyear') === '2000' && url.searchParams.get('cmin') === '2' && url.searchParams.get('sort') === 'year_desc')
    await libraryTab.getByRole('button', { name: '清除筛选', exact: true }).click()
    assert.equal(await libraryTab.getByRole('searchbox', { name: '搜索合集名称' }).inputValue(), '同名')
    await page.locator('main').getByRole('link', { name: '片库', exact: true }).click()
    for (const name of ['电影乙库', '剧集丙库', '纪录丁库']) {
      await page.locator('.nv-home-library-tile').filter({ hasText: name }).click()
      await page.getByRole('heading', { name }).waitFor()
      await page.locator('main').getByRole('link', { name: '片库', exact: true }).click()
    }
    await rail.getByRole('link', { name: '首页', exact: true }).click()
    await page.locator('.nv-home-library-section .nv-home-library-tile').nth(2).waitFor()
    assert.deepEqual(await page.locator('.nv-home-library-section .nv-home-library-tile strong').allTextContents(), ['纪录丁库', '剧集丙库', '电影乙库'])
    await rail.getByRole('link', { name: '找片', exact: true }).click()
    const scope = page.getByRole('combobox', { name: '来源片库' })
    await scope.waitFor()
    assert.equal(await scope.inputValue(), '')
    for (const mode of ['网格视图', '列表视图', '海报墙视图']) {
      await page.getByRole('button', { name: mode, exact: true }).click()
      await page.getByText('片库 · 电影甲库', { exact: true }).first().waitFor()
      await page.getByText('片库 · 电影乙库', { exact: true }).first().waitFor()
    }
    assert.equal(await page.locator('a.nv-browse-poster-card[aria-label="同名剧集"]').count(), 4)
    await scope.selectOption('b')
    await page.waitForURL(url => url.searchParams.get('lib') === 'b')
    await page.getByRole('link', { name: '样例影片b', exact: true }).waitFor()
    assert.equal(await page.getByRole('link', { name: '样例影片a', exact: true }).count(), 0)
    assert.ok(desktop.requests.some(r => r.path === '/api/media/mixed' && r.scope === 'b'))
    await scope.selectOption('')
    await page.getByRole('link', { name: '样例影片a', exact: true }).waitFor()
    assert.equal(routePath(page), '/browse')
    assert.equal(await page.getByRole('link', { name: '同名合集', exact: true }).count(), 0)
    const tabBar = page.getByRole('group', { name: '媒体类型', exact: true })
    assert.deepEqual(await tabBar.getByRole('button').allTextContents(), ['全部', '电影', '剧集', '合集'])
    for (const theme of ['light', 'dark']) {
      await page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
      assert.deepEqual(await checkTabSurface(tabBar), tabReference[theme], `Find tabs must match the library tabs in ${theme}`)
    }
    const layout = () => page.locator('.nv-library-toolbar').evaluate(el => {
      const box = el.getBoundingClientRect()
      const tabs = document.querySelector('.nv-browse-type-tabs').getBoundingClientRect()
      return {
        gap: Math.round(box.top - tabs.bottom), x: Math.round(box.left - tabs.left),
        width: Math.round(box.width), height: Math.round(box.height),
        background: getComputedStyle(el).backgroundColor,
        children: Array.from(el.children).map(child => {
          const pos = child.getBoundingClientRect()
          return [Math.round(pos.left - box.left), Math.round(pos.top - box.top), Math.round(pos.width)]
        }),
      }
    })
    const mediaLayout = await layout()
    const tabElement = await tabBar.getByRole('button', { name: '合集', exact: true }).elementHandle()
    await tabBar.getByRole('button', { name: '合集', exact: true }).click()
    const collectionTab = page.getByRole('region', { name: '合集', exact: true })
    await collectionTab.getByRole('searchbox', { name: '搜索合集名称' }).waitFor()
    assert.ok(await tabElement.evaluate(el => el.isConnected && el.getAttribute('aria-pressed') === 'true'))
    assert.deepEqual(await layout(), mediaLayout, 'The tabs and toolbar must stay anchored when switching to collections')
    for (const name of ['电影', '剧集', '全部']) {
      await tabBar.getByRole('button', { name, exact: true }).click()
      await page.getByRole('region', { name: '影视内容', exact: true }).getByRole('searchbox', { name: '搜索片名' }).waitFor()
      assert.deepEqual(await layout(), mediaLayout, `The ${name} tab must reuse the collection toolbar geometry`)
      assert.equal(await tabBar.getByRole('button', { name, exact: true }).getAttribute('aria-pressed'), 'true')
    }
    await tabBar.getByRole('button', { name: '合集', exact: true }).click()
    assert.deepEqual(await layout(), mediaLayout)
    await collectionTab.getByRole('button', { name: '网格视图', exact: true }).click()
    await collectionTab.getByRole('link', { name: '同名合集', exact: true }).first().waitFor()
    assert.equal(await collectionTab.getByRole('link', { name: '同名合集', exact: true }).count(), 2)
    for (const [title, count] of [['电影甲库', 2], ['电影乙库', 3]]) {
      const card = collectionTab.locator('article').filter({ hasText: '片库 · ' + title })
        .filter({ has: page.getByRole('link', { name: '同名合集', exact: true }) })
      await card.getByText(count + ' 部电影', { exact: true }).waitFor()
    }
    const collectionSearch = collectionTab.getByRole('searchbox', { name: '搜索合集名称' })
    await collectionSearch.fill('同名合集')
    await page.getByText('2 个合集', { exact: true }).waitFor()
    await collectionTab.getByRole('button', { name: '筛选', exact: true }).click()
    await collectionTab.getByRole('button', { name: '至少 3 部', exact: true }).click()
    await page.getByText('1 个合集', { exact: true }).waitFor()
    await collectionTab.getByRole('button', { name: '清除筛选', exact: true }).click()
    await page.getByText('2 个合集', { exact: true }).waitFor()
    await collectionTab.getByRole('combobox', { name: '来源片库' }).selectOption('b')
    await page.getByText('1 个合集', { exact: true }).waitFor()
    assert.equal(await collectionTab.getByText('片库 · 电影甲库', { exact: true }).count(), 0)
    await collectionSearch.fill('样例系列')
    await page.getByText('31 个合集', { exact: true }).waitFor()
    await collectionTab.getByRole('combobox', { name: '每页数量' }).selectOption('20')
    await page.getByRole('button', { name: /下一页/ }).click()
    await page.waitForURL(url => url.searchParams.get('cpage') === '2')
    const saved = page.url()
    await collectionTab.getByRole('link', { name: '样例系列 31', exact: true }).click()
    await page.waitForURL(url => url.pathname === '/collections/set-31' && url.searchParams.get('library_id') === 'b')
    await page.getByRole('button', { name: '返回', exact: true }).click()
    await page.waitForURL(url => {
      const original = new URL(saved)
      url.searchParams.sort()
      original.searchParams.sort()
      return url.pathname === original.pathname && url.search === original.search
    })
    await collectionTab.getByRole('link', { name: '样例系列 31', exact: true }).waitFor()
    await page.getByRole('button', { name: /^全部/ }).click()
    await page.getByRole('searchbox', { name: '搜索片名' }).waitFor()
    assert.equal(await collectionTab.count(), 0)
    await checkSearchToolbar(page)
    await desktop.context.close()

    for (const width of [320, 390]) {
      const mobile = await setup(browser, { id: 'child', allowed: ['b'], width, visits: ['a', 'b'], child: true, large: true })
      page = mobile.page
      await page.goto(base)
      await page.locator('.nv-home-library-section .nv-home-library-tile').waitFor()
      assert.deepEqual(await page.locator('.nv-home-library-section .nv-home-library-tile strong').allTextContents(), ['电影乙库'])
      const nav = page.getByRole('navigation', { name: '移动端主导航' })
      assert.deepEqual(await nav.locator('.nv-mobile-nav-label').allTextContents(), ['首页', '找片', '片库', '搜索', '想看', '我的'])
      for (const theme of ['dark', 'light']) {
        await page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
        const fits = await nav.evaluate(el => {
          const box = el.getBoundingClientRect()
          return [...el.querySelectorAll('a, button')].every(node => {
            const hit = node.getBoundingClientRect()
            return hit.x >= box.x && hit.right <= box.right && hit.height >= 44
          })
        })
        assert.ok(fits, `${theme} navigation overflow at ${width}px`)
      }
      await nav.getByRole('link', { name: '片库', exact: true }).click()
      await page.locator('.nv-home-library-tile').waitFor()
      assert.deepEqual(await page.locator('.nv-home-library-tile strong').allTextContents(), ['电影乙库'])
      await nav.getByRole('link', { name: '找片', exact: true }).click()
      await page.getByText(re).first().waitFor()
      const options = page.getByRole('combobox', { name: '来源片库' }).locator('option')
      assert.deepEqual(await options.allTextContents(), ['全部片库', '电影乙库'])
      await page.getByRole('combobox', { name: '来源片库' }).selectOption('b')
      await Promise.all([
        page.waitForResponse(res => {
          const url = new URL(res.url())
          return url.pathname === '/api/media/mixed' && url.searchParams.get('library_id') === 'b' && url.searchParams.get('q') === '样例影片'
        }),
        page.getByRole('searchbox', { name: '搜索片名' }).fill('样例影片'),
      ])
      assert.ok(mobile.requests.some(r => r.path === '/api/media/mixed' && r.scope === 'b' && r.q === '样例影片'))
      assert.equal(await page.getByText('片库 · 电影甲库', { exact: true }).count(), 0)
      assert.equal(await page.getByRole('button', { name: '合集', exact: true }).count(), 0)
      await page.goto(base + '/browse?type=collection')
      await page.getByRole('searchbox', { name: '搜索片名' }).waitFor()
      assert.equal(await page.getByRole('searchbox', { name: '搜索合集名称' }).count(), 0)
      assert.ok(!mobile.requests.some(r => r.path === '/api/collections'))
      await mobile.context.close()
    }
    const mobileAdult = await setup(browser, { width: 320, mixedLibraries: true })
    await checkHomeScope(mobileAdult)
    await mobileAdult.page.goto(base + '/browse?type=collection')
    await mobileAdult.page.getByRole('searchbox', { name: '搜索合集名称' }).waitFor()
    const mobileLayout = () => mobileAdult.page.locator('.nv-library-toolbar').evaluate(el => {
      const box = el.getBoundingClientRect()
      const tab = document.querySelector('.nv-browse-type-tabs').getBoundingClientRect()
      return [box.left - tab.left, box.top - tab.bottom, box.width, box.height]
    })
    const mobileTabs = mobileAdult.page.getByRole('group', { name: '媒体类型', exact: true })
    for (const theme of ['light', 'dark']) {
      await mobileAdult.page.evaluate(theme => { document.documentElement.dataset.theme = theme }, theme)
      await checkTabSurface(mobileTabs, true)
    }
    const collectionLayout = await mobileLayout()
    await mobileTabs.getByRole('button', { name: '全部', exact: true }).press('Enter')
    await mobileAdult.page.getByRole('searchbox', { name: '搜索片名' }).waitFor()
    assert.deepEqual(await mobileLayout(), collectionLayout, '320px toolbar geometry must not jump')
    await mobileAdult.page.getByRole('button', { name: '合集', exact: true }).click()
    await mobileAdult.page.getByRole('link', { name: '同名合集', exact: true }).first().waitFor()
    await mobileAdult.page.getByRole('region', { name: '合集' }).getByRole('button', { name: '筛选', exact: true }).click()
    await mobileAdult.page.getByRole('button', { name: '2020 年代', exact: true }).waitFor()
    await mobileAdult.page.getByRole('button', { name: '列表视图', exact: true }).click()
    const mobileRow = mobileAdult.page.locator('.nv-collection-list-card').filter({ hasText: '电影甲库' }).first()
    await mobileRow.getByRole('button', { name: '+2 类型', exact: true }).click()
    await mobileRow.getByText('奇幻', { exact: true }).waitFor()

    assert.ok(await mobileAdult.page.getByRole('region', { name: '合集' }).evaluate(el => el.scrollWidth <= el.clientWidth))
    await checkSearchToolbar(mobileAdult.page, true)
    await mobileAdult.context.close()
    console.log('PASS: desktop and 320/390px mobile; stable toolbar geometry across tabs, collection scope, expandable genre chips, search, filters, paging and return; same-name collections remain separate; adult and child boundaries.')
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })

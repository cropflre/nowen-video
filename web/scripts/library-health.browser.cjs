const assert = require('node:assert/strict')
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.LIBRARIES_BASE_URL || 'http://127.0.0.1:28888'
;(async () => {
  const browser = await chromium.launch()
  try {
    for (const width of [1440, 320]) {
      const context = await browser.newContext({ viewport: { width, height: 800 }, locale: 'zh-CN' })
      const admin = { id: 'admin', username: 'admin', role: 'admin' }
      await context.addInitScript(({ user, dark }) => {
        localStorage.setItem('nowen-auth', JSON.stringify({ state: { token: 'fixture', isAuthenticated: true, user }, version: 0 }))
        localStorage.setItem('nowen-i18n', JSON.stringify({ state: { locale: 'zh-CN' }, version: 0 }))
        localStorage.setItem('nowen-theme', JSON.stringify({ state: { currentThemeId: dark ? 'neon-dark' : 'pure-light', theme: dark ? 'dark' : 'light' }, version: 2 }))
      }, { user: admin, dark: width === 320 })
      const reqs = []
      let fail = true
      await context.route('**/api/**', async route => {
        const u = new URL(route.request().url())
        let json = { data: [] }
        if (u.pathname === '/api/auth/status') json = { data: { initialized: true } }
        if (['/api/auth/me', '/api/users/me'].includes(u.pathname)) json = { data: admin }
        if (u.pathname === '/api/capabilities') json = { data: { schema_version: 1, profile: 'lite', capabilities: {} } }
        if (u.pathname === '/api/libraries') json = { data: [{ id: 'one', name: '测试片库', type: 'movie', media_count: 22 }] }
        if (u.pathname === '/api/admin/library-health') {
          const page = Number(u.searchParams.get('page'))
          const method = route.request().method()
          reqs.push({ page, method, issue: u.searchParams.get('issue'), library: u.searchParams.get('library_id') })
          if (fail) { fail = false; return route.fulfill({ status: 503, json: { error: 'fixture' } }) }
          const filtered = u.searchParams.get('issue') === 'broken_collection'
          const rows = [{ id: page === 1 ? 'fixture-movie' : 'fixture-show', library_id: 'one',
            kind: page === 1 ? 'movie' : 'series', title: page === 1 ? '待补全影片' : '第二页剧集',
            year: 0, issues: ['missing_year', 'missing_chinese_title'] }]
          json = { data: filtered ? [] : rows, total: filtered ? 0 : 22, page, size: 20, checked: 25, affected: 22,
            counts: { missing_year: 10, missing_chinese_title: 22, missing_poster: 3, incomplete_metadata: 15, broken_collection: 0 } }
        }
        if (u.pathname === '/api/ws') return route.abort()
        await route.fulfill({ json })
      })
      const page = await context.newPage()
      page.setDefaultTimeout(7000)
      const errors = []
      page.on('pageerror', error => errors.push(error.message))
      await page.goto(base + '/admin#library')
      const panel = page.getByRole('region', { name: '片库体检' })
      await panel.getByRole('button', { name: '查看体检报告' }).waitFor()
      assert.equal(reqs.length, 0)
      await panel.getByRole('button', { name: '查看体检报告' }).click()
      await panel.getByRole('alert').filter({ hasText: '无法读取体检结果' }).waitFor()
      await panel.getByRole('button', { name: '刷新体检' }).click()
      await panel.getByText('待补全影片', { exact: true }).waitFor()
      let link = panel.getByRole('link', { name: '去详情处理' })
      assert.equal(await link.getAttribute('href'), '/media/fixture-movie')
      assert.equal(await link.getAttribute('target'), '_blank')
      await panel.getByRole('button', { name: '下一页' }).click()
      await panel.getByText('第二页剧集', { exact: true }).waitFor()
      assert.equal(await link.getAttribute('href'), '/series/fixture-show')
      await panel.getByRole('combobox', { name: '体检片库' }).selectOption('one')
      await panel.getByText('待补全影片', { exact: true }).waitFor()
      await panel.getByRole('button', { name: /^合集引用失效/ }).click()
      await panel.getByText('当前筛选没有待处理作品。').waitFor()
      assert.ok(reqs.every(request => request.method === 'GET'))
      assert.ok(reqs.some(request => request.page === 2) && reqs.some(request => request.issue === 'broken_collection' && request.library === 'one'))
      assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1), 'report must fit narrow layouts')
      assert.deepEqual(errors, [])
      await context.close()
    }
    console.log('PASS: read-only library health, request on demand, retry, filters, paging, action links, desktop light and 320px dark')
  } finally { await browser.close() }
})().catch(error => { console.error(error); process.exitCode = 1 })

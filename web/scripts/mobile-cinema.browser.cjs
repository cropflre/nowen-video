const assert = require('node:assert/strict')
const path = require('node:path')
const { chromium } = require('playwright')

const base = process.env.NOWEN_MOBILE_BASE_URL || 'http://127.0.0.1:28888'
const user = { id: 'mobile-fixture', username: '观影测试', role: 'user', child_mode: false }
const library = { id: 'fixture', name: '电影片库', type: 'movie', media_count: 1 }
const film = { id: 'film', library_id: library.id, title: '星空影院', media_type: 'movie', genres: '科幻', poster_path: '', created_at: '2026-01-01' }

async function run(browser, { width, height, theme, touch, reducedMotion }) {
  const context = await browser.newContext({ viewport: { width, height }, locale: 'zh-CN', hasTouch: touch, reducedMotion, serviceWorkers: 'block' })
  try {
    await context.addInitScript(({ user, theme }) => {
      localStorage.setItem('nowen-auth', JSON.stringify({ state: { token: 'fixture', user, isAuthenticated: true }, version: 0 }))
      localStorage.setItem('nowen-theme', JSON.stringify({ state: { currentThemeId: theme === 'dark' ? 'neon-dark' : 'pure-light', theme }, version: 2 }))
      localStorage.setItem('nowen-i18n', JSON.stringify({ state: { locale: 'zh-CN' }, version: 0 }))
    }, { user, theme })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== new URL(base).origin || url.pathname === '/api/ws') return route.abort()
      if (!url.pathname.startsWith('/api/')) return route.continue()
      const body = {
        '/api/auth/status': { data: { initialized: true } },
        '/api/auth/me': { data: user },
        '/api/users/me': { data: user },
        '/api/health': { status: 'ok', version: '1.3.8' },
        '/api/capabilities': { data: { schema_version: 1, profile: 'lite', capabilities: {} } },
        '/api/libraries': { data: [library] },
        '/api/media/recent/mixed': { data: [{ type: 'movie', media: film }] },
        '/api/media/mixed': { data: [{ type: 'movie', media: film }], total: 1 },
        '/api/search/mixed': { media: [film], series: [], media_total: 1, series_total: 0, page: 1, size: 24 },
      }[url.pathname] || { data: [], total: 0 }
      return route.fulfill({ json: body })
    })
    const page = await context.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.goto(base + '/')
    await page.getByRole('region', { name: '影院迎宾' }).waitFor()
    assert.equal(await page.locator('html').getAttribute('data-theme'), theme)
    if (touch) {
      const stage = page.locator('.nv-hero-carousel')
      await stage.waitFor()
      assert.ok((await stage.boundingBox()).height <= 310, 'Fallback without artwork stays compact')
    }
    const nav = page.getByRole('navigation', { name: '移动端主导航' })
    if (!touch) {
      assert.equal(await nav.count(), 0)
      assert.equal(await page.locator('.nowen-energy-dock-anchor').isVisible(), true)
      assert.deepEqual(errors, [])
      return
    }
    await nav.waitFor()
    const dock = nav.locator('.nv-mobile-nav-item').first()
    assert.ok((await dock.boundingBox()).height >= 44)
    assert.equal(await nav.locator('.nv-mobile-nav-signal').count(), 1)
    assert.equal(await nav.evaluate(el => getComputedStyle(el).backdropFilter.includes('blur(10px)')), true)
    if (reducedMotion === 'reduce') {
      assert.equal(await nav.locator('.active .nv-mobile-nav-icon').evaluate(el => getComputedStyle(el).animationName), 'none')
    }
    const trigger = nav.getByRole('button', { name: '展开快捷菜单' })
    if (process.env.NOWEN_MOBILE_SCREENSHOTS) await page.screenshot({ path: path.join(process.env.NOWEN_MOBILE_SCREENSHOTS, 'home-' + width + '.png'), animations: 'disabled' })
    await trigger.focus()
    await page.keyboard.press('Enter')
    const menu = page.getByRole('menu', { name: '移动端快捷能量菜单' })
    await menu.waitFor()
    assert.equal(await nav.getByRole('button', { name: '收起快捷菜单' }).getAttribute('aria-controls'), await menu.getAttribute('id'))
    const menuItems = menu.getByRole('menuitem')
    assert.equal(await menuItems.first().evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('ArrowDown')
    assert.equal(await menuItems.nth(1).evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('End')
    assert.equal(await menuItems.last().evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('Escape')
    await menu.waitFor({ state: 'hidden' })
    assert.equal(await trigger.evaluate(el => el === document.activeElement), true)
    await trigger.tap()
    await menu.waitFor()
    if (process.env.NOWEN_MOBILE_SCREENSHOTS) await page.screenshot({ path: path.join(process.env.NOWEN_MOBILE_SCREENSHOTS, 'menu-' + width + '.png'), animations: 'disabled' })
    await menu.getByRole('menuitem', { name: /观看记录/ }).tap()
    await page.waitForURL('**/history')
    await nav.getByRole('link', { name: '找片' }).tap()
    await page.waitForURL('**/browse')
    assert.equal(await nav.getByRole('link', { name: '找片' }).getAttribute('aria-current'), 'page')
    assert.equal(await nav.locator('.nv-mobile-nav-signal').count(), 1)
    await page.getByRole('searchbox', { name: '搜索片名' }).waitFor()
    assert.equal(await page.locator('.nv-main-scroll').evaluate(el => el.scrollWidth <= el.clientWidth + 1), true)
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
    await nav.getByRole('link', { name: '我的' }).tap()
    await page.waitForURL('**/my')
    const entries = page.locator('.nv-my-entry')
    await entries.first().waitFor()
    const [a, b] = await Promise.all([entries.nth(0).boundingBox(), entries.nth(1).boundingBox()])
    assert.equal(a.y === b.y, width >= 360, 'My profile uses Bento on phones with enough room')
    assert.deepEqual(errors, [])
  } finally {
    await context.close()
  }
}

;(async () => {
  const browser = await chromium.launch(process.env.PW_EXEC ? { executablePath: process.env.PW_EXEC } : {})
  try {
    for (const scenario of [
      { width: 390, height: 844, theme: 'light', touch: true, reducedMotion: 'no-preference' },
      { width: 320, height: 700, theme: 'dark', touch: true, reducedMotion: 'reduce' },
      { width: 1440, height: 900, theme: 'dark', touch: false, reducedMotion: 'no-preference' },
    ]) {
      await run(browser, scenario)
      console.log('PASS mobile cinema:', scenario.width, scenario.theme, scenario.reducedMotion)
    }
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })

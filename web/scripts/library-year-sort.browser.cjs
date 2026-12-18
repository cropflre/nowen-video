const assert = require('node:assert/strict')
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.LIBRARIES_BASE_URL || 'http://127.0.0.1:28888'

async function check(browser, large) {
  const context = await browser.newContext({ locale: 'zh-CN', viewport: { width: 1280, height: 800 } })
  try {
    await context.addInitScript(() => {
      localStorage.setItem('nowen-auth', JSON.stringify({ state: { token: 'fixture', isAuthenticated: true, user: { id: 'viewer', username: 'viewer', role: 'user' } }, version: 0 }))
      localStorage.setItem('nowen-i18n', JSON.stringify({ state: { locale: 'zh-CN' }, version: 0 }))
    })
    const movie = (id, year) => ({ type: 'movie', media: { id, library_id: 'year-fixture', year, title: id, media_type: 'movie', created_at: '2025-01-01' } })
    const rows = [movie('Latest', 2025), movie('Unknown', 0), movie('Oldest', 1958), movie('Early', 1987)]
    if (large) for (let i = 0; i < 2000; i++) rows.push(movie('Film ' + i, 1990 + i % 20))
    if (large) {
      rows.at(-1).media.overview = 'rare phrase'
      Object.assign(rows.at(-1).media, { genres: '剧情,冒险', country: '中国', rating: 9, year: 2004 })
      for (let i=0;i<45;i++) rows.push({type:'series',series:{id:'show-'+i,title:'Series '+String(i).padStart(2,'0'),year:2000,season_count:1,episode_count:1,library_id:'year-fixture'}})
    }
    const calls = []
    await context.route('**/api/**', async route => {
      const u = new URL(route.request().url())
      const params = u.searchParams
      const fixtureUser = { id: 'viewer', username: 'viewer', role: 'user' }
      let json = { data: [] }
      if (u.pathname === '/api/auth/status') json = { data: { initialized: true } }
      if (u.pathname === '/api/auth/me') json = { data: fixtureUser }
      if (u.pathname === '/api/libraries') json = { data: [{ id: 'year-fixture', name: '年份回归片库', type: 'movie', media_count: rows.length }] }
      if (u.pathname === '/api/media/mixed') {
        const page = Number(params.get('page'))
        const size = Number(params.get('size'))
        const order = params.get('order')
        const sort = params.get('sort')
        calls.push({ page, size, sort, order, scope: params.get('library_id'), q: params.get('q'), type: params.get('type'), genres: params.get('genres'), country: params.get('country'), minRating: params.get('min_rating') })
        const record = item => item.media || item.series
        let ordered = rows.filter(item => (!params.has('type') || item.type === params.get('type')) &&
          (!params.has('q') || (record(item).overview || '').includes(params.get('q'))) &&
          (!params.has('genres') || params.get('genres').split(',').every(x => (record(item).genres || '').split(',').includes(x))) &&
          (!params.has('country') || record(item).country === params.get('country')) &&
          (!params.has('year_from') || record(item).year >= Number(params.get('year_from'))) &&
          (!params.has('year_to') || record(item).year <= Number(params.get('year_to'))) &&
          (!params.has('min_rating') || record(item).rating >= Number(params.get('min_rating'))))
        if (sort === 'title') ordered = [...ordered].sort((a,b)=>record(a).title.localeCompare(record(b).title))
        if (sort === 'year') ordered = [...ordered].sort((a, b) => {
          const left = record(a).year, right = record(b).year
          if (!left || !right) return Number(!left) - Number(!right)
          return order === 'asc' ? left - right : right - left
        })
        json = { data: ordered.slice((page - 1) * size, page * size), total: ordered.length, movie_count: ordered.filter(x=>x.type==='movie').length, series_count: ordered.filter(x=>x.type==='series').length, facets:{genres:large?['剧情','冒险']:[],countries:large?['中国']:[],total:rows.length,series_count:large?45:0} }
      }
      if (u.pathname === '/api/ws') return route.abort()
      await route.fulfill({ json })
    })
    const page = await context.newPage()
    await page.goto(base + '/library/year-fixture?view=list')
    const entries = page.locator('.nv-browser-result-row')
    await entries.first().getByText('Latest', { exact: true }).waitFor()
    const select = page.getByRole('combobox', { name: '媒体库排序' })
    await select.selectOption('year_asc')
    await page.waitForURL(u => u.searchParams.get('sort') === 'year_asc')
    await entries.first().getByText('Oldest', { exact: true }).waitFor()
    await entries.nth(1).getByText('Early', { exact: true }).waitFor()
    if (large) {
      assert.ok(calls.some(x => x.page === 1 && x.sort === 'year' && x.order === 'asc' && x.scope === 'year-fixture'))
      await page.goto(base + '/library/year-fixture?view=list&sort=year_asc&page=2')
      await entries.first().waitFor()
      assert.ok(calls.some(x => x.page === 2 && x.sort === 'year' && x.order === 'asc' && x.scope === 'year-fixture'))
      assert.equal(await entries.getByText('Oldest', { exact: true }).count(), 0)
      await page.goto(base + '/library/year-fixture?view=list&sort=year_asc&page=' + Math.ceil(rows.length / 30))
      await entries.last().getByText('Unknown', { exact: true }).waitFor()
    } else {
      await entries.last().getByText('Unknown', { exact: true }).waitFor()
    }
    await select.selectOption('year_desc')
    await page.waitForURL(u => u.searchParams.get('sort') === 'year_desc' && !u.searchParams.has('page'))
    await entries.first().getByText('Latest', { exact: true }).waitFor()
    if (!large) await entries.last().getByText('Unknown', { exact: true }).waitFor()
    if (large) {
      await page.goto(base+'/library/year-fixture?view=list&q=rare+phrase&genres='+encodeURIComponent('剧情,冒险')+'&country='+encodeURIComponent('中国')+'&rating=8&year_min=2000&year_max=2009');
      await entries.getByText('Film 1999',{exact:true}).waitFor();
      assert.equal(await entries.count(),1);
      assert.ok(calls.some(x=>x.q==='rare phrase'&&x.genres==='剧情,冒险'&&x.country==='中国'&&x.minRating==='8'));
      await page.goto(base+'/library/year-fixture?view=list&tab=series&sort=title_asc&page=2');
      await entries.getByText('Series 30',{exact:true}).waitFor();
      assert.equal(await entries.count(),15);
      assert.ok(calls.some(x=>x.type==='series'&&x.page===2));
      await page.goto(base+'/browse?view=list&page=2');
      await entries.first().waitFor();
      await page.getByRole('button',{name:'筛选',exact:true}).click();
      const filters=page.locator('#browse-filter-panel');
      for (const label of ['剧情','冒险','中国','2000-2009','≥8分']) await filters.getByRole('button',{name:label,exact:true}).click();
      await entries.getByText('Film 1999',{exact:true}).waitFor();
      assert.equal(await entries.count(),1);
      await page.waitForURL(url=>!url.searchParams.has('page')&&url.searchParams.get('genres')==='剧情,冒险'&&url.searchParams.get('rating')==='8');
      assert.ok(calls.some(x=>x.scope===null&&x.page===1&&x.genres==='剧情,冒险'&&x.country==='中国'&&x.minRating==='8'));
      await page.getByRole('button',{name:'清除评分筛选'}).click();
      await page.waitForURL(url=>!url.searchParams.has('rating')&&url.searchParams.get('country')==='中国');

    }
  } finally {
    await context.close()
  }
}

;(async () => {
  const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || undefined })
  try {
    await check(browser, false)
    await check(browser, true)
    console.log('Library year sorting passed: small and 2,004-item library, both directions, pagination, unknown years, series page 2 and cross-library combined filters.')
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })

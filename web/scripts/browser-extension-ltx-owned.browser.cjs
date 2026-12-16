const assert = require("node:assert/strict");
const { createServer } = require("node:http");
const path = require("node:path");
const { chromium } = require("playwright");

const fixture = (id, code, title = "Fixture") => '<article class="card" id="' + id + '" data-code="' + code +
  '"><div class="cover"><button class="code">' + code + '</button></div><h3>' + title + '</h3></article>';

async function main() {
  const queries = [];
  const legacyChecks = [];
  let legacy = false;
  const server = createServer(async (req, res) => {
    res.setHeader("Content-Type", "application/json");
    assert.equal(req.headers.authorization, "Bearer fixture-token");
    if (req.url.startsWith("/api/admin/adult-scraper/browser/status?")) {
      assert.ok(legacy);
      const code = new URL(req.url, "http://localhost").searchParams.get("q");
      legacyChecks.push(code);
      const record = (num) => ({ media_id: "fixture", file_path: "/fixture/video.mp4", num });
      res.end(JSON.stringify({ data: code === "TEST-101" ? [record("TEST101")] :
        code === "TEST-102" ? [record("TEST-1020")] : [] }));
      return;
    }
    assert.equal(req.url, "/api/admin/adult-scraper/browser/owned-batch");
    let raw = "";
    for await (const chunk of req) raw += chunk;
    const query = JSON.parse(raw);
    assert.equal(query.live_only, true);
    queries.push(query.codes);
    const owned = {};
    for (const code of query.codes) if (["TEST-101", "TEST-306", "TEST-309"].includes(code)) owned[code] = { owned: true };
    if (legacy) {
      for (const code of query.codes) if (["TEST-102", "TEST-103"].includes(code)) owned[code] = { owned: true };
    }
    res.end(JSON.stringify({ data: legacy ? { owned } : { live_only: true, owned } }));
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  let context;
  try {
    const extension = path.resolve(__dirname, "../../browser-extension");
    context = await chromium.launchPersistentContext("", {
      channel: "chromium", headless: true,
      args: ["--disable-extensions-except=" + extension, "--load-extension=" + extension],
    });
    const html = fixture("yes", "TEST-101") + fixture("no", "TEST-102", "title TEST-101") + fixture("orphan", "TEST-103") + fixture("unknown", "X-ABC [TEST-101]") +
      Array.from({ length: 204 }, (_, i) => fixture("row" + i, "TEST-" + (104 + i))).join("");
    await context.route("https://ltxlib.dpdns.org/**", (route) => route.fulfill({ contentType: "text/html; charset=utf-8", body: "<main>" + html + "</main>" }));
    await context.route("https://example.com/**", (route) => route.fulfill({ contentType: "text/html; charset=utf-8", body: "<main>" + html + "</main>" }));
    let [worker] = context.serviceWorkers();
    worker ||= await context.waitForEvent("serviceworker");
    await worker.evaluate((serverUrl) => chrome.storage.local.set({ serverUrl, apiToken: "fixture-token" }), "http://127.0.0.1:" + server.address().port);
    const page = await context.newPage();
    await page.goto("https://ltxlib.dpdns.org/");
    await page.locator("#yes .nowen-ltx-owned").waitFor();
    await page.locator("#row202 .nowen-ltx-owned").waitFor();
    assert.equal(await page.locator("#no .nowen-ltx-owned, #unknown .nowen-ltx-owned, .nowen-floating-bar").count(), 0);
    assert.equal(queries.length, 2);
    assert.ok(queries.every((list) => list.length <= 200));
    assert.ok(!queries.flat().includes("X-ABC [TEST-101]"));
    await page.locator("#yes").evaluate((card) => { card.dataset.code = "TEST-102"; });
    await page.locator("#yes .nowen-ltx-owned").waitFor({ state: "detached" });
    await page.locator("main").evaluate((root, card) => root.insertAdjacentHTML("beforeend", card), fixture("new", "TEST-309"));
    await page.locator("#new .nowen-ltx-owned").waitFor();
    assert.equal(await page.locator("#new .nowen-ltx-owned").count(), 1);
    await worker.evaluate(() => chrome.storage.local.set({ enableInPageBadge: false }));
    await page.locator(".nowen-ltx-owned").first().waitFor({ state: "detached" });
    assert.equal(await page.locator(".nowen-ltx-owned").count(), 0);
    await page.goto("https://example.com/");
    assert.equal(await page.locator(".nowen-ltx-owned").count(), 0);
    legacy = true;
    await worker.evaluate(() => chrome.storage.local.set({ enableInPageBadge: true }));
    await page.goto("https://ltxlib.dpdns.org/");
    await page.locator("#yes .nowen-ltx-owned").waitFor();
    assert.ok(legacyChecks.includes("TEST-102") && legacyChecks.includes("TEST-103"));
    assert.equal(await page.locator("#no .nowen-ltx-owned, #orphan .nowen-ltx-owned").count(), 0);
    console.log("PASS: LTX ownership, dynamic and recycled cards, new and legacy API, no metadata-only or substring badges");
  } finally {
    await context?.close();
    await new Promise((resolve) => server.close(resolve));
  }
}
main().catch((error) => { console.error(error); process.exitCode = 1; });

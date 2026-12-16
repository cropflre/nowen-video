const assert = require("node:assert/strict");
const { createServer } = require("node:http");
const path = require("node:path");
const { chromium } = require("playwright");

async function main() {
  let allow = false;
  const posts = [];
  const visits = [];
  const list = [
    { media_id: "one", code: "TST-101", revision: 0 },
    { media_id: "wrong", code: "TST-102", revision: 1 },
    { media_id: "ambiguous", code: "TST-103", revision: 0 },
    { media_id: "fallback", code: "TST-104", revision: 0 },
    { media_id: "later", code: "TST-105", revision: 2 },
  ];
  const server = createServer(async (req, res) => {
    res.setHeader("Content-Type", "application/json");
    if (req.headers.authorization !== "Bearer test-token") { res.writeHead(401).end("{}"); return; }
    if (req.url.startsWith("/api/admin/adult-scraper/browser/status?batch=1")) {
      const after = new URL(req.url, "http://local").searchParams.get("after");
      res.end(JSON.stringify(after ? { batch_version: 1, data: list.slice(4), next_cursor: "later", has_more: false } :
        { batch_version: 1, data: list.slice(0, 4), next_cursor: "fallback", has_more: true }));
    } else if (req.url === "/api/admin/adult-scraper/browser/batch-import") {
      let raw = "";
      for await (const chunk of req) raw += chunk;
      const data = JSON.parse(raw);
      posts.push(data);
      res.end(JSON.stringify({ batch: true, data: { media_id: data.media_id } }));
    } else res.writeHead(404).end("{}");
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const extension = path.resolve(__dirname, "../../browser-extension");
  let context;
  try {
    context = await chromium.launchPersistentContext("", {
      channel: "chromium", headless: true,
      args: ["--disable-extensions-except=" + extension, "--load-extension=" + extension],
    });
    await context.route("https://javdb.com/**", (route) => {
      const url = new URL(route.request().url());
      visits.push(url.pathname + url.search);
      if (url.pathname === "/search") {
        const code = url.searchParams.get("q");
        if (code === "TST-105" && !allow) return route.fulfill({ status: 429, contentType: "text/html; charset=utf-8", body: "<title>Too Many Requests</title><form id='challenge-form'></form>" });
        if (code === "TST-104") return route.fulfill({ contentType: "text/html; charset=utf-8", body: "<div class='movie-list'>没有结果</div>" });
        const choices = code === "TST-103" ? [[code, "candidateA"], [code, "candidateB"]] : [[code, code], [code + "9", "notExact"]];
        return route.fulfill({ contentType: "text/html; charset=utf-8", body: "<div class='movie-list'>" + choices.map(([id, href]) =>
          "<div class='item'><a href='/v/" + href + "'><div class='video-title'><strong>" + id + "</strong></div></a></div>").join("") + "</div>" });
      }
      const code = url.pathname.endsWith("-102") ? "TST-1029" : url.pathname.split("/").pop();
      return route.fulfill({ contentType: "text/html; charset=utf-8", body: "<h2 class='title'><strong>" + code + " Synthetic title</strong></h2>" +
        "<div class='movie-panel-info'><div class='panel-block'><strong>番號:</strong><span>" + code + "</span></div></div>" });
    });
    await context.route("https://www.javbus.com/**", (route) => {
      const pathname = new URL(route.request().url()).pathname;
      visits.push(pathname);
      const body = pathname === "/search/TST-104" ?
        "<div id='waterfall'><a class='movie-box' href='/TST-104'><span class='photo-info'><date>TST-104</date></span></a></div>" :
        "<h3>TST-104 Synthetic title</h3><div class='info'><p><span class='header'>識別碼:</span> <span>TST-104</span></p></div>";
      return route.fulfill({ contentType: "text/html; charset=utf-8", body });
    });
    let [worker] = context.serviceWorkers();
    worker ||= await context.waitForEvent("serviceworker");
    const extensionURL = "chrome-extension://" + new URL(worker.url()).host;
    const popup = await context.newPage();
    await popup.goto(extensionURL + "/popup.html");
    await popup.evaluate((serverUrl) => chrome.storage.local.set({ serverUrl, apiToken: "test-token", enableInlineImages: false, enableInPageBadge: false }),
      "http://127.0.0.1:" + server.address().port);
    await popup.reload();
    await popup.locator("#batchStart").click();
    await popup.getByText("来源站要求登录、验证或限制访问，已暂停。", { exact: false }).waitFor({ timeout: 30000 }).catch(async (error) => {
      console.error("Popup status:", await popup.locator("#batchStatus").textContent(), "visits:", visits, "writes:", posts.map((p) => p.media_id));
      console.error(await popup.evaluate(async () => {
        const tabs = await chrome.tabs.query({});
        return await Promise.all(tabs.filter((tab) => tab.url?.startsWith("https://javdb.com")).map(async (tab) => [
          tab.url, await chrome.tabs.sendMessage(tab.id, {type: "NOWEN_BATCH_READ", phase: "detail", source: "javdb", origin: "https://javdb.com"}, {frameId: 0}).catch((err) => err.message)
        ]));
      }));
      throw error;
    });
    assert.deepEqual(posts.map((x) => x.media_id), ["one", "fallback"]);
    assert.ok(!visits.some((x) => x.includes("candidateA") || x.includes("candidateB") || x.includes("notExact")));
    allow = true;
    await popup.reload();
    await popup.locator("#batchResume").click();
    await popup.getByText("逐部补齐结束", { exact: false }).waitFor({ timeout: 30000 });
    assert.deepEqual(posts.map((x) => x.media_id), ["one", "fallback", "later"]);
    assert.deepEqual(posts.map((x) => x.batch_revision), [0, 0, 2]);
    assert.ok(posts.every((x) => x.mode === "fill-missing" && x.batch_code === x.metadata.code));
    assert.match(await popup.locator("#batchStatus").textContent(), /已补齐 3 部，跳过 2 部，失败 0 部/);
    console.log("PASS: Chromium extension popup, two pages, exact and ambiguous candidates, independent detail validation, second source, block and resume");
  } finally {
    await context?.close();
    await new Promise((resolve) => server.close(resolve));
  }
}
main().catch((error) => { console.error(error); process.exitCode = 1; });

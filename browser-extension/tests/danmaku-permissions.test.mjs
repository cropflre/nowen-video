import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const manifest = JSON.parse(fs.readFileSync(new URL("../manifest.json", import.meta.url), "utf8"));
const extractor = fs.readFileSync(new URL("../src/danmaku-extractor.js", import.meta.url), "utf8");

test("danmaku is injected on user action, not into every Bilibili or Douban page", () => {
  assert.ok(manifest.permissions.includes("activeTab"));
  assert.ok(manifest.permissions.includes("scripting"));
  assert.ok(manifest.host_permissions.includes("https://api.bilibili.com/*"));
  assert.ok(manifest.host_permissions.includes("https://comment.bilibili.com/*"));
  assert.ok(!manifest.host_permissions.includes("https://www.bilibili.com/*"));
  assert.ok(!manifest.host_permissions.includes("https://movie.douban.com/*"));
  assert.ok(!manifest.content_scripts.some((entry) => entry.js.includes("src/danmaku-extractor.js")));
});

test("extractor refuses unrelated hosts including suffix-confusion pages", async () => {
  for (const host of ["example.org", "www.bilibili.com.example.org", "movie.douban.com.example.org"]) {
    let listener;
    const context = {
      location: { href: "https://" + host + "/video/BVfixture", hostname: host },
      document: { title: "Synthetic unrelated page" },
      chrome: { runtime: { onMessage: { addListener: (fn) => { listener = fn; } } } },
      fetch() { assert.fail("unexpected network access"); },
    };
    vm.runInNewContext(extractor, context);
    const result = await new Promise((resolve) => listener({ type: "NOWEN_EXTRACT_DANMAKU_PAGE" }, {}, resolve));
    assert.equal(result.ok, false);
    assert.equal(result.site, "unknown");
  }
});

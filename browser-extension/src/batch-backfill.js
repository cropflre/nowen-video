/* The popup only controls the queue. The extension worker owns navigation and writes. */
const NOWEN_BATCH_KEY = "nowenBackfillBatch";
const NOWEN_BATCH_ROOTS = { javdb: "https://javdb.com", javbus: "https://www.javbus.com" };
const batchSleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const batchError = (message) => Object.assign(new Error(message), { batchPause: true });
let batchRunning = false;
let batchStop = false;
let batchTab = null;
let batchControl = Promise.resolve();

// Only a complete identifier from a dedicated field is accepted; never match title substrings.
const batchCodeKey = (raw) => {
  const code = String(raw || "").normalize("NFKC").trim().toUpperCase();
  const strip = (digits) => digits.replace(/^0+(?=\d)/, "");
  const fc2 = /^FC2[-_ ]*(?:PPV[-_ ]*)?(\d{5,8})$/.exec(code);
  if (fc2) return "FC2-PPV-" + strip(fc2[1]);
  const numeric = /^(\d{6})[-_](\d{2,3})$/.exec(code);
  if (numeric) return numeric[1] + "-" + numeric[2];
  const regular = /^([A-Z]{2,10}|\d{3}[A-Z]{2,6})[-_ ]?(\d{2,6})$/.exec(code);
  return regular ? regular[1] + "-" + strip(regular[2]) : "";
};

const batchDetailURL = (source, origin, href) => {
  try {
    const url = new URL(href);
    const match = source === "javdb" ? /^\/v\/[a-z\d_-]+\/?$/i : /^\/[a-z\d]+[-_]?[a-z\d]*\d+\/?$/i;
    if (url.origin !== origin || url.username || url.password || !match.test(url.pathname)) return "";
    url.hash = "";
    url.search = "";
    return url.href;
  } catch { return ""; }
};

const batchPick = (source, origin, code, choices, next) => {
  const want = batchCodeKey(code);
  const exact = choices.filter(({ code: found }) => want && batchCodeKey(found) === want);
  const urls = new Set(exact.map(({ href }) => batchDetailURL(source, origin, href)));
  if (urls.has("") || urls.size > 1 || (urls.size && next)) return { status: "ambiguous" };
  return urls.size === 1 ? { status: "ok", url: [...urls][0] } : { status: next ? "ambiguous" : "missing" };
};

const batchReadState = async () => (await chrome.storage.local.get(NOWEN_BATCH_KEY))[NOWEN_BATCH_KEY];
const batchSave = (state) => chrome.storage.local.set({ [NOWEN_BATCH_KEY]: state });
const batchPublic = (state) => state && ({
  status: state.status, message: state.message, source: state.source, counts: state.counts, issues: state.issues,
});

const batchCheckStop = () => { if (batchStop) throw batchError("已暂停，可以从当前条目继续。"); };

const batchReadTab = async (url, phase, origin, source) => {
  batchCheckStop();
  await chrome.tabs.update(batchTab, { url }).catch(() => { throw batchError("来源标签页已关闭或无法打开。"); });
  const expires = Date.now() + 18000;
  while (Date.now() < expires) {
    batchCheckStop();
    const tab = await chrome.tabs.get(batchTab).catch(() => { throw batchError("来源标签页已关闭。"); });
    if (tab.status === "complete" && !tab.pendingUrl && tab.url !== "about:blank") {
      let current;
      try { current = new URL(tab.url); } catch {}
      if (!current || current.origin !== origin) throw batchError("来源站未能打开或跳转到其他网站，请检查浏览器连接。");
      if (phase === "detail" && current.pathname.replace(/\/$/, "") !== new URL(url).pathname.replace(/\/$/, "")) {
        throw batchError("详情页发生意外跳转，请检查登录或验证状态。");
      }
      if (phase === "search") {
        const expected = new URL(url);
        if (current.pathname.replace(/\/$/, "") !== expected.pathname.replace(/\/$/, "") ||
            current.searchParams.get("q") !== expected.searchParams.get("q")) {
          throw batchError("搜索页发生意外跳转，请检查来源站。");
        }
      }
      const reply = await chrome.tabs.sendMessage(batchTab, { type: "NOWEN_BATCH_READ", phase, source, origin }, { frameId: 0 }).catch(() => null);
      if (reply?.status === "blocked") throw batchError("来源站要求登录、验证或限制访问，已暂停。");
      if (reply?.status === "ok") return reply;
    }
    await batchSleep(750);
  }
  throw batchError("来源页未加载到可确认的数据，已暂停。请检查页面、权限或连接。");
};

const batchFetch = async (auth, endpoint, body) => {
  const response = await fetch(auth.serverUrl + "/api/admin/adult-scraper/browser/" + endpoint, {
    method: body ? "POST" : "GET",
    headers: authHeaders(auth.token, body ? { "Content-Type": "application/json" } : {}),
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(18000),
  }).catch(() => { throw batchError(body ? "提交结果未确认，已暂停。继续时会由服务端重新检查影片状态。" : "无法连接弄文影视服务，已暂停。"); });
  if ([401, 403, 429].includes(response.status)) throw batchError("弄文影视连接未授权或暂不可用，请检查设置后继续。");
  const data = await response.json().catch(() => null);
  if (response.status >= 500 || !data) throw batchError("弄文影视响应异常，已暂停。");
  return { response, data };
};

const batchRecord = (state, row, kind, message) => {
  state.counts[kind]++;
  if (kind !== "ok") state.issues = [{ code: row.code, message }, ...state.issues].slice(0, 50);
  state.index++;
};

const batchCandidates = async (state, row) => {
  for (const [source, origin] of state.providers) {
    const search = source === "javdb" ?
      origin + "/search?q=" + encodeURIComponent(row.code) + "&f=all" :
      origin + "/search/" + encodeURIComponent(row.code);
    const result = await batchReadTab(search, "search", origin, source);
    const picked = batchPick(source, origin, row.code, result.choices || [], result.next);
    if (picked.status === "missing") continue;
    if (picked.status !== "ok") return { reason: "有多个候选或无法确认唯一结果，留待人工处理。" };
    const detail = await batchReadTab(picked.url, "detail", origin, source);
    const want = batchCodeKey(row.code);
    const metadata = detail.metadata;
    if (!want || batchCodeKey(detail.idField) !== want || batchCodeKey(metadata?.code) !== want ||
        !metadata.title || metadata.source !== source) return { reason: "详情页番号不一致或字段不完整，未写入。" };
    return { metadata, source };
  }
  return { reason: "所选来源没有精确匹配。" };
};

const runBrowserBatch = async (state, auth) => {
  try {
    while (true) {
      batchCheckStop();
      if (state.index >= state.rows.length) {
        if (state.loaded && !state.more) break;
        const { response, data } = await batchFetch(auth, "status?batch=1&after=" + encodeURIComponent(state.cursor));
        if (!response.ok || data.batch_version !== 1 || !Array.isArray(data.data)) {
          throw batchError("请将弄文影视服务端更新到支持插件批量补齐的版本。");
        }
        if (data.has_more && (!data.next_cursor || data.next_cursor === state.cursor)) throw batchError("待补齐列表分页异常，已暂停。");
        state.rows = data.data;
        state.cursor = data.next_cursor;
        state.more = data.has_more;
        state.loaded = true;
        state.index = 0;
        await batchSave(state);
        continue;
      }
      const row = state.rows[state.index];
      if (!batchCodeKey(row.code)) {
        batchRecord(state, row, "skip", "没有可靠的库内番号，未搜索。");
        await batchSave(state);
        continue;
      }
      state.message = "正在补齐 " + row.code + "…";
      await batchSave(state);
      if (batchTab === null) batchTab = (await chrome.tabs.create({ url: "about:blank", active: false })).id;
      const result = await batchCandidates(state, row);
      if (!result.metadata) {
        batchRecord(state, row, "skip", result.reason);
      } else {
        const { metadata } = result;
        const { cover, short_reviews: reviews, ...fields } = metadata;
        // Only request the cover, never galleries, actor photos, video or review pages.
        const coverData = auth.enableInlineImages && /^https:\/\//i.test(cover || "") ?
          await fetchImageAsDataURI(cover) : "";
        batchCheckStop();
        const { response, data } = await batchFetch(auth, "batch-import", {
          media_id: row.media_id, batch_code: row.code, batch_revision: row.revision, mode: "fill-missing",
          metadata: { ...fields, cover: "", thumb: "", trailer: "", actor_photos: {}, extra_fanart: [] },
          short_reviews: Array.isArray(reviews) ? reviews : [],
          cover_data: coverData || undefined,
        });
        if (response.status === 409) batchRecord(state, row, "skip", "影片状态已变化或已由别的任务补齐，未重复写入。");
        else if (!response.ok || data.batch !== true || data.data?.media_id !== row.media_id) {
          if (response.ok) throw batchError("写入未确认，已暂停。继续前请检查服务端版本。");
          batchRecord(state, row, "fail", "服务端拒绝了该条回填，未确认成功。");
        } else if (cover && auth.enableInlineImages && (!coverData || !data.inline_assets?.cover_path)) {
          batchRecord(state, row, "partial", "资料已写入，封面未直传（可能已有海报）。");
        } else batchRecord(state, row, "ok");
      }
      await batchSave(state);
      await batchSleep(1000);
    }
    state.status = "done";
    state.message = "逐部补齐结束" + (state.issues.length === 50 ? "，下方显示最近 50 条未完整处理的记录。" : "。");
  } catch (error) {
    state.status = "paused";
    state.message = error.batchPause ? error.message : "任务意外中断，已保留进度，可继续。";
  } finally {
    const tab = batchTab;
    batchTab = null;
    // Keep a blocked/verification page available for manual inspection; never solve it.
    if (tab !== null && (state.status === "done" || batchStop)) await chrome.tabs.remove(tab).catch(() => {});
    if (tab !== null && state.status === "paused" && !batchStop) state.lastTab = tab;
    try { await batchSave(state); }
    finally { batchRunning = false; batchStop = false; }
  }
};

const handleBrowserBatch = async ({ action, source }) => {
  let state = await batchReadState();
  if (!batchRunning && state && ["running", "pausing"].includes(state.status)) {
    state.status = "paused";
    state.message = "浏览器或扩展后台已重启。进度已保留，点击继续。";
    await batchSave(state);
  }
  if (action === "status") return batchPublic(state);
  if (action === "pause") {
    if (batchRunning && state?.status === "running") {
      batchStop = true;
      return { ...batchPublic(state), status: "pausing", message: "正在暂停；已提交的写入会先确认结果。" };
    }
    return batchPublic(state);
  }
  if (batchRunning) return batchPublic(state);
  if (action === "finish" && state?.status === "paused") {
    state.status = "done";
    state.message = "本次补齐已结束，已写入的资料保留。";
    delete state.lastTab;
    await batchSave(state);
    return batchPublic(state);
  }
  if (action !== "start" && action !== "resume") throw new Error("不支持的批量操作");
  const auth = await getAuthSettings();
  if (!auth.token) throw new Error("请先在设置连接弄文影视，再开始补齐。");
  if (action === "start") {
    if (state?.status === "paused") return batchPublic(state);
    const modes = { both: ["javdb", "javbus"], javdb: ["javdb"], javbus: ["javbus"] };
    if (!Object.hasOwn(modes, source)) throw new Error("请选择数据源");
    const { mirrorSites } = await chrome.storage.local.get({ mirrorSites: {} });
    const providers = modes[source].map((key) => [key, mirrorSites[key]?.[0] || NOWEN_BATCH_ROOTS[key]]);
    state = { source, providers, server: auth.serverUrl, loaded: false, cursor: "", more: true, index: 0, rows: [],
      counts: { ok: 0, partial: 0, skip: 0, fail: 0 }, issues: [] };
  } else {
    if (state?.status !== "paused") return batchPublic(state);
    if (state.server !== auth.serverUrl) throw new Error("服务地址已变化，请切回原来的弄文影视服务再继续。");
    if (Number.isInteger(state.lastTab)) {
      const inspected = await chrome.tabs.get(state.lastTab).catch(() => null);
      if (inspected && state.providers.some(([, origin]) => inspected.url?.startsWith(origin + "/"))) batchTab = inspected.id;
      delete state.lastTab;
    }
  }
  state.status = "running";
  state.message = "正在读取未刮削影片…";
  await batchSave(state);
  batchRunning = true;
  void runBrowserBatch(state, auth).catch(console.error);
  return batchPublic(state);
};

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type !== "NOWEN_BATCH") return false;
  if (sender.url !== chrome.runtime.getURL("popup.html")) return false;
  const task = batchControl.then(() => handleBrowserBatch(message));
  batchControl = task.catch(() => {});
  task.then((state) => sendResponse({ ok: true, state }), (error) => sendResponse({ ok: false, error: error.message }));
  return true;
});

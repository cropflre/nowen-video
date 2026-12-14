const $ = (id) => document.getElementById(id);

let currentKind = "work"; // "work" | "idol"
let currentMetadata = null;
let currentIdol = null;
let mediaSearchTimer = null;
let mediaRequest;
let mediaQuery = "";
let mediaPage = 1;
let mediaHasMore = true;
let selectedMedia = null;
let preferredMediaId = "";
const mediaResultIDs = new Set();
let danmakuPreview = null;
let danmakuUndo = null;
let danmakuUIRevision = 0;
let idolSearchTimer = null;

const defaults = {
  serverUrl: "http://127.0.0.1:28888",
  username: "admin",
  apiToken: "",
  token: "",
  mediaId: "",
  writeMode: "fill-missing",
  enableInPageBadge: true,
  enableInlineImages: true,
};

const getEffectiveToken = () => ($("apiToken").value.trim() || defaults.apiToken || defaults.token || "").trim();

const authHeaders = (extra = {}) => {
  const tok = getEffectiveToken();
  const headers = { ...extra };
  if (tok) {
    headers.Authorization = `Bearer ${tok}`;
    if (tok.startsWith("nvext_")) headers["X-Nowen-Ext-Token"] = tok;
  }
  return headers;
};

const setStatus = (message, data) => {
  $("status").textContent = data ? `${message}\n${JSON.stringify(data, null, 2)}` : message;
};

const setConnStatus = (message, kind = "idle") => {
  const el = $("connStatus");
  el.textContent = message;
  const summary = $("connectionSummary");
  summary.textContent = kind === "ok"
    ? "已连接 Nowen Video"
    : kind === "error" ? "连接失败，请在设置中检查。" : "未连接，点击右上角「设置」。";
  summary.dataset.state = kind;
  el.className = `media-status ${kind}`;
};

const showSettings = (open) => {
  $("workView").hidden = open;
  $("settingsView").hidden = !open;
  $("openSettings").hidden = open;
  $("siteBadge").hidden = open;
  window.scrollTo(0, 0);
  (open ? $("settingsHeading") : $("openSettings")).focus();
};

const setMediaStatus =  (message, kind = "idle") => {
  const el = $("mediaStatus");
  el.textContent = message;
  el.className = `media-status ${kind}`;
};

const normalizeServerUrl = (value) => (value || defaults.serverUrl).replace(/\/+$/, "");

const saveSettings = async () => {
  const apiToken = $("apiToken").value.trim();
  defaults.apiToken = apiToken;
  await chrome.storage.local.set({
    serverUrl: normalizeServerUrl($("serverUrl").value),
    username: $("username").value.trim(),
    apiToken,
    token: defaults.token,
    mediaId: selectedMedia?.media_id || preferredMediaId,
    writeMode: $("writeMode").value || "fill-missing",
    enableInPageBadge: $("enableInPageBadge").checked,
    enableInlineImages: $("enableInlineImages").checked,
  });
};

const loadSettings = async () => {
  const stored = await chrome.storage.local.get(defaults);
  defaults.apiToken = stored.apiToken || "";
  defaults.token = stored.token || "";
  preferredMediaId = stored.mediaId || "";
  $("serverUrl").value = stored.serverUrl || defaults.serverUrl;
  $("apiToken").value = stored.apiToken || "";
  $("username").value = stored.username || defaults.username;
  $("writeMode").value = stored.writeMode || "fill-missing";
  $("enableInPageBadge").checked = stored.enableInPageBadge !== false;
  $("enableInlineImages").checked = stored.enableInlineImages !== false;
};

const activeTab = async () => {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (!tab?.id) throw new Error("没有可用的当前标签页");
  return tab;
};

const escapeHtml = (value) =>
  String(value || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#039;");

const switchTargetPanel = (kind) => {
  currentKind = kind;
  $("workTargetBox").classList.toggle("hidden", kind !== "work");
  $("idolTargetBox").classList.toggle("hidden", kind !== "idol");
};

const renderWorkSummary = (metadata) => {
  currentMetadata = metadata;
  currentIdol = null;
  switchTargetPanel("work");
  $("siteBadge").textContent = `影片 · ${metadata.source || "已读取"}`;
  $("summary").classList.remove("empty");
  $("summary").innerHTML = `
    <strong>${escapeHtml(metadata.code || "")} ${escapeHtml(metadata.title || "")}</strong>
    <dl>
      <dt>发行日</dt><dd>${escapeHtml(metadata.release_date || "-")}</dd>
      <dt>片商</dt><dd>${escapeHtml(metadata.studio || "-")}</dd>
      <dt>演员</dt><dd>${escapeHtml((metadata.actresses || []).join("、") || "-")}</dd>
      <dt>标签</dt><dd>${escapeHtml((metadata.genres || []).slice(0, 8).join("、") || "-")}</dd>
      <dt>图片</dt><dd>${metadata.cover ? "封面已识别" : "无封面"} · 剧照 ${metadata.extra_fanart?.length || 0} 张</dd>
      <dt>本次抓取短评</dt><dd>${metadata.short_reviews?.length || 0} 条${metadata.short_reviews_total ? `（源站标示 ${metadata.short_reviews_total} 条，已过滤）` : "（已过滤）"}</dd>
    </dl>
  `;
};

const renderIdolSummary = (idol) => {
  currentIdol = idol;
  currentMetadata = null;
  switchTargetPanel("idol");
  $("siteBadge").textContent = `女优 · ${idol.source || "已读取"}`;
  $("summary").classList.remove("empty");
  const sizeParts = [];
  if (idol.height_cm) sizeParts.push(`T${idol.height_cm}`);
  if (idol.bust || idol.waist || idol.hips) sizeParts.push(`B${idol.bust || "?"}-W${idol.waist || "?"}-H${idol.hips || "?"}`);
  if (idol.cup) sizeParts.push(`${idol.cup}杯`);
  $("summary").innerHTML = `
    <strong>${escapeHtml(idol.chinese_name || idol.name || "")}${idol.chinese_name && idol.chinese_name !== idol.name ? ` (${escapeHtml(idol.name)})` : ""}</strong>
    <dl>
      <dt>罗马音</dt><dd>${escapeHtml(idol.roman_name || "-")}</dd>
      <dt>生日</dt><dd>${escapeHtml(idol.birth_date || "-")}</dd>
      <dt>身材</dt><dd>${escapeHtml(sizeParts.join(" / ") || "-")}</dd>
      <dt>别名</dt><dd>${escapeHtml((idol.aliases || []).join("、") || "-")}</dd>
      <dt>头像</dt><dd>${idol.avatar_url ? "已识别（将由浏览器直传）" : "未检测到头像"}</dd>
    </dl>
  `;
};

const ensureHostPermission = async (targetUrl) => {
  if (!chrome.permissions?.request) return;
  try {
    const parsed = new URL(targetUrl);
    const originPattern = `${parsed.protocol}//${parsed.host}/*`;
    const has = await chrome.permissions.contains({ origins: [originPattern] });
    if (!has) {
      await chrome.permissions.request({ origins: [originPattern] });
    }
  } catch {
    // 忽略权限检查错误
  }
};

const testConnection = async () => {
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  await saveSettings();
  await ensureHostPermission(serverUrl);
  const tok = getEffectiveToken();
  if (!tok) {
    setConnStatus("请先粘贴后台生成的 nvext_... 令牌或使用账号密码登录", "warn");
    return;
  }
  const resp = await chrome.runtime.sendMessage({
    type: "NOWEN_PING",
    serverUrl,
    token: tok,
  });
  if (!resp?.ok) {
    setConnStatus(resp?.error || "连接失败，请检查地址与令牌", "error");
    return;
  }
  const d = resp.data || {};
  setConnStatus(
    `已连接 ${d.server_name || "Nowen Video"} · ${d.works_count ?? 0} 部作品 · ${d.idols_count ?? 0} 位女优`,
    "ok",
  );
  await Promise.all([
    $("mediaPickerPanel").hidden ? Promise.resolve() : resetMediaSearch(),
    loadLibraryIdolOptions($("idolSearch").value.trim()).catch(() => {}),
  ]);
};

const chooseMedia = (item) => {
  selectedMedia = item;
  preferredMediaId = item?.media_id || "";
  resetDanmakuControls();
  if ($("danmakuRebuild").open) readDanmakuUndoStatus();
  const label = $("mediaPickerLabel");
  label.textContent = item ? mediaOptionLabel(item) : "选择库内视频";
  label.title = label.textContent;
  for (const option of $("mediaResults").children) {
    option.setAttribute("aria-pressed", String(option.dataset.mediaId === preferredMediaId));
  }
};

const mediaOptionLabel = (item) =>
  [item.num ? "[" + item.num + "]" : "", item.title || item.file_path || item.media_id].filter(Boolean).join(" ");

const showMediaPicker = (open) => {
  $("mediaPickerToggle").setAttribute("aria-expanded", String(open));
  $("mediaPickerPanel").hidden = !open;
  if (open) {
    $("mediaSearch").focus();
    if (mediaPage === 1 && !mediaRequest && !mediaSearchTimer) resetMediaSearch();
  } else {
    $("mediaPickerToggle").focus();
  }
};

const cancelMediaSearch = () => {
  clearTimeout(mediaSearchTimer);
  mediaSearchTimer = null;
  mediaRequest?.abort();
  mediaRequest = null;
  mediaPage = 1;
  mediaHasMore = true;
  mediaResultIDs.clear();
  $("mediaResults").replaceChildren();
  $("mediaLoadMore").hidden = true;
  $("mediaLoadMore").disabled = false;
};

const resetMediaSearch = (delay = 0) => {
  cancelMediaSearch();
  mediaQuery = $("mediaSearch").value.trim();
  if (!delay) return loadMediaPage();
  $("mediaPickerStatus").textContent = "搜索中…";
  mediaSearchTimer = setTimeout(() => {
    mediaSearchTimer = null;
    if (!$("mediaPickerPanel").hidden) loadMediaPage();
  }, delay);
};

const loadMediaPage = async () => {
  if (mediaRequest || !mediaHasMore || $("mediaPickerPanel").hidden) return;
  if (!getEffectiveToken()) {
    $("mediaPickerStatus").textContent = "请先在设置中连接 Nowen Video。";
    return;
  }
  const request = new AbortController();
  mediaRequest = request;
  const more = $("mediaLoadMore");
  const status = $("mediaPickerStatus");
  more.disabled = true;
  status.textContent = mediaPage === 1 ? "搜索中…" : "正在加载更多…";
  try {
    const serverUrl = normalizeServerUrl($("serverUrl").value);
    const params = new URLSearchParams({ q: mediaQuery, page: String(mediaPage), page_size: "24" });
    const response = await fetch(serverUrl + "/api/admin/adult-scraper/browser/status?" + params,
      { headers: authHeaders(), signal: request.signal });
    const body = await response.json().catch(() => ({}));
    if (mediaRequest !== request) return;
    if (!response.ok) throw new Error(body.error || "读取库内媒体失败 HTTP " + response.status);
    for (const item of Array.isArray(body.data) ? body.data : []) {
      if (!item.media_id || mediaResultIDs.has(item.media_id)) continue;
      mediaResultIDs.add(item.media_id);
      const option = document.createElement("button");
      option.type = "button";
      option.className = "media-picker-option";
      option.dataset.mediaId = item.media_id;
      option.textContent = mediaOptionLabel(item);
      option.title = option.textContent;
      option.setAttribute("aria-pressed", String(item.media_id === selectedMedia?.media_id));
      option.addEventListener("click", () => {
        chooseMedia(item);
        showMediaPicker(false);
        saveSettings().catch(() => {});
      });
      $("mediaResults").append(option);
      if (!selectedMedia && preferredMediaId === item.media_id) chooseMedia(item);
    }
    mediaHasMore = body.has_more === true;
    mediaPage += 1;
    more.textContent = "加载更多";
    more.hidden = !mediaHasMore;
    status.textContent = mediaResultIDs.size ? "" : "没有找到匹配视频。";
  } catch (error) {
    if (mediaRequest !== request) return;
    status.textContent = error.message || "加载失败";
    more.textContent = "重试加载";
    more.hidden = false;
  } finally {
    if (mediaRequest === request) {
      mediaRequest = null;
      more.disabled = false;
    }
  }
};


const loadLibraryIdolOptions = async (query = "") => {
  if (!getEffectiveToken()) return;
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  const response = await fetch(
    `${serverUrl}/api/admin/adult-scraper/browser/idols?q=${encodeURIComponent(query)}`,
    { headers: authHeaders() },
  );
  const body = await response.json().catch(() => ({}));
  if (!response.ok) return;
  const items = Array.isArray(body.data) ? body.data : [];
  const select = $("idolSelect");
  select.innerHTML = "";
  const autoOpt = document.createElement("option");
  autoOpt.value = "";
  autoOpt.textContent = items.length > 0 ? `自动按姓名匹配（找到 ${items.length} 位候选）` : "自动按姓名 / 别名匹配";
  select.appendChild(autoOpt);
  items.forEach((item) => {
    const opt = document.createElement("option");
    opt.value = item.person_id || "";
    const zh = item.chinese_name && item.chinese_name !== item.name ? ` (${item.chinese_name})` : "";
    const cup = item.cup ? ` · ${item.cup}杯` : "";
    opt.textContent = `${item.name}${zh}${cup} [${item.work_count || 0}部]`;
    select.appendChild(opt);
  });
  if (items.length === 1 && items[0].person_id) {
    select.value = items[0].person_id;
  }
};

const checkCodeOwned = async (code) => {
  if (!code || !getEffectiveToken()) return;
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  const response = await fetch(
    `${serverUrl}/api/admin/adult-scraper/browser/status?code=${encodeURIComponent(code)}`,
    { headers: authHeaders() },
  );
  const body = await response.json().catch(() => ({}));
  if (!response.ok) return;
  const data = body.data || {};
  if (data.owned) {
    setMediaStatus(`✓ 库内已拥有 ${data.code}（${data.count} 部作品记录）`, "ok");
  } else {
    setMediaStatus(`库内尚未收录 ${data.code || code}，可选择目标视频回填`, "warn");
  }
};

const login = async () => {
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  const username = $("username").value.trim();
  const password = $("password").value;
  if (!username || !password) throw new Error("请输入管理员用户名和密码");
  await ensureHostPermission(serverUrl);

  const response = await fetch(`${serverUrl}/api/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(body.error || `登录失败 HTTP ${response.status}`);
  defaults.token = body.token || body.data?.token || "";
  if (!defaults.token) throw new Error("登录响应中没有 token");
  await saveSettings();
  $("password").value = "";
  $("settingsStatus").textContent = "已通过管理员账号登录 Nowen Video。";
  await testConnection();
};

const extractCurrentPage = async () => {
  resetDanmakuControls();
  setStatus("正在读取当前页面与全部短评（JavDB 多页短评将自动翻页抓取）...");
  const tab = await activeTab();
  let response = null;
  try {
    response = await chrome.tabs.sendMessage(tab.id, { type: "NOWEN_EXTRACT_PAGE" });
  } catch {
    // 若用户位于自定义代理/镜像域名，按需动态注入 content.js
    if (chrome.scripting?.executeScript) {
      await chrome.scripting.executeScript({
        target: { tabId: tab.id },
        files: ["src/mirrors.js", "src/content.js"],
      });
      response = await chrome.tabs.sendMessage(tab.id, { type: "NOWEN_EXTRACT_PAGE" });
    } else {
      throw new Error("请刷新目标网页后再点击「读取当前页」");
    }
  }
  if (!response?.ok) throw new Error(response?.error || "读取当前页失败");
  await saveSettings();

  if (response.kind === "idol" && response.idol) {
    renderIdolSummary(response.idol);
    const q = response.idol.name || response.idol.chinese_name || "";
    $("idolSearch").value = q;
    await loadLibraryIdolOptions(q).catch(() => {});
    setStatus("已提取女优档案，点击「一键回填女优档案与头像」即可推送到 Nowen（无需服务端翻墙）。");
    return;
  }

  renderWorkSummary(response.metadata);
  setStatus("已提取影片元数据，可预览差异或直接回填（含浏览器封面直传）。");
  if (response.metadata?.code) {
    $("mediaSearch").value = response.metadata.code;
    chooseMedia(null);
    cancelMediaSearch();
    if (!$("mediaPickerPanel").hidden) await resetMediaSearch();
    await checkCodeOwned(response.metadata.code).catch(() => {});
  }
};

const resetDanmakuControls = (resetUndo = true) => {
  danmakuUIRevision += 1;
  danmakuPreview = null;
  $("danmakuRebuildPlan").hidden = true;
  $("danmakuPartial").checked = false;
  $("danmakuRebuildStatus").textContent = "";
  if (resetUndo) setDanmakuUndo("", "");
};

const setDanmakuUndo = (mediaID, undoID) => {
  danmakuUndo = undoID ? { mediaID, undoID } : null;
  $("danmakuRebuildUndo").hidden = !danmakuUndo;
};

const danmakuRequest = async (data, url = normalizeServerUrl($("serverUrl").value)) => {
  if (!getEffectiveToken()) throw new Error("请先在设置中连接 Nowen Video。");
  const response = await fetch(url + "/api/admin/adult-scraper/browser/danmaku-rebuild", {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify(data),
  });
  const result = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(result.error || (response.status === 404
    ? "当前服务端未启用弹幕重建，请先更新服务端。"
    : "弹幕操作失败 HTTP " + response.status));
  return result.data || {};
};

const readDanmakuUndoStatus = async () => {
  const mediaID = selectedMedia?.media_id;
  if (!mediaID || !getEffectiveToken()) return;
  const revision = danmakuUIRevision;
  try {
    const data = await danmakuRequest({ action: "status", media_id: mediaID });
    if (revision === danmakuUIRevision && mediaID === selectedMedia?.media_id) {
      setDanmakuUndo(mediaID, data.undo_id);
    }
  } catch {
    // 老服务端仍可使用普通回填；点击预览时再提示版本。
  }
};

const previewDanmakuRebuild = async () => {
  if (!selectedMedia) throw new Error("请先选择要重建的库内视频。");
  if (currentMetadata?.source !== "javdb") throw new Error("请先读取对应的 JavDB 影片详情页。");
  const revision = danmakuUIRevision;
  const payload = {
    media_id: selectedMedia.media_id,
    code: currentMetadata.code,
    short_reviews: currentMetadata.short_reviews || [],
    source_total: currentMetadata.short_reviews_total || 0,
  };
  const url = normalizeServerUrl($("serverUrl").value);
  const data = await danmakuRequest({ ...payload, action: "preview" }, url);
  if (revision !== danmakuUIRevision) return;
  danmakuPreview = { payload, data, url };
  $("danmakuRebuildCounts").textContent = "新增 " + data.added + " · 更新 " + data.updated +
  " · 内容不变 " + data.unchanged + " · 移除 " + data.removed +
  (data.incomplete ? "。本次可用 " + data.incoming + " 条" +
    (payload.source_total ? "，源站标示 " + payload.source_total + " 条。" : "，源站总数不明。") : "");
  $("danmakuPartialLabel").hidden = !data.incomplete;
  $("danmakuRebuildApply").disabled = Boolean(data.incomplete);
  $("danmakuRebuildPlan").hidden = false;
};

const applyDanmakuRebuild = async () => {
  const preview = danmakuPreview;
  if (!preview || preview.payload.media_id !== selectedMedia?.media_id ||
      preview.url !== normalizeServerUrl($("serverUrl").value)) throw new Error("目标已变化，请重新预览。");
  const ack = $("danmakuPartial").checked;
  if (preview.data.incomplete && !ack) throw new Error("请先确认接受不完整的抓取结果。");
  const revision = danmakuUIRevision;
  const data = await danmakuRequest({
    ...preview.payload, action: "apply", preview_key: preview.data.preview_key, confirm: true, ack_partial: ack,
  }, preview.url);
  if (revision !== danmakuUIRevision) return;
  resetDanmakuControls(false);
  setDanmakuUndo(preview.payload.media_id, data.undo_id);
  $("danmakuRebuildStatus").textContent = "已重建 " + data.incoming + " 条 JavDB 弹幕。刷新播放页查看。";
};

const undoDanmakuRebuild = async () => {
  const undo = danmakuUndo;
  if (!undo || undo.mediaID !== selectedMedia?.media_id) throw new Error("没有可撤销的重建。");
  const revision = danmakuUIRevision;
  const data = await danmakuRequest({ action: "undo", media_id: undo.mediaID, undo_id: undo.undoID });
  if (revision !== danmakuUIRevision) return;
  resetDanmakuControls();
  $("danmakuRebuildStatus").textContent = "已恢复重建前的 " + data.restored + " 条 JavDB 弹幕。";
};

const submitWorkImport = async (previewOnly) => {
  if (!currentMetadata) throw new Error("请先读取影片详情页");
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  const mediaId = selectedMedia?.media_id || "";
  const importToken = $("importToken").value.trim();
  const writeMode = $("writeMode").value || "fill-missing";
  if (!mediaId && !importToken) throw new Error("请先选择库内目标视频，或在「设置」中输入单次回填令牌");
  if (!getEffectiveToken()) throw new Error("请先在「设置」中配置 API 令牌或登录");

  await saveSettings();
  let inline = { cover_data: "", sample_data: [], actor_photo_data: {} };
  if (!previewOnly && $("enableInlineImages").checked) {
    setStatus("正在由浏览器直接抓取封面与剧照（免服务端代理）...");
    const fetched = await chrome.runtime.sendMessage({
      type: "NOWEN_FETCH_INLINE_ASSETS",
      kind: "work",
      metadata: currentMetadata,
    });
    if (fetched?.ok) inline = fetched;
  }

  const response = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/import`, {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify({
      media_id: mediaId || undefined,
      import_token: importToken || undefined,
      preview_only: previewOnly,
      mode: writeMode,
      metadata: currentMetadata,
      short_reviews: Array.isArray(currentMetadata.short_reviews) ? currentMetadata.short_reviews : undefined,
      cover_data: !previewOnly && inline.cover_data ? inline.cover_data : undefined,
      sample_data: !previewOnly && inline.sample_data?.length ? inline.sample_data : undefined,
      actor_photo_data:
        !previewOnly && inline.actor_photo_data && Object.keys(inline.actor_photo_data).length
          ? inline.actor_photo_data
          : undefined,
    }),
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(body.error || `请求失败 HTTP ${response.status}`);

  if (previewOnly) {
    const diffs = body.data?.diffs || [];
    const summary = diffs.map((d) => `${d.field}: ${d.will_apply ? "将写入" : d.locked ? "已锁定" : "跳过"} -> ${d.after}`);
    setStatus(`预览完成（${diffs.length} 项字段差异）：`, summary);
  } else {
    setStatus(`已回填。本次写入或更新 ${body.danmaku_imported || 0} 条短评，其他历史弹幕保留。`, {
      work_id: body.data?.work_id,
      canonical_code: body.data?.canonical_code,
      inline_assets: body.inline_assets || undefined,
    });
    if (currentMetadata?.code) {
      await checkCodeOwned(currentMetadata.code).catch(() => {});
    }
  }
};

const submitIdolImport = async () => {
  if (!currentIdol) throw new Error("请先读取女优详情页");
  const serverUrl = normalizeServerUrl($("serverUrl").value);
  if (!getEffectiveToken()) throw new Error("请先在「设置」中配置 API 令牌或登录");
  await saveSettings();

  let avatarData = "";
  if ($("enableInlineImages").checked && currentIdol.avatar_url) {
    setStatus("正在由浏览器直接抓取女优高清头像...");
    const fetched = await chrome.runtime.sendMessage({
      type: "NOWEN_FETCH_INLINE_ASSETS",
      kind: "idol",
      avatar_url: currentIdol.avatar_url,
    });
    if (fetched?.ok && fetched.avatar_data) avatarData = fetched.avatar_data;
  }

  const response = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/import-idol`, {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify({
      ...currentIdol,
      person_id: $("idolSelect").value.trim() || undefined,
      avatar_data: avatarData || undefined,
      mode: $("writeMode").value || "fill-missing",
    }),
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(body.error || `女优回填失败 HTTP ${response.status}`);
  setStatus("已成功回填女优档案到 Nowen Video！", body.data || {});
};

const run = async (button, task, errorTarget = setStatus) => {
  const oldText = button.textContent;
  button.disabled = true;
  button.textContent = "处理中...";
  try {
    await task();
  } catch (error) {
    errorTarget(error.message || String(error));
  } finally {
    button.disabled = false;
    button.textContent = oldText;
  }
};

const setMirrorStatus = (message, state = "") => {
  $("mirrorStatus").textContent = message;
  $("mirrorStatus").dataset.state = state;
};

const loadMirrorFields = async () => {
  const { mirrorSites } = await chrome.storage.local.get({ mirrorSites: {} });
  for (const [source, name] of Object.entries(NowenMirrors.sources)) {
    const label = document.createElement("label");
    label.textContent = name;
    const field = document.createElement("textarea");
    field.id = "mirror-" + source;
    field.rows = 2;
    field.spellcheck = false;
    field.placeholder = "mirror.example.com";
    field.value = (mirrorSites[source] || []).join("\n");
    label.append(field);
    $("mirrorFields").append(label);
  }
};

const saveMirrorSites = async () => {
  const inputs = Object.fromEntries(Object.keys(NowenMirrors.sources).map(
    (source) => [source, $("mirror-" + source).value],
  ));
  const { sites, matches } = NowenMirrors.parse(inputs);
  if (matches.length && !(await chrome.permissions.request({ origins: matches }))) {
    throw new Error("未获得镜像站点访问权限，原配置未改动。");
  }
  const id = "nowen-custom-mirrors";
  const [existing] = await chrome.scripting.getRegisteredContentScripts({ ids: [id] });
  if (matches.length) {
    const script = {
      id, matches, js: ["src/mirrors.js", "src/mirror-entry.js", "src/content.js"],
      runAt: "document_idle", persistAcrossSessions: true,
    };
    if (existing) await chrome.scripting.updateContentScripts([script]);
    else await chrome.scripting.registerContentScripts([script]);
  } else if (existing) {
    await chrome.scripting.unregisterContentScripts({ ids: [id] });
  }
  await chrome.storage.local.set({ mirrorSites: sites });
  for (const source of Object.keys(NowenMirrors.sources)) {
    $("mirror-" + source).value = (sites[source] || []).join("\n");
  }
  setMirrorStatus(matches.length ? "已保存。刷新镜像页后即可使用。" : "已清空自定义镜像，内置站点不受影响。", "ok");
};

document.addEventListener("DOMContentLoaded", async () => {
  await loadSettings();
  await loadMirrorFields().catch((error) => setMirrorStatus(error.message, "error"));
  $("saveMirrors").addEventListener("click", () => {
    setMirrorStatus("");
    run($("saveMirrors"), saveMirrorSites, (message) => setMirrorStatus(message, "error"));
  });
  $("openSettings").addEventListener("click", () => showSettings(true));
  $("backToWork").addEventListener("click", () => showSettings(false));
  $("openTokenPageLink").addEventListener("click", (e) => {
    e.preventDefault();
    const serverUrl = normalizeServerUrl($("serverUrl").value);
    chrome.tabs.create({ url: `${serverUrl}/admin#ai` });
  });
  const runSettingsAction = (id, task) => {
    $("settingsStatus").textContent = "";
    return run($(id), task, (message) => setConnStatus(message, "error"));
  };
  $("testConnBtn").addEventListener("click", () => runSettingsAction("testConnBtn", testConnection));
  $("loginBtn").addEventListener("click", () => runSettingsAction("loginBtn", login));
  $("extractBtn").addEventListener("click", () => run($("extractBtn"), extractCurrentPage));
  $("previewBtn").addEventListener("click", () => run($("previewBtn"), () => submitWorkImport(true)));
  $("importBtn").addEventListener("click", () => run($("importBtn"), () => submitWorkImport(false)));
  $("importIdolBtn").addEventListener("click", () => run($("importIdolBtn"), submitIdolImport));
  const danmakuAction = (id, action) => {
    const revision = danmakuUIRevision;
    return run($(id), async () => {
      try { await action(); }
      catch (error) {
        if (revision === danmakuUIRevision) {
          $("danmakuRebuildStatus").textContent = error.message || String(error);
        }
      }
    });
  };
  $("danmakuRebuild").addEventListener("toggle", () => {
    if ($("danmakuRebuild").open) readDanmakuUndoStatus();
    else resetDanmakuControls(false);
  });
  $("danmakuRebuildPreview").addEventListener("click", () => {
    resetDanmakuControls(false);
    danmakuAction("danmakuRebuildPreview", previewDanmakuRebuild);
  });
  $("danmakuRebuildApply").addEventListener("click", () => danmakuAction("danmakuRebuildApply", applyDanmakuRebuild));
  $("danmakuRebuildUndo").addEventListener("click", () => danmakuAction("danmakuRebuildUndo", undoDanmakuRebuild));
  $("danmakuRebuildCancel").addEventListener("click", () => resetDanmakuControls(false));
  $("danmakuPartial").addEventListener("change", () => {
    $("danmakuRebuildApply").disabled = Boolean(danmakuPreview?.data.incomplete && !$("danmakuPartial").checked);
  });

  ["serverUrl", "apiToken", "username", "writeMode", "enableInPageBadge", "enableInlineImages"].forEach(
    (id) => $(id).addEventListener("change", saveSettings),
  );

  $("mediaPickerToggle").addEventListener("click", () => showMediaPicker($("mediaPickerPanel").hidden));
  $("mediaSearch").addEventListener("input", (event) => {
    if (!event.isComposing) resetMediaSearch(250);
  });
  $("mediaSearch").addEventListener("compositionend", () => resetMediaSearch(250));
  $("mediaLoadMore").addEventListener("click", loadMediaPage);
  $("mediaResults").addEventListener("scroll", (event) => {
    const list = event.currentTarget;
    if (list.scrollHeight - list.scrollTop - list.clientHeight < 64) loadMediaPage();
  }, { passive: true });
  $("mediaPickerPanel").addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    showMediaPicker(false);
  });
  $("serverUrl").addEventListener("change", () => {
    chooseMedia(null);
    cancelMediaSearch();
    saveSettings().catch(() => {});
  });

  $("idolSearch").addEventListener("input", () => {
    clearTimeout(idolSearchTimer);
    idolSearchTimer = setTimeout(() => {
      loadLibraryIdolOptions($("idolSearch").value.trim()).catch(() => {});
    }, 300);
  });

  if (getEffectiveToken()) {
    $("connectionSummary").textContent = "正在检查连接…";
    testConnection().catch((error) => setConnStatus(error.message || String(error), "error"));
  }
});

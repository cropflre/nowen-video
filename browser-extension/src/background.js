importScripts("batch-backfill.js");

const MAX_INLINE_IMAGE_BYTES = 6 * 1024 * 1024;

const normalizeServerUrl = (value) => (value || "http://127.0.0.1:28888").replace(/\/+$/, "");

const getAuthSettings = async () => {
  const stored = await chrome.storage.local.get({
    serverUrl: "http://127.0.0.1:28888",
    apiToken: "",
    token: "",
    writeMode: "fill-missing",
    enableInPageBadge: true,
    enableInlineImages: true,
  });
  const effectiveToken = (stored.apiToken || stored.token || "").trim();
  return {
    serverUrl: normalizeServerUrl(stored.serverUrl),
    apiToken: (stored.apiToken || "").trim(),
    token: effectiveToken,
    writeMode: stored.writeMode || "fill-missing",
    enableInPageBadge: stored.enableInPageBadge !== false,
    enableInlineImages: stored.enableInlineImages !== false,
  };
};

const authHeaders = (token, extra = {}) => {
  const headers = { ...extra };
  if (token) {
    headers.Authorization = `Bearer ${token}`;
    if (token.startsWith("nvext_")) {
      headers["X-Nowen-Ext-Token"] = token;
    }
  }
  return headers;
};

const arrayBufferToBase64 = (buffer) => {
  const bytes = new Uint8Array(buffer);
  const chunkSize = 0x8000;
  let binary = "";
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode.apply(null, bytes.subarray(i, i + chunkSize));
  }
  return btoa(binary);
};

// 在浏览器扩展侧直接拉取图片并转成 DataURI，避免服务端在无 VPN 环境下无法下载封面/头像
const fetchImageAsDataURI = async (imageUrl) => {
  if (!imageUrl || typeof imageUrl !== "string") return "";
  if (imageUrl.startsWith("data:image/")) return imageUrl;
  if (!/^https?:\/\//i.test(imageUrl)) return "";
  try {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 12000);
    const res = await fetch(imageUrl, {
      credentials: "include",
      signal: controller.signal,
    }).finally(() => clearTimeout(timer));
    if (!res.ok) return "";
    const contentType = (res.headers.get("content-type") || "image/jpeg").split(";")[0].trim().toLowerCase();
    if (!contentType.startsWith("image/") && !contentType.includes("octet-stream")) return "";
    const buf = await res.arrayBuffer();
    if (!buf || buf.byteLength === 0 || buf.byteLength > MAX_INLINE_IMAGE_BYTES) return "";
    const mime = contentType.startsWith("image/") ? contentType : "image/jpeg";
    return `data:${mime};base64,${arrayBufferToBase64(buf)}`;
  } catch {
    return "";
  }
};

const collectInlineWorkAssets = async (metadata) => {
  const result = { cover_data: "", sample_data: [], actor_photo_data: {} };
  if (!metadata) return result;
  if (metadata.cover) {
    result.cover_data = await fetchImageAsDataURI(metadata.cover);
  }
  const samples = Array.isArray(metadata.extra_fanart) ? metadata.extra_fanart.slice(0, 6) : [];
  if (samples.length > 0) {
    const fetched = await Promise.all(samples.map((u) => fetchImageAsDataURI(u)));
    result.sample_data = fetched.filter(Boolean);
  }
  const actorPhotos = metadata.actor_photos && typeof metadata.actor_photos === "object"
    ? Object.entries(metadata.actor_photos).slice(0, 4)
    : [];
  if (actorPhotos.length > 0) {
    await Promise.all(
      actorPhotos.map(async ([name, url]) => {
        const data = await fetchImageAsDataURI(url);
        if (data) result.actor_photo_data[name] = data;
      }),
    );
  }
  return result;
};

// Old servers signal ownership from their catalog; verify a real library entry before showing it on LTX.
const normalizeLtxLookup = (value) => {
  const code = String(value || "").normalize("NFKC").trim().toUpperCase();
  const fc2 = /^FC2[-_ ]*(?:PPV[-_ ]*)?(\d{5,8})$/.exec(code);
  if (fc2) return "FC2-PPV-" + fc2[1].replace(/^0+(?=\d)/, "");
  const normal = /^([A-Z]{2,10}|\d{3}[A-Z]{2,6})[-_ ]?(\d{2,6})$/.exec(code);
  if (normal) return normal[1] + "-" + normal[2].replace(/^0+(?=\d)/, "");
  return /^\d{6}[-_]\d{2,3}$/.test(code) ? code.replace("_", "-") : "";
};

const verifyLegacyLtxOwned = async (serverUrl, token, codes, entries) => {
  const confirmed = {};
  const candidates = codes.filter((code) => entries[code]?.owned === true);
  const verify = async (code) => {
    const key = normalizeLtxLookup(code);
    if (!key) return;
    const response = await fetch(serverUrl + "/api/admin/adult-scraper/browser/status?q=" + encodeURIComponent(code) + "&page_size=50", {
      headers: authHeaders(token), signal: AbortSignal.timeout(6000),
    });
    if (!response.ok) throw new Error("片库连接验证失败");
    const body = await response.json();
    if (!Array.isArray(body?.data)) throw new Error("服务端未返回库内影片");
    // A catalog hit alone, an unrelated title or a number substring is never sufficient.
    const match = body.data.find((item) => typeof item.media_id === "string" && item.media_id &&
      typeof item.file_path === "string" && item.file_path && normalizeLtxLookup(item.num) === key);
    if (match) confirmed[code] = { owned: true };
  };
  // Requests go only to the configured Nowen server and are limited to confirmed catalog candidates.
  for (let index = 0; index < candidates.length; index += 4) {
    await Promise.all(candidates.slice(index, index + 4).map(verify));
  }
  return confirmed;
};

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type === "NOWEN_PING") {
    (async () => {
      try {
        const settings = await getAuthSettings();
        const serverUrl = normalizeServerUrl(message.serverUrl || settings.serverUrl);
        const token = (message.token || settings.token || "").trim();
        if (!token) {
          sendResponse({ ok: false, error: "请先填入扩展 API 令牌或登录管理员账号" });
          return;
        }
        const res = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/ping`, {
          headers: authHeaders(token),
        });
        const body = await res.json().catch(() => ({}));
        if (!res.ok) {
          sendResponse({ ok: false, status: res.status, error: body?.error || `连接失败 HTTP ${res.status}` });
          return;
        }
        sendResponse({ ok: true, data: body?.data || {} });
      } catch (err) {
        sendResponse({ ok: false, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_CHECK_OWNED") {
    (async () => {
      try {
        const { serverUrl, token, enableInPageBadge } = await getAuthSettings();
        if (!enableInPageBadge || !token || !message.code) {
          sendResponse({ ok: true, enabled: enableInPageBadge && Boolean(token), owned: false });
          return;
        }
        const res = await fetch(
          `${serverUrl}/api/admin/adult-scraper/browser/status?code=${encodeURIComponent(message.code)}`,
          { headers: authHeaders(token) },
        );
        if (!res.ok) {
          sendResponse({ ok: false, owned: false, status: res.status });
          return;
        }
        const body = await res.json().catch(() => ({}));
        sendResponse({
          ok: true,
          enabled: true,
          owned: Boolean(body?.data?.owned),
          count: Number(body?.data?.count || 0),
          code: body?.data?.code || message.code,
        });
      } catch (err) {
        sendResponse({ ok: false, owned: false, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_CHECK_OWNED_BATCH") {
    (async () => {
      try {
        const { serverUrl, token, enableInPageBadge } = await getAuthSettings();
        const codes = Array.isArray(message.codes) ? message.codes.filter(Boolean).slice(0, 200) : [];
        if (!enableInPageBadge || !token || codes.length === 0) {
          sendResponse({ ok: true, enabled: enableInPageBadge && Boolean(token), owned: {} });
          return;
        }
        const ltx = sender.origin === "https://ltxlib.dpdns.org";
        const res = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/owned-batch`, {
          method: "POST",
          headers: authHeaders(token, { "Content-Type": "application/json" }),
          body: JSON.stringify(ltx ? { codes, live_only: true } : { codes }),
        });
        if (!res.ok) {
          sendResponse({ ok: false, owned: {}, status: res.status });
          return;
        }
        const body = await res.json().catch(() => ({}));
        const entries = body?.data?.owned || {};
        const owned = !ltx ? entries : body?.data?.live_only === true
          ? Object.fromEntries(codes.filter((code) => entries[code]?.owned === true).map((code) => [code, { owned: true }]))
          : await verifyLegacyLtxOwned(serverUrl, token, codes, entries);
        sendResponse({ ok: true, enabled: true, owned });
      } catch (err) {
        sendResponse({ ok: false, owned: {}, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_FETCH_INLINE_ASSETS") {
    (async () => {
      try {
        if (message.kind === "idol") {
          const avatar_data = await fetchImageAsDataURI(message.avatar_url || "");
          sendResponse({ ok: true, avatar_data });
        } else {
          const assets = await collectInlineWorkAssets(message.metadata);
          sendResponse({ ok: true, ...assets });
        }
      } catch (err) {
        sendResponse({ ok: false, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_QUICK_BACKFILL") {
    (async () => {
      try {
        const { serverUrl, token, writeMode, enableInlineImages } = await getAuthSettings();
        if (!token) {
          sendResponse({ ok: false, needLogin: true, error: "请先点击扩展图标填入 API 令牌或登录 Nowen Video" });
          return;
        }
        const metadata = message.metadata || {};
        if (!metadata.code) {
          sendResponse({ ok: false, error: "当前页面未识别到有效番号" });
          return;
        }
        const searchRes = await fetch(
          `${serverUrl}/api/admin/adult-scraper/browser/status?q=${encodeURIComponent(metadata.code)}`,
          { headers: authHeaders(token) },
        );
        const searchBody = await searchRes.json().catch(() => ({}));
        const items = Array.isArray(searchBody?.data) ? searchBody.data : [];
        if (items.length === 0) {
          sendResponse({
            ok: false,
            notFound: true,
            error: `媒体库中未找到番号 ${metadata.code}，请先扫描目录或打开扩展弹窗手动选择目标视频`,
          });
          return;
        }
        const target = items[0];
        let inline = { cover_data: "", sample_data: [], actor_photo_data: {} };
        if (enableInlineImages) {
          inline = await collectInlineWorkAssets(metadata);
        }
        const importRes = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/import`, {
          method: "POST",
          headers: authHeaders(token, { "Content-Type": "application/json" }),
          body: JSON.stringify({
            media_id: target.media_id,
            mode: writeMode,
            metadata,
            short_reviews: Array.isArray(metadata.short_reviews) ? metadata.short_reviews : undefined,
            cover_data: inline.cover_data || undefined,
            sample_data: inline.sample_data.length > 0 ? inline.sample_data : undefined,
            actor_photo_data: Object.keys(inline.actor_photo_data).length > 0 ? inline.actor_photo_data : undefined,
          }),
        });
        const importBody = await importRes.json().catch(() => ({}));
        if (!importRes.ok) {
          sendResponse({ ok: false, error: importBody?.error || `回填失败 HTTP ${importRes.status}` });
          return;
        }
        const danmakuCount = Number(importBody?.danmaku_imported || 0);
        const extras = [];
        if (inline.cover_data) extras.push("含封面直传");
        if (danmakuCount > 0) extras.push(`导入 ${danmakuCount} 条弹幕`);
        sendResponse({
          ok: true,
          media_id: target.media_id,
          code: metadata.code,
          cover_transferred: Boolean(inline.cover_data),
          danmaku_imported: danmakuCount,
          message: `已成功回填 ${metadata.code}${extras.length ? `（${extras.join(" · ")}）` : ""}`,
        });
      } catch (err) {
        sendResponse({ ok: false, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_QUICK_BACKFILL_IDOL") {
    (async () => {
      try {
        const { serverUrl, token, writeMode, enableInlineImages } = await getAuthSettings();
        if (!token) {
          sendResponse({ ok: false, needLogin: true, error: "请先点击扩展图标填入 API 令牌或登录 Nowen Video" });
          return;
        }
        const idol = { ...(message.idol || {}) };
        if (!idol.name && !idol.japanese_name && !idol.chinese_name) {
          sendResponse({ ok: false, error: "当前页面未识别到有效女优姓名" });
          return;
        }
        let avatarData = idol.avatar_data || "";
        if (!avatarData && enableInlineImages && idol.avatar_url) {
          avatarData = await fetchImageAsDataURI(idol.avatar_url);
        }
        const importRes = await fetch(`${serverUrl}/api/admin/adult-scraper/browser/import-idol`, {
          method: "POST",
          headers: authHeaders(token, { "Content-Type": "application/json" }),
          body: JSON.stringify({
            ...idol,
            avatar_data: avatarData || undefined,
            mode: message.mode || writeMode,
          }),
        });
        const importBody = await importRes.json().catch(() => ({}));
        if (!importRes.ok) {
          sendResponse({ ok: false, error: importBody?.error || `女优回填失败 HTTP ${importRes.status}` });
          return;
        }
        const d = importBody?.data || {};
        sendResponse({
          ok: true,
          data: d,
          avatar_transferred: Boolean(d.avatar_saved),
          message: `已回填 ${d.chinese_name || d.name || idol.name}${d.cup ? ` · ${d.cup}杯` : ""}${d.avatar_saved ? " · 头像已同步" : ""}`,
        });
      } catch (err) {
        sendResponse({ ok: false, error: err?.message || String(err) });
      }
    })();
    return true;
  }

  if (message?.type === "NOWEN_FETCH_BILIBILI_XML") {
    (async () => {
      const cid = String(message.cid || "").trim();
      if (!/^\d+$/.test(cid)) {
        sendResponse({ ok: false, error: "无效的 B站 cid" });
        return;
      }
      const urls = [
        `https://comment.bilibili.com/${cid}.xml`,
        `https://api.bilibili.com/x/v1/dm/list.so?oid=${cid}`,
      ];
      let lastErr = "拉取 B站弹幕失败";
      for (const u of urls) {
        try {
          const resp = await fetch(u, { credentials: "include" });
          if (!resp.ok) {
            lastErr = `B站返回 HTTP ${resp.status}`;
            continue;
          }
          const xml = await resp.text();
          if (xml && xml.includes("<d ")) {
            const count = (xml.match(/<d\s+p=/g) || []).length;
            sendResponse({ ok: true, xml, count });
            return;
          }
        } catch (err) {
          lastErr = err?.message || String(err);
        }
      }
      sendResponse({ ok: false, error: lastErr });
    })();
    return true;
  }

  return false;
});

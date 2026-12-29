(() => {
  const byId = (id) => document.getElementById(id);

  let extractedPayload = null;

  const setDmStatus = (msg) => {
    const el = byId("dmStatus");
    if (el) el.textContent = msg || "";
  };

  const getConnConfig = async () => {
    const stored = await chrome.storage.local.get({
      serverUrl: "http://127.0.0.1:28888",
      apiToken: "",
      token: "",
    });
    const serverUrl = (byId("serverUrl")?.value || stored.serverUrl || "http://127.0.0.1:28888").replace(/\/+$/, "");
    const tok = (byId("apiToken")?.value || stored.apiToken || stored.token || "").trim();
    return { serverUrl, token: tok };
  };

  const buildHeaders = (token, extra = {}) => {
    const headers = { ...extra };
    if (token) {
      headers.Authorization = `Bearer ${token}`;
      if (token.startsWith("nvext_")) headers["X-Nowen-Ext-Token"] = token;
    }
    return headers;
  };

  const formatMediaOption = (item) => {
    const parts = [];
    if (item.series_title && item.series_title !== item.title) {
      parts.push(item.series_title);
    }
    parts.push(item.title || item.media_id);
    if (item.season_num || item.episode_num) {
      parts.push(`S${String(item.season_num || 1).padStart(2, "0")}E${String(item.episode_num || 0).padStart(2, "0")}`);
    } else if (item.year) {
      parts.push(`(${item.year})`);
    }
    parts.push(`[${item.danmaku_count || 0}条弹幕]`);
    return parts.join(" ");
  };

  const searchLibraryMedia = async (keyword) => {
    const { serverUrl, token } = await getConnConfig();
    if (!token) {
      setDmStatus("请先在右上角「设置」中填入 API 令牌或登录 Nowen Video。");
      return;
    }
    setDmStatus("正在搜索库内影片…");
    const url = `${serverUrl}/api/admin/danmaku/browser/media-search?q=${encodeURIComponent(keyword || "")}&page=1&page_size=25`;
    const res = await fetch(url, { headers: buildHeaders(token) });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) {
      setDmStatus(body?.error || `搜索库内影片失败（HTTP ${res.status}）`);
      return;
    }
    const items = Array.isArray(body?.data) ? body.data : [];
    const sel = byId("dmMediaSelect");
    sel.innerHTML = "";
    if (items.length === 0) {
      const opt = document.createElement("option");
      opt.value = "";
      opt.textContent = "未找到匹配的库内影片，请修改关键词再试";
      sel.appendChild(opt);
      setDmStatus("未找到匹配的库内影片。");
      return;
    }
    for (const item of items) {
      const opt = document.createElement("option");
      opt.value = item.media_id;
      opt.textContent = formatMediaOption(item);
      sel.appendChild(opt);
    }
    setDmStatus(`找到 ${items.length} 个候选影片，确认后点击「推送弹幕到 Nowen」。`);
  };

  const extractCurrentTabDanmaku = async () => {
    const btn = byId("dmExtractBtn");
    btn.disabled = true;
    setDmStatus("正在读取当前页面…");
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (!tab?.id) throw new Error("没有可用的当前标签页");
      const page = new URL(tab.url || "");
      const bilibili = page.protocol === "https:" && page.hostname === "www.bilibili.com" &&
        /^\/(?:video\/BV[0-9A-Za-z]+|bangumi\/play\/(?:ep|ss)\d+)(?:\/|$)/i.test(page.pathname);
      const douban = page.protocol === "https:" && page.hostname === "movie.douban.com" &&
        /^\/subject\/\d+(?:\/|$)/.test(page.pathname);
      if (!bilibili && !douban) throw new Error("请打开 B站视频/番剧播放页或豆瓣电影/剧集条目页后再读取。");

      let pageRes = null;
      try {
        pageRes = await chrome.tabs.sendMessage(tab.id, { type: "NOWEN_EXTRACT_DANMAKU_PAGE" });
      } catch {
        // 如果标签页在安装扩展前已打开，动态注入提取脚本再重试一次
        await chrome.scripting.executeScript({
          target: { tabId: tab.id },
          files: ["src/danmaku-extractor.js"],
        });
        pageRes = await chrome.tabs.sendMessage(tab.id, { type: "NOWEN_EXTRACT_DANMAKU_PAGE" });
      }

      if (!pageRes || !pageRes.ok) {
        extractedPayload = null;
        byId("dmTargetBox").hidden = true;
        byId("dmSummary").classList.add("empty");
        byId("dmSummary").textContent = pageRes?.error || "当前页面未能提取弹幕或短评。";
        setDmStatus(pageRes?.error || "提取失败");
        return;
      }

      if (pageRes.site === "bilibili" && pageRes.cid) {
        setDmStatus(`已识别 B站 cid=${pageRes.cid}，正在拉取弹幕 XML…`);
        const xmlRes = await chrome.runtime.sendMessage({
          type: "NOWEN_FETCH_BILIBILI_XML",
          cid: pageRes.cid,
        });
        if (!xmlRes?.ok || !xmlRes.xml) {
          throw new Error(xmlRes?.error || "拉取 B站弹幕 XML 失败");
        }
        extractedPayload = {
          site: "bilibili",
          source_title: pageRes.title || "",
          page_url: pageRes.page_url || "",
          xml: xmlRes.xml,
          count: xmlRes.count || 0,
        };
        byId("dmSummary").classList.remove("empty");
        byId("dmSummary").textContent = `B站直采 · ${pageRes.title || "未命名"} · 共抓到 ${xmlRes.count} 条弹幕`;
        if (byId("siteBadge")) byId("siteBadge").textContent = "弹幕 · B站";
      } else if (pageRes.site === "douban" && Array.isArray(pageRes.reviews)) {
        extractedPayload = {
          site: "douban",
          source_title: pageRes.title || "",
          page_url: pageRes.page_url || "",
          reviews: pageRes.reviews,
          count: pageRes.reviews.length,
        };
        byId("dmSummary").classList.remove("empty");
        byId("dmSummary").textContent = `豆瓣短评 · ${pageRes.title || "未命名"} · 共抓到 ${pageRes.reviews.length} 条高赞短评（将按片长均匀生成弹幕）`;
        if (byId("siteBadge")) byId("siteBadge").textContent = "短评 · 豆瓣";
      } else {
        throw new Error("未识别到可推送的弹幕数据");
      }

      byId("dmTargetBox").hidden = false;
      const guessKeyword = (pageRes.title || "").split(/\s+/)[0].slice(0, 24);
      byId("dmMediaSearch").value = guessKeyword;
      await searchLibraryMedia(guessKeyword);
    } catch (err) {
      setDmStatus(err?.message || String(err));
    } finally {
      btn.disabled = false;
    }
  };

  const pushExtractedDanmaku = async () => {
    if (!extractedPayload) {
      setDmStatus("请先读取当前页弹幕或短评。");
      return;
    }
    const mediaId = byId("dmMediaSelect")?.value || "";
    if (!mediaId) {
      setDmStatus("请先选择库内目标影片。");
      return;
    }
    const { serverUrl, token } = await getConnConfig();
    if (!token) {
      setDmStatus("请先在「设置」中填入 API 令牌或登录。");
      return;
    }

    const btn = byId("dmPushBtn");
    btn.disabled = true;
    setDmStatus("正在推送弹幕到 Nowen Video…");
    try {
      const res = await fetch(`${serverUrl}/api/admin/danmaku/browser/import`, {
        method: "POST",
        headers: buildHeaders(token, { "Content-Type": "application/json" }),
        body: JSON.stringify({
          media_id: mediaId,
          site: extractedPayload.site,
          source_title: extractedPayload.source_title,
          page_url: extractedPayload.page_url,
          xml: extractedPayload.xml || undefined,
          reviews: extractedPayload.reviews || undefined,
          append: Boolean(byId("dmAppendMode")?.checked),
        }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(body?.error || `推送失败（HTTP ${res.status}）`);
      }
      setDmStatus(body?.message || `已成功导入 ${body?.imported || 0} 条弹幕！`);
    } catch (err) {
      setDmStatus(err?.message || String(err));
    } finally {
      btn.disabled = false;
    }
  };

  window.addEventListener("DOMContentLoaded", () => {
    const extractBtn = byId("dmExtractBtn");
    const searchBtn = byId("dmMediaSearchBtn");
    const searchInput = byId("dmMediaSearch");
    const pushBtn = byId("dmPushBtn");
    if (!extractBtn) return;

    extractBtn.addEventListener("click", () => {
      extractCurrentTabDanmaku().catch((e) => setDmStatus(e?.message || String(e)));
    });
    searchBtn?.addEventListener("click", () => {
      searchLibraryMedia(searchInput?.value.trim() || "").catch((e) => setDmStatus(e?.message || String(e)));
    });
    searchInput?.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        searchLibraryMedia(searchInput.value.trim()).catch((err) => setDmStatus(err?.message || String(err)));
      }
    });
    pushBtn?.addEventListener("click", () => {
      pushExtractedDanmaku().catch((e) => setDmStatus(e?.message || String(e)));
    });
  });
})();

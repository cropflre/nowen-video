(() => {
  if (globalThis.__NOWEN_DANMAKU_EXTRACTOR_LOADED__) return;
  globalThis.__NOWEN_DANMAKU_EXTRACTOR_LOADED__ = true;

  const cleanText = (v) => String(v || "").replace(/\s+/g, " ").trim();

  const cleanTitle = (raw) =>
    cleanText(raw)
      .replace(/[-_—–|]\s*(哔哩哔哩|bilibili|豆瓣|爱奇艺|腾讯视频|优酷|芒果TV).*$/i, "")
      .replace(/\(豆瓣\)\s*$/, "")
      .trim();

  const extractBilibiliPageInfo = async () => {
    const url = new URL(location.href);
    const titleEl =
      document.querySelector("h1.video-title") ||
      document.querySelector(".mediainfo_mediaTitle__Zyiqh") ||
      document.querySelector("[class*='mediaTitle']") ||
      document.querySelector("h1");
    const title = cleanTitle(titleEl?.textContent || document.title);

    // 1. 解析 BVID（视频页）或 EP/SS ID（番剧页）
    const bvMatch = /\/video\/(BV[0-9A-Za-z]+)/i.exec(url.pathname);
    const epMatch = /\/bangumi\/play\/ep(\d+)/i.exec(url.pathname);
    const ssMatch = /\/bangumi\/play\/ss(\d+)/i.exec(url.pathname);
    const pParam = Math.max(1, parseInt(url.searchParams.get("p") || "1", 10) || 1);

    let cid = "";

    // 从当前页 inline script 中寻找精确 cid
    const scripts = Array.from(document.querySelectorAll("script"));
    const scriptText = scripts.map((s) => s.textContent || "").join("\n");

    if (epMatch) {
      const epId = epMatch[1];
      const epBlockRegex = new RegExp(`"id"\\s*:\\s*${epId}\\b[\\s\\S]{0,400}?"cid"\\s*:\\s*(\\d{5,})`);
      const m = epBlockRegex.exec(scriptText);
      if (m) cid = m[1];
      if (!cid) {
        const revRegex = new RegExp(`"cid"\\s*:\\s*(\\d{5,})[\\s\\S]{0,400}?"id"\\s*:\\s*${epId}\\b`);
        const m2 = revRegex.exec(scriptText);
        if (m2) cid = m2[1];
      }
    } else if (ssMatch) {
      const epInfoMatch = /"epInfo"\s*:\s*\{[\s\S]{0,600}?"cid"\s*:\s*(\d{5,})/.exec(scriptText);
      if (epInfoMatch) cid = epInfoMatch[1];
    }

    if (!cid && bvMatch) {
      try {
        const resp = await fetch(`https://api.bilibili.com/x/player/pagelist?bvid=${encodeURIComponent(bvMatch[1])}`, {
          credentials: "include",
        });
        const body = await resp.json();
        const pages = Array.isArray(body?.data) ? body.data : [];
        const picked = pages[pParam - 1] || pages[0];
        if (picked?.cid) cid = String(picked.cid);
      } catch {
        // fallback to script regex
      }
    }

    if (!cid) {
      const cidMatch = /"cid"\s*:\s*(\d{5,})/.exec(scriptText);
      if (cidMatch) cid = cidMatch[1];
    }

    if (!cid) {
      return {
        ok: false,
        site: "bilibili",
        title,
        page_url: location.href,
        error: "未能在当前 B站页面识别到视频 cid，请刷新页面或进入具体播放页后重试。",
      };
    }

    return {
      ok: true,
      site: "bilibili",
      title,
      cid,
      page_url: location.href,
    };
  };

  const parseDoubanRatingFromClass = (el) => {
    if (!el) return 0;
    const cls = el.className || "";
    const m = /allstar(\d+)/.exec(cls);
    if (!m) return 0;
    const val = parseInt(m[1], 10);
    return Number.isFinite(val) ? val / 10 : 0;
  };

  const parseDoubanCommentsFromDoc = (doc) => {
    const items = Array.from(doc.querySelectorAll(".comment-item"));
    const reviews = [];
    const seen = new Set();
    for (const item of items) {
      const content = cleanText(
        item.querySelector(".comment-content .short")?.textContent ||
          item.querySelector(".comment-content")?.textContent ||
          item.querySelector("p")?.textContent,
      );
      if (!content || content.length < 2) continue;
      const key = content.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);

      const author = cleanText(item.querySelector(".comment-info a")?.textContent);
      const rating = parseDoubanRatingFromClass(item.querySelector(".comment-info .rating"));
      const likesText = cleanText(item.querySelector(".comment-vote .votes")?.textContent);
      const likes = parseInt(likesText, 10) || 0;
      const id = item.getAttribute("data-cid") || "";
      reviews.push({ id, author, content, rating, likes });
    }
    return reviews;
  };

  const extractDoubanReviews = async () => {
    const titleEl =
      document.querySelector("#content h1 span[property='v:itemreviewed']") ||
      document.querySelector("#content h1");
    const title = cleanTitle(titleEl?.textContent || document.title);

    let reviews = parseDoubanCommentsFromDoc(document);
    const subjectMatch = /\/subject\/(\d+)/.exec(location.pathname);
    if (subjectMatch && reviews.length < 25) {
      try {
        const resp = await fetch(
          `https://movie.douban.com/subject/${subjectMatch[1]}/comments?start=0&limit=40&status=P&sort=new_score`,
          { credentials: "include" },
        );
        if (resp.ok) {
          const html = await resp.text();
          const parsed = new DOMParser().parseFromString(html, "text/html");
          const fetched = parseDoubanCommentsFromDoc(parsed);
          const merged = [...reviews];
          const seen = new Set(reviews.map((r) => r.content.toLowerCase()));
          for (const r of fetched) {
            const k = r.content.toLowerCase();
            if (!seen.has(k)) {
              seen.add(k);
              merged.push(r);
            }
          }
          reviews = merged;
        }
      } catch {
        // 使用当前页面已解析到的短评
      }
    }

    if (reviews.length === 0) {
      return {
        ok: false,
        site: "douban",
        title,
        page_url: location.href,
        error: "当前豆瓣页面未读取到短评，请打开电影/剧集条目页或短评列表页后重试。",
      };
    }

    return {
      ok: true,
      site: "douban",
      title,
      reviews,
      page_url: location.href,
    };
  };

  const handleExtract = async () => {
    const host = location.hostname.toLowerCase();
    if (host.includes("bilibili.com")) {
      return extractBilibiliPageInfo();
    }
    if (host.includes("douban.com")) {
      return extractDoubanReviews();
    }
    return {
      ok: false,
      site: "unknown",
      title: cleanTitle(document.title),
      page_url: location.href,
      error: "当前站点暂未内置自动抓弹幕脚本（目前已支持 B站视频/番剧页 与 豆瓣电影/剧集短评页）。",
    };
  };

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message?.type !== "NOWEN_EXTRACT_DANMAKU_PAGE") return false;
    handleExtract()
      .then((res) => sendResponse(res))
      .catch((err) => sendResponse({ ok: false, error: err?.message || String(err) }));
    return true;
  });
})();

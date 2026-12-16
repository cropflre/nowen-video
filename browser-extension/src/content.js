(() => {
  if (window.__NOWEN_JAV_BRIDGE_READY__) return;
  window.__NOWEN_JAV_BRIDGE_READY__ = true;

  const dynamicMirror = globalThis.__NOWEN_CUSTOM_MIRROR_AUTO__ === true;
  let mirrorSource;
  const mirrorsReady = chrome.storage.local.get({ mirrorSites: {} })
    .then(({ mirrorSites }) => { mirrorSource = NowenMirrors.sourceForOrigin(mirrorSites, location.origin); })
    .catch(() => {});

  const FC2_RE = /\bFC2[\s_-]*(?:PPV[\s_-]*)?(\d{5,8})\b/i;
  const HEYZO_RE = /\bHEYZO[\s_-]*(\d{3,5})\b/i;
  const AMATEUR_PREFIX_RE = /\b(\d{3}[A-Z]{2,6})[\s_-]?(\d{2,5})\b/i;
  const UNCENSORED_NUM_RE = /\b(\d{6})[-_](\d{2,3})\b/;
  const VIDEO_CODE_RE = /\b([A-Z]{2,10})-?(\d{2,6})\b/i;

  const clean = (value) =>
    (value || "")
      .replace(/\s+/g, " ")
      .replace(/\u00a0/g, " ")
      .trim();

  const absUrl = (value) => {
    const raw = clean(value);
    if (!raw) return "";
    if (raw.startsWith("//")) return `${location.protocol}${raw}`;
    try {
      return new URL(raw, location.href).href;
    } catch {
      return raw;
    }
  };

  const uniq = (items) => {
    const seen = new Set();
    return items
      .map(clean)
      .filter((item) => {
        if (!item || seen.has(item)) return false;
        seen.add(item);
        return true;
      });
  };

  const codeFromText = (text) => {
    const upper = clean(text).toUpperCase();
    if (!upper) return "";
    const fc2 = upper.match(FC2_RE);
    if (fc2) return `FC2-PPV-${fc2[1]}`;
    const heyzo = upper.match(HEYZO_RE);
    if (heyzo) return `HEYZO-${heyzo[1]}`;
    const amateur = upper.match(AMATEUR_PREFIX_RE);
    if (amateur) return `${amateur[1]}-${amateur[2]}`;
    const uncensored = upper.match(UNCENSORED_NUM_RE);
    if (uncensored) return `${uncensored[1]}-${uncensored[2]}`;
    const match = upper.match(VIDEO_CODE_RE);
    return match ? `${match[1].toUpperCase()}-${match[2]}` : "";
  };

  const numberFromText = (text) => {
    const match = clean(text).match(/(\d+(?:\.\d+)?)/);
    return match ? Number(match[1]) : 0;
  };

  const hashText = (seed) => {
    let hash = 0;
    for (let i = 0; i < seed.length; i += 1) {
      hash = ((hash << 5) - hash + seed.charCodeAt(i)) | 0;
    }
    return `local-${Math.abs(hash)}`;
  };

  const textWithoutLabels = (node) => {
    const clone = node.cloneNode(true);
    clone.querySelectorAll("strong, span.header, .header").forEach((el) => el.remove());
    return clean(clone.textContent);
  };

  const normalizeCup = (raw) => {
    const s = clean(raw);
    if (!s) return "";
    const single = s.match(/^([A-Za-z])$/);
    if (single) return single[1].toUpperCase();
    const inline = s.match(/[(（]\s*([A-Za-z])\s*(?:カップ|cup|杯)?\s*[)）]/i);
    if (inline) return inline[1].toUpperCase();
    const cjk = s.match(/([A-Za-z])\s*(?:カップ|杯)/i);
    if (cjk) return cjk[1].toUpperCase();
    const en = s.match(/\b([A-Za-z])\s*cup\b/i);
    if (en) return en[1].toUpperCase();
    return "";
  };

  const parseBirthDate = (raw) => {
    const s = clean(raw);
    const iso = s.match(/(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})/);
    if (iso) return `${iso[1]}-${iso[2].padStart(2, "0")}-${iso[3].padStart(2, "0")}`;
    const jp = s.match(/(\d{4})年\s*(\d{1,2})月\s*(\d{1,2})日/);
    if (jp) return `${jp[1]}-${jp[2].padStart(2, "0")}-${jp[3].padStart(2, "0")}`;
    return "";
  };

  const parseMeasurements = (raw) => {
    const s = clean(raw);
    const height_cm = Number(s.match(/T\s*(\d{2,3})/i)?.[1] || 0);
    const bust = Number(s.match(/B\s*(\d{2,3})/i)?.[1] || 0);
    const waist = Number(s.match(/W\s*(\d{2,3})/i)?.[1] || 0);
    const hips = Number(s.match(/H\s*(\d{2,3})/i)?.[1] || 0);
    const cup = normalizeCup(s);
    return { height_cm, bust, waist, hips, cup };
  };

  const stripNameParen = (name) => clean(name).split(/[（(]/)[0].split(" - ")[0].trim();

  const splitAliases = (raw, ...excludes) => {
    const skip = new Set(excludes.map((e) => clean(e).toLowerCase()).filter(Boolean));
    return uniq(
      clean(raw)
        .split(/[、,，/／;；・\n]+/)
        .map((s) => clean(s))
        .filter((s) => {
          const stripped = s.replace(/[\s\-–—・·./\\]/g, "");
          if (!stripped) return false;
          if (/^(なし|不明|无|無|none|n\/a)$/i.test(stripped)) return false;
          return !skip.has(s.toLowerCase());
        }),
    );
  };

  // ==================== 1. 影片详情页解析（JavDB / JavBus 及镜像站） ====================

  const parseJavBus = () => {
    const titleText = clean(document.querySelector("h3")?.textContent);
    const code = codeFromText(titleText) || codeFromText(location.pathname);
    const actorPhotos = {};
    const actresses = [];

    document.querySelectorAll("a.avatar-box").forEach((el) => {
      const name = clean(el.querySelector("span")?.textContent || el.textContent);
      const photo = absUrl(el.querySelector("img")?.getAttribute("src"));
      if (name) {
        actresses.push(name);
        if (photo && !/nowprinting|default/i.test(photo)) actorPhotos[name] = photo;
      }
    });

    const meta = {
      code,
      title: clean(titleText.replace(code, "")),
      original_title: titleText,
      cover:
        absUrl(document.querySelector(".bigImage")?.getAttribute("href")) ||
        absUrl(document.querySelector(".bigImage img")?.getAttribute("src")),
      thumb: "",
      actresses: uniq(actresses),
      actor_photos: actorPhotos,
      studio: "",
      label: "",
      series: "",
      genres: uniq([...document.querySelectorAll("span.genre a, a[href*='/genre/']")].map((el) => el.textContent)),
      release_date: "",
      duration: 0,
      rating: 0,
      trailer: absUrl(document.querySelector("video[src]")?.getAttribute("src")),
      extra_fanart: uniq([...document.querySelectorAll("a.sample-box")].map((el) => absUrl(el.getAttribute("href")))),
      short_reviews: [],
      director: "",
      plot: "",
      source: "javbus",
    };

    document.querySelectorAll(".col-md-3.info p, .info p, p").forEach((p) => {
      const text = clean(p.textContent);
      const value = textWithoutLabels(p).replace(/^[:：]/, "").trim();
      if (/發行日期|发行日期|発売日/.test(text)) meta.release_date = value.match(/\d{4}-\d{2}-\d{2}/)?.[0] || value;
      if (/長度|长度|収録時間/.test(text)) meta.duration = numberFromText(value);
      if (/導演|导演|監督/.test(text)) meta.director = clean(p.querySelector("a")?.textContent || value);
      if (/製作商|制作商|メーカー/.test(text)) meta.studio = clean(p.querySelector("a")?.textContent || value);
      if (/發行商|发行商|レーベル/.test(text)) meta.label = clean(p.querySelector("a")?.textContent || value);
      if (/系列|シリーズ/.test(text)) meta.series = clean(p.querySelector("a")?.textContent || value);
    });

    return meta;
  };

  const MAGNET_RE = /(?:magnet:\?|xt=urn:btih:|\bbtih:[0-9a-z]{20,40}\b|ed2k:\/\/|thunder:\/\/)/i;
  const BARE_INFOHASH_RE = /(?:^|[\s:：/|(\[【,;，；])[0-9a-f]{40}(?:$|[\s/|)\]】.,;，。；])/i;
  const hasMagnetLink = (text) => {
    const s = clean(text);
    return Boolean(s && (MAGNET_RE.test(s) || BARE_INFOHASH_RE.test(s)));
  };

  const MAX_JAVDB_DANMAKU_CHARS = 200;
  const JAVDB_PAGE_NOISE_RE = /(?:\.torrent\b|JavDB\s*公告|提交磁[鏈链]|(?:預設|预设)排序.*(?:文件|檔案)(?:大小|數|数))/i;
  const isJavDBDanmakuText = (text, author) => {
    const length = Array.from(text).length;
    return length >= 2 && length <= MAX_JAVDB_DANMAKU_CHARS &&
      !hasMagnetLink(text) && !JAVDB_PAGE_NOISE_RE.test(text) && !JAVDB_PAGE_NOISE_RE.test(author);
  };

  const countStarIcons = (block) => {
    const stars = block.querySelectorAll(".score-stars i, .stars i, i.icon-star, i.fa-star, .review-title i[class*='star']");
    if (!stars.length) return 0;
    let filled = 0;
    stars.forEach((el) => {
      const cls = String(el.className || "").toLowerCase();
      if (/empty|grey|gray|outline|far\b|icon-star-o/.test(cls)) return;
      if (/star/.test(cls)) filled += 1;
    });
    return Math.min(5, filled);
  };

  const parseJavDBShortReviewsFromDoc = (doc) => {
    if (!doc || !doc.querySelectorAll) return [];
    const primarySelectors = [
      ".review-items .review-item",
      ".review-item",
      ".movie-reviews .item",
      ".review-list .item",
      ".reviews .item",
    ].join(", ");
    const fallbackSelectors = [
      "#reviews article.message",
      ".reviews article.message",
      ".review-items article.message",
      ".comments .comment",
      ".comment-item",
    ].join(", ");

    let blocks = [...doc.querySelectorAll(primarySelectors)];
    if (blocks.length === 0) {
      blocks = [...doc.querySelectorAll(fallbackSelectors)];
    }
    if (blocks.length === 0) {
      // 独立 /reviews 分页页兜底（排除站内警告/公告类 message）
      blocks = [...doc.querySelectorAll("article.message")].filter(
        (el) => !el.matches(".is-warning, .is-info, .is-danger, .is-link") && !el.closest(".notification, .announcement"),
      );
    }

    blocks = blocks.filter(
      (block) => !block.closest(
        "#magnets-content, .magnet-links, .magnet-name, .notification, .announcement, article.message.is-warning, article.message.is-info, article.message.is-danger",
      ),
    );

    const seenIds = new Set();
    const seenContents = new Set();
    const list = [];

    for (const block of blocks) {
      const contentEl =
        block.querySelector(".review-content, .message-body") || block.querySelector(".content, p");
      const authorEl = block.querySelector(
        ".review-title .is-size-7, .review-title strong, .username, .user-name, .author, .name, a[href*='/users/']",
      );
      const linkEl = block.querySelector("a[href*='/reviews/'], a[href*='#review'], a[href*='/posts/']");
      if (!contentEl) continue;
      const content = clean(contentEl.textContent);
      const author = clean(authorEl?.textContent || "");
      if (!isJavDBDanmakuText(content, author)) continue;
      const ratingText = clean(block.querySelector(".score .value, .rating")?.textContent || "");
      const rating = ratingText ? numberFromText(ratingText) : countStarIcons(block);
      const likesText = clean(
        block.querySelector(".like-button, .likes-count, .vote, .likes, .like-count")?.textContent || "",
      );
      const likesMatch = likesText.match(/(\d+)/);
      const rawLinkHref = clean(linkEl?.getAttribute("href") || "");
      const specificReviewHref =
        rawLinkHref && !/\/reviews(?:\/(?:lastest|latest|hot))?\/?(?:\?.*)?$/i.test(rawLinkHref)
          ? rawLinkHref
          : "";
      const sourceId = clean(
        block.getAttribute("data-id") ||
          block.getAttribute("id") ||
          specificReviewHref ||
          hashText(`${author}\n${content}`),
      );
      const contentKey = content.toLowerCase();
      if (seenIds.has(sourceId) || seenContents.has(contentKey)) continue;
      seenIds.add(sourceId);
      seenContents.add(contentKey);

      list.push({
        id: sourceId,
        author,
        content,
        rating,
        likes: likesMatch ? Number(likesMatch[1]) : 0,
      });
    }
    return list;
  };

  const parseJavDBShortReviews = () => parseJavDBShortReviewsFromDoc(document).slice(0, 200);

  const detectJavDBDeclaredReviewCount = (doc) => {
    const nodes = doc.querySelectorAll(".tabs a, .tabs li, a[href*='/reviews'], .sub-header, .title, nav a");
    for (const node of nodes) {
      const text = clean(node.textContent);
      const m = text.match(/短[評评]\s*[（(]?\s*(\d+)\s*[）)]?/);
      if (m) return Number(m[1]) || 0;
    }
    return 0;
  };

  const findJavDBReviewsBaseUrls = (doc) => {
    const urls = [];
    const pushUrl = (raw) => {
      if (!raw) return;
      try {
        const u = new URL(raw, location.origin);
        if (u.origin !== location.origin) return;
        u.hash = "";
        u.searchParams.delete("page");
        const normalized = u.toString();
        if (!urls.includes(normalized)) urls.push(normalized);
      } catch {
        // ignore invalid url
      }
    };

    const reviewLinks = [...doc.querySelectorAll("a[href*='/reviews']")];
    // 优先带「最新/全部/更多/短評」或 /reviews/lastest 的链接
    reviewLinks.sort((a, b) => {
      const score = (el) => {
        const href = el.getAttribute("href") || "";
        const txt = clean(el.textContent);
        let s = 0;
        if (/\/reviews\/(lastest|latest|hot)/i.test(href)) s += 4;
        if (/更多|全部|查看|短[評评]/.test(txt)) s += 3;
        if (/\/reviews\/?$/.test(href)) s += 2;
        return s;
      };
      return score(b) - score(a);
    });
    reviewLinks.forEach((a) => pushUrl(a.getAttribute("href")));

    const pathMatch = location.pathname.match(/^(\/v\/[A-Za-z0-9_-]+)/);
    if (pathMatch) {
      const prefix = pathMatch[1];
      pushUrl(`${prefix}/reviews/lastest`);
      pushUrl(`${prefix}/reviews/hot`);
      pushUrl(`${prefix}/reviews`);
    }
    return urls;
  };

  const findNextReviewPageUrl = (doc, currentPage, currentUrl) => {
    const nextEl = doc.querySelector(
      "a.pagination-next[href]:not([disabled]):not(.is-disabled), a[rel='next'][href]",
    );
    if (nextEl) {
      const href = nextEl.getAttribute("href");
      if (href && href !== "#" && !href.startsWith("javascript:")) {
        try {
          const next = new URL(href, currentUrl);
          if (next.origin === location.origin && next.toString() !== currentUrl) {
            return next.toString();
          }
        } catch {
          // ignore
        }
      }
    }
    const targetPage = currentPage + 1;
    const links = doc.querySelectorAll(".pagination a[href], nav.pagination a[href], a[href*='page=']");
    for (const a of links) {
      const href = a.getAttribute("href") || "";
      try {
        const u = new URL(href, currentUrl);
        if (u.origin === location.origin && Number(u.searchParams.get("page")) === targetPage) {
          return u.toString();
        }
      } catch {
        // ignore
      }
    }
    return "";
  };

  const sleepMs = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  const fetchAllJavDBShortReviews = async (initialReviews = [], maxReviews = 200, maxPages = 10) => {
    const declaredTotal = detectJavDBDeclaredReviewCount(document);
    const merged = [];
    const seenIds = new Set();
    const seenContents = new Set();

    const addItems = (items) => {
      let added = 0;
      for (const item of items) {
        if (!item?.content || hasMagnetLink(item.content)) continue;
        const key = item.content.toLowerCase();
        if (seenIds.has(item.id) || seenContents.has(key)) continue;
        seenIds.add(item.id);
        seenContents.add(key);
        merged.push(item);
        added += 1;
        if (merged.length >= maxReviews) break;
      }
      return added;
    };

    addItems(initialReviews);

    // 若当前页已拿到全部声明短评或已达上限，直接返回
    if (merged.length >= maxReviews || (declaredTotal > 0 && merged.length >= declaredTotal)) {
      return { reviews: merged, declaredTotal, pagesFetched: 0 };
    }

    const candidates = findJavDBReviewsBaseUrls(document);
    let pagesFetched = 0;

    for (const baseUrl of candidates) {
      const beforeCount = merged.length;
      let nextUrl = baseUrl;
      let fetchedAnyFromCandidate = false;

      for (let page = 1; page <= maxPages && nextUrl && merged.length < maxReviews; page += 1) {
        try {
          const resp = await fetch(nextUrl, {
            credentials: "include",
            headers: { Accept: "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8" },
          });
          if (!resp.ok) break;
          const html = await resp.text();
          if (!html || html.length < 200) break;

          const doc = new DOMParser().parseFromString(html, "text/html");
          const pageItems = parseJavDBShortReviewsFromDoc(doc);
          pagesFetched += 1;

          if (pageItems.length === 0) break;
          fetchedAnyFromCandidate = true;
          const added = addItems(pageItems);

          if (declaredTotal > 0 && merged.length >= declaredTotal) break;
          const discoveredNext = findNextReviewPageUrl(doc, page, nextUrl);
          if (!discoveredNext || (page > 1 && added === 0)) break;

          nextUrl = discoveredNext;
          if (merged.length < maxReviews) {
            await sleepMs(160);
          }
        } catch {
          break;
        }
      }

      if (merged.length > beforeCount || fetchedAnyFromCandidate) {
        break;
      }
    }

    return { reviews: merged.slice(0, maxReviews), declaredTotal, pagesFetched };
  };

  const javdbPanelValue = (labels) => {
    for (const block of document.querySelectorAll(".panel-block, .movie-panel-info .item, .video-meta-panel .item")) {
      const text = clean(block.textContent);
      if (!labels.some((label) => text.includes(label))) continue;
      return {
        text,
        value: textWithoutLabels(block).replace(/^[:：]/, "").trim(),
        links: [...block.querySelectorAll("a")].map((el) => clean(el.textContent)).filter(Boolean),
      };
    }
    return { text: "", value: "", links: [] };
  };

  const parseJavDB = () => {
    const titleText = clean(document.querySelector("h2.title strong, h2.title, .video-detail h2")?.textContent);
    const numberBlock = javdbPanelValue(["番號", "番号", "ID"]);
    const dateBlock = javdbPanelValue(["日期", "発売日"]);
    const durationBlock = javdbPanelValue(["時長", "时长", "収録時間"]);
    const directorBlock = javdbPanelValue(["導演", "导演", "監督"]);
    const studioBlock = javdbPanelValue(["片商", "メーカー"]);
    const labelBlock = javdbPanelValue(["發行", "发行", "レーベル"]);
    const seriesBlock = javdbPanelValue(["系列", "シリーズ"]);
    const actorBlock = javdbPanelValue(["演員", "演员", "出演者"]);
    const genreBlock = javdbPanelValue(["類別", "类别", "ジャンル"]);
    const actorPhotos = {};

    document.querySelectorAll("a[href*='/actors/'], .actor-section a").forEach((el) => {
      const name = clean(el.textContent);
      const img = el.querySelector("img") || el.closest(".actor-section, .panel-block, .actor-box")?.querySelector("img");
      const photo = absUrl(img?.getAttribute("src") || img?.getAttribute("data-src"));
      if (name && photo) actorPhotos[name] = photo;
    });

    const cover = document.querySelector("img.video-cover, .cover img, .column-video-cover img");
    const rating = clean(document.querySelector(".score .value, .score")?.textContent);
    const code = codeFromText(numberBlock.value) || codeFromText(titleText) || codeFromText(location.pathname);

    return {
      code,
      title: clean(titleText.replace(code, "")),
      original_title: titleText,
      cover: absUrl(cover?.getAttribute("src") || cover?.getAttribute("data-src")),
      thumb: "",
      actresses: uniq(actorBlock.links),
      actor_photos: actorPhotos,
      studio: studioBlock.links[0] || studioBlock.value,
      label: labelBlock.links[0] || labelBlock.value,
      series: seriesBlock.links[0] || seriesBlock.value,
      genres: uniq(genreBlock.links),
      release_date: dateBlock.value.match(/\d{4}-\d{2}-\d{2}/)?.[0] || dateBlock.value,
      duration: numberFromText(durationBlock.value),
      rating: numberFromText(rating),
      rating_scale: 5,
      trailer: absUrl(document.querySelector("video[src]")?.getAttribute("src")),
      extra_fanart: uniq(
        [...document.querySelectorAll("a.tile-item, .preview-images a, .sample-waterfall a")]
          .map((el) => absUrl(el.getAttribute("href")))
          .filter((url) => /\.(jpe?g|png|webp)(?:$|\?)/i.test(url)),
      ),
      short_reviews: parseJavDBShortReviews(),
      director: directorBlock.links[0] || directorBlock.value,
      plot: clean(document.querySelector(".video-description, .review-panel, .message-body")?.textContent),
      source: "javdb",
    };
  };

  // ==================== 2. 女优档案页解析（Minnano-AV / JavDB / JavBus / AV-Wiki / 中文维基） ====================

  const parseMinnanoIdol = () => {
    const ldNodes = [...document.querySelectorAll('script[type="application/ld+json"]')];
    let ld = null;
    for (const node of ldNodes) {
      try {
        const parsed = JSON.parse(node.textContent || "{}");
        if (parsed && (parsed["@type"] === "Person" || parsed.name)) {
          ld = parsed;
          break;
        }
      } catch {
        // ignore invalid json-ld
      }
    }
    const h1 = clean(document.querySelector("h1")?.textContent);
    const name = stripNameParen(ld?.name || h1);
    if (!name) return null;

    const fields = {};
    document.querySelectorAll("tr").forEach((tr) => {
      const k = clean(tr.querySelector("td span, th")?.textContent);
      const v = clean(tr.querySelector("td p")?.textContent);
      if (k && v) fields[k] = v;
    });

    const meas = parseMeasurements(fields["サイズ"] || "");
    const birth_date = ld?.birthDate || parseBirthDate(fields["生年月日"] || "");
    const roman_name = clean(ld?.additionalName || "");
    const aliases = uniq([
      ...(ld?.alternateName ? [clean(ld.alternateName)] : []),
      ...splitAliases(fields["別名"] || "", name, roman_name),
    ]);
    const avatarEl = document.querySelector(".act-profile img, .thumb img");
    const ogImg = document.querySelector('meta[property="og:image"]')?.getAttribute("content");
    const avatar_url = absUrl(ld?.image || ogImg || avatarEl?.getAttribute("src") || "");

    return {
      name,
      japanese_name: name,
      chinese_name: "",
      roman_name,
      aliases,
      birth_date,
      ...meas,
      avatar_url: /nowprinting|noimage/i.test(avatar_url) ? "" : avatar_url,
      source: "minnano-av",
    };
  };

  const parseAVWikiIdol = () => {
    const fields = {};
    document.querySelectorAll(".actress-data dl dt, dl dt").forEach((dt) => {
      const dd = dt.nextElementSibling;
      if (dd && dd.tagName === "DD") {
        const k = clean(dt.textContent).replace(/[：:\s]+$/, "");
        const v = clean(dd.textContent);
        if (k && v) fields[k] = v;
      }
    });
    const rawNameField = fields["AV女優名"] || clean(document.querySelector("h1")?.textContent);
    const name = stripNameParen(rawNameField);
    if (!name) return null;

    const norm = rawNameField.replace(/（/g, "(").replace(/）/g, ")");
    let reading = "";
    let roman_name = "";
    const i1 = norm.indexOf("(");
    const i2 = norm.indexOf(")");
    if (i1 >= 0 && i2 > i1) {
      reading = clean(norm.slice(i1 + 1, i2));
      roman_name = clean(norm.slice(i2 + 1).replace(/^[\s\-–—:：]+/, ""));
    }
    const meas = parseMeasurements(fields["サイズ"] || "");
    const birth_date = parseBirthDate(fields["生年月日"] || "");
    const aliases = uniq([
      ...(reading && !/[-–—]/.test(reading) ? [reading] : []),
      ...splitAliases(fields["別名義"] || "", name, roman_name),
    ]);
    const img = document.querySelector(".actress-image img");
    const avatar_url = absUrl(img?.getAttribute("src") || "");
    return {
      name,
      japanese_name: name,
      chinese_name: "",
      roman_name: /^[A-Za-z][A-Za-z\s.'-]+$/.test(roman_name) ? roman_name : "",
      aliases,
      birth_date,
      ...meas,
      avatar_url: /nowprinting/i.test(avatar_url) ? "" : avatar_url,
      source: "av-wiki",
    };
  };

  const parseJavBusIdol = () => {
    const box = document.querySelector(".avatar-box");
    if (!box) return null;
    const name = stripNameParen(box.querySelector(".photo-info .pb10, span, p")?.textContent || document.querySelector("h1, h3")?.textContent);
    if (!name) return null;
    let birth_date = "";
    let height_cm = 0;
    let bust = 0;
    let waist = 0;
    let hips = 0;
    let cup = "";
    box.querySelectorAll(".photo-info p").forEach((p) => {
      const t = clean(p.textContent);
      if (/生日|生年月日/.test(t)) birth_date = parseBirthDate(t);
      if (/身高|身長/.test(t)) height_cm = Number(t.match(/(\d{2,3})/)?.[1] || 0);
      if (/罩杯|カップ/.test(t)) cup = normalizeCup(t.replace(/.*[:：]/, ""));
      if (/胸圍|胸围|バスト/.test(t)) bust = Number(t.match(/(\d{2,3})/)?.[1] || 0);
      if (/腰圍|腰围|ウエスト/.test(t)) waist = Number(t.match(/(\d{2,3})/)?.[1] || 0);
      if (/臀圍|臀围|ヒップ/.test(t)) hips = Number(t.match(/(\d{2,3})/)?.[1] || 0);
    });
    const img = box.querySelector(".photo-frame img, img");
    const avatar_url = absUrl(img?.getAttribute("src") || "");
    return {
      name,
      japanese_name: name,
      chinese_name: "",
      roman_name: "",
      aliases: [],
      birth_date,
      height_cm,
      bust,
      waist,
      hips,
      cup,
      avatar_url: /nowprinting/i.test(avatar_url) ? "" : avatar_url,
      source: "javbus",
    };
  };

  const parseJavDBIdol = () => {
    const section = document.querySelector(".actor-section, .actor-tags, .section-meta");
    const heading = clean(document.querySelector(".actor-section-name, h2.title .actor-section-name, h2.title")?.textContent);
    if (!heading) return null;
    const parts = heading.split(/[,，、/]/).map(clean).filter(Boolean);
    const name = stripNameParen(parts[0] || heading);
    const aliases = splitAliases(
      [...parts.slice(1), clean(document.querySelector(".actor-section .section-meta, .section-meta")?.textContent)].join("、"),
      name,
    );
    let avatar_url = "";
    const avatarEl = section?.querySelector(".avatar") || document.querySelector(".actor-section .avatar, .avatar");
    if (avatarEl) {
      const bg = avatarEl.style?.backgroundImage || getComputedStyle(avatarEl).backgroundImage || "";
      const m = bg.match(/url\(["']?([^"')]+)["']?\)/i);
      if (m) avatar_url = absUrl(m[1]);
      if (!avatar_url) avatar_url = absUrl(avatarEl.querySelector("img")?.getAttribute("src") || "");
    }
    return {
      name,
      japanese_name: name,
      chinese_name: "",
      roman_name: "",
      aliases,
      birth_date: "",
      height_cm: 0,
      bust: 0,
      waist: 0,
      hips: 0,
      cup: "",
      avatar_url: /default|nowprinting/i.test(avatar_url) ? "" : avatar_url,
      source: "javdb",
    };
  };

  const parseZhWikiIdol = () => {
    const infobox = document.querySelector("table.infobox");
    if (!infobox) return null;
    const bodyText = infobox.textContent || "";
    if (!/(AV女優|AV女优|成人影片|罩杯|三圍|三围|胸圍|胸围|バスト|カップ)/.test(bodyText)) return null;
    const title = stripNameParen(document.querySelector("#firstHeading")?.textContent || "");
    const rows = {};
    infobox.querySelectorAll("tr").forEach((tr) => {
      const th = clean(tr.querySelector("th")?.textContent);
      const td = tr.querySelector("td");
      if (th && td) {
        const clone = td.cloneNode(true);
        clone.querySelectorAll("sup.reference").forEach((el) => el.remove());
        rows[th] = clean(clone.textContent);
      }
    });
    const orig = stripNameParen(rows["原名"] || rows["日文名"] || title);
    const birth_date = parseBirthDate(rows["出生"] || rows["生年月日"] || "");
    const height_cm = Number((rows["身高"] || rows["身長"] || "").match(/(\d{3})/)?.[1] || 0);
    const sizeText = rows["三圍"] || rows["三围"] || "";
    const nums = sizeText.match(/\d{2,3}/g) || [];
    const bust = Number(nums[0] || (rows["胸圍"] || rows["胸围"] || rows["上圍"] || "").match(/(\d{2,3})/)?.[1] || 0);
    const waist = Number(nums[1] || (rows["腰圍"] || rows["腰围"] || "").match(/(\d{2,3})/)?.[1] || 0);
    const hips = Number(nums[2] || (rows["臀圍"] || rows["臀围"] || rows["下圍"] || "").match(/(\d{2,3})/)?.[1] || 0);
    const cup = normalizeCup(rows["罩杯"] || rows["カップ"] || sizeText);
    const aliases = splitAliases([rows["别名"], rows["別名"], rows["昵称"], rows["暱稱"], rows["假名"]].filter(Boolean).join("、"), orig, title);
    return {
      name: orig || title,
      japanese_name: orig || title,
      chinese_name: title,
      roman_name: "",
      aliases,
      birth_date,
      height_cm,
      bust,
      waist,
      hips,
      cup,
      avatar_url: "",
      source: "zh.wikipedia",
    };
  };

  const extractPage = () => {
    const host = location.hostname.toLowerCase();
    const pathname = location.pathname.toLowerCase();

    if (mirrorSource) {
      const work = mirrorSource === "javdb" ? parseJavDB : mirrorSource === "javbus" ? parseJavBus : null;
      const idolParser = {
        javdb: pathname.includes("/actors/") ? parseJavDBIdol : null,
        javbus: pathname.includes("/star/") ? parseJavBusIdol : null,
        minnano: parseMinnanoIdol,
        avwiki: parseAVWikiIdol,
        zhwiki: parseZhWikiIdol,
      }[mirrorSource];
      const idol = idolParser?.();
      if (idol) return { kind: "idol", idol };
      const metadata = work?.();
      if (metadata?.code) return { kind: "work", metadata };
      throw new Error("当前镜像页面未识别到可回填的详情，请检查镜像来源配置。");
    }

    // 优先检测女优详情页
    if (host.includes("minnano-av") && pathname.includes("/actress")) {
      const idol = parseMinnanoIdol();
      if (idol) return { kind: "idol", idol };
    }
    if (host.includes("av-wiki") && (document.querySelector(".actress-data") || pathname.includes("/av-actress"))) {
      const idol = parseAVWikiIdol();
      if (idol) return { kind: "idol", idol };
    }
    if (host.includes("zh.wikipedia")) {
      const idol = parseZhWikiIdol();
      if (idol) return { kind: "idol", idol };
    }
    if ((host.includes("javbus") || host.includes("buscdn") || host.includes("seejav")) && pathname.includes("/star/")) {
      const idol = parseJavBusIdol();
      if (idol) return { kind: "idol", idol };
    }
    if (host.includes("javdb") && pathname.includes("/actors/")) {
      const idol = parseJavDBIdol();
      if (idol) return { kind: "idol", idol };
    }

    // 影片详情页
    if (host.includes("javbus") || host.includes("buscdn") || host.includes("seejav") || document.querySelector(".bigImage")) {
      const metadata = parseJavBus();
      if (metadata?.code) return { kind: "work", metadata };
    }
    if (host.includes("javdb") || document.querySelector(".movie-panel-info, .video-meta-panel")) {
      const metadata = parseJavDB();
      if (metadata?.code) return { kind: "work", metadata };
    }

    // 兜底：任意自定义代理镜像站点的结构探测
    if (document.querySelector(".act-profile, .actress-data")) {
      const idol = parseMinnanoIdol() || parseAVWikiIdol();
      if (idol) return { kind: "idol", idol };
    }

    throw new Error("当前页面不是受支持的影片或女优详情页（支持 JavDB / JavBus / Minnano-AV / AV-Wiki / 中文维基及镜像站）");
  };

  const extractPageAsync = async () => {
    await mirrorsReady;
    const extracted = extractPage();
    if (extracted.kind === "work" && extracted.metadata?.source === "javdb") {
      try {
        const { reviews, declaredTotal, pagesFetched } = await fetchAllJavDBShortReviews(
          extracted.metadata.short_reviews || [],
          200,
          10,
        );
        extracted.metadata.short_reviews = reviews;
        if (declaredTotal > 0) extracted.metadata.short_reviews_total = declaredTotal;
        if (pagesFetched > 0) extracted.metadata.short_reviews_pages = pagesFetched;
      } catch {
        // 分页短评拉取失败时保留当前页短评
      }
    }
    return extracted;
  };

  // Batch reads rendered pages only: no hidden API calls and no review pagination.
  const batchRead = ({ phase, source, origin }) => {
    if (location.origin !== origin || !["javdb", "javbus"].includes(source)) return { status: "blocked" };
    if (document.querySelector("#challenge-form, #cf-challenge-running, .cf-turnstile, form[action*='/login']") ||
        /just a moment|access denied|too many requests|attention required/i.test(document.title) ||
        /\/(?:login|sign_in|captcha|challenge)(?:\/|$)/i.test(location.pathname)) return { status: "blocked" };
    if (phase === "search") {
      const javdb = source === "javdb";
      if (!/^\/search(?:\/|$)/.test(location.pathname)) return { status: "blocked" };
      const cards = [...document.querySelectorAll(javdb ? ".movie-list .item a[href*='/v/']" : "a.movie-box")];
      const choices = cards.map((card) => ({
        code: clean(card.querySelector(javdb ? ".video-title strong, .video-title b" : ".photo-info date")?.textContent),
        href: absUrl(card.getAttribute("href")),
      })).filter((card) => card.code && card.href);
      const container = document.querySelector(javdb ? ".movie-list" : "#waterfall");
      if (choices.length !== cards.length || (choices.length === 0 &&
          !/找不到|沒有結果|没有结果|沒有找到|尚無影片|暂无影片|無搜尋結果|無相關|no (matching |search )?results/i.test(container?.innerText || document.body?.innerText || ""))) {
        return { status: "waiting" };
      }
      // More pages means the first page alone cannot establish uniqueness.
      const next = Boolean(document.querySelector(".pagination-next:not([disabled]):not(.is-disabled), .pagination li a[rel='next'], .pagination li a#next"));
      return { status: "ok", choices, next };
    }
    if (phase !== "detail") return { status: "blocked" };
    const javdb = source === "javdb";
    const idField = javdb ? javdbPanelValue(["番號", "番号"]).value :
      [...document.querySelectorAll(".info p")].find((p) => /^(?:識別碼|识别码|識別コード)\s*[:：]/.test(clean(p.textContent)))?.textContent
        ?.replace(/^.*?[:：]/, "");
    const metadata = javdb ? parseJavDB() : parseJavBus();
    if (!clean(idField) || !metadata.title || !metadata.code) return { status: "waiting", reason: "detail-missing-fields" };
    return { status: "ok", idField: clean(idField), metadata };
  };

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message?.type === "NOWEN_BATCH_READ") {
      mirrorsReady.then(() => sendResponse(batchRead(message))).catch((error) => sendResponse({ status: "waiting", reason: error.message }));
      return true;
    }
    if (message?.type === "NOWEN_EXTRACT_PAGE") {
      extractPageAsync()
        .then((extracted) => sendResponse({ ok: true, ...extracted }))
        .catch((error) => sendResponse({ ok: false, error: error.message || String(error) }));
      return true;
    }
    if (message?.type === "NOWEN_EXTRACT_ADULT_METADATA") {
      extractPageAsync()
        .then((extracted) => {
          if (extracted.kind === "work" && extracted.metadata?.code) {
            sendResponse({ ok: true, kind: "work", metadata: extracted.metadata });
          } else if (extracted.kind === "idol" && extracted.idol) {
            sendResponse({ ok: true, kind: "idol", idol: extracted.idol });
          } else {
            throw new Error("未能识别当前页面内容");
          }
        })
        .catch((error) => sendResponse({ ok: false, error: error.message || String(error) }));
      return true;
    }
    return false;
  });

  // ==================== 3. JavBoss 风格页内徽章与悬浮回填条 ====================

  const injectNowenStyles = () => {
    if (document.getElementById("nowen-jav-bridge-style")) return;
    const style = document.createElement("style");
    style.id = "nowen-jav-bridge-style";
    style.textContent = `
      .nowen-owned-badge {
        display: inline-flex;
        align-items: center;
        gap: 4px;
        padding: 2px 8px;
        margin-left: 8px;
        border-radius: 999px;
        background: rgba(16, 185, 129, 0.94);
        color: #fff;
        font-size: 12px;
        font-weight: 600;
        line-height: 1.4;
        vertical-align: middle;
        box-shadow: 0 2px 6px rgba(0, 0, 0, 0.25);
      }
      .nowen-card-owned-tag {
        position: absolute;
        top: 6px;
        left: 6px;
        z-index: 20;
        display: inline-flex;
        align-items: center;
        gap: 3px;
        padding: 2px 7px;
        border-radius: 999px;
        background: rgba(16, 185, 129, 0.94);
        color: #fff;
        font-size: 11px;
        font-weight: 700;
        line-height: 1.3;
        pointer-events: none;
        box-shadow: 0 2px 8px rgba(0, 0, 0, 0.35);
      }
      .nowen-floating-bar {
        position: fixed;
        right: 18px;
        bottom: 18px;
        z-index: 2147483640;
        display: flex;
        align-items: center;
        gap: 8px;
        padding: 8px 14px;
        border-radius: 999px;
        background: rgba(17, 20, 32, 0.94);
        color: #f8fafc;
        border: 1px solid rgba(139, 92, 246, 0.6);
        box-shadow: 0 8px 24px rgba(0, 0, 0, 0.38);
        font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
        font-size: 12px;
        backdrop-filter: blur(8px);
      }
      .nowen-floating-btn {
        cursor: pointer;
        border: none;
        border-radius: 999px;
        padding: 5px 12px;
        background: #7c3aed;
        color: #fff;
        font-size: 12px;
        font-weight: 600;
        transition: background 0.15s ease;
      }
      .nowen-floating-btn:hover { background: #6d28d9; }
      .nowen-floating-btn:disabled { opacity: 0.6; cursor: wait; }
    `;
    document.head.appendChild(style);
  };

  // 列表页批量标记「✓ 已拥有」（参考 JavBoss 助手）
  const checkedCardSet = new WeakSet();
  let scanListTimer = null;

  const scanListOwnedBadges = () => {
    const cards = [
      ...document.querySelectorAll(".movie-list .item, .grid-item, #waterfall .item, a.movie-box"),
    ];
    if (cards.length === 0) return;

    const pending = [];
    for (const card of cards) {
      if (checkedCardSet.has(card)) continue;
      checkedCardSet.add(card);
      const codeEl = card.querySelector(".video-title strong, .uid, date:first-of-type, .photo-info date");
      const rawCode = clean(codeEl?.textContent || card.textContent || "");
      const code = codeFromText(rawCode);
      if (!code) continue;
      const anchor = card.querySelector(".cover, .photo-frame") || card;
      pending.push({ code, anchor });
    }
    if (pending.length === 0) return;

    const uniqueCodes = [...new Set(pending.map((p) => p.code))];
    chrome.runtime.sendMessage({ type: "NOWEN_CHECK_OWNED_BATCH", codes: uniqueCodes }, (resp) => {
      if (chrome.runtime.lastError || !resp?.ok || !resp.owned) return;
      const ownedMap = resp.owned;
      injectNowenStyles();
      for (const { code, anchor } of pending) {
        if (!ownedMap[code] && !ownedMap[code.toUpperCase()]) continue;
        if (anchor.querySelector(".nowen-card-owned-tag")) continue;
        const pos = getComputedStyle(anchor).position;
        if (pos === "static") anchor.style.position = "relative";
        const tag = document.createElement("span");
        tag.className = "nowen-card-owned-tag";
        tag.textContent = "✓ 已拥有";
        anchor.appendChild(tag);
      }
    });
  };

  const initFloatingBar = () => {
    if (document.getElementById("nowen-jav-floating-bar")) return;
    let extracted = null;
    try {
      extracted = extractPage();
    } catch {
      return;
    }
    if (!extracted) return;

    injectNowenStyles();

    const bar = document.createElement("div");
    bar.className = "nowen-floating-bar";
    bar.id = "nowen-jav-floating-bar";

    const label = document.createElement("span");
    const statusPill = document.createElement("span");
    statusPill.style.fontSize = "11px";
    statusPill.style.color = "#cbd5e1";

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "nowen-floating-btn";

    if (extracted.kind === "work") {
      const meta = extracted.metadata;
      label.textContent = `Nowen · ${meta.code}`;
      btn.textContent = "回填到 Nowen";
      btn.addEventListener("click", async () => {
        btn.disabled = true;
        btn.textContent = "抓取封面与短评...";
        let latestMeta = meta;
        try {
          const fresh = await extractPageAsync();
          if (fresh?.metadata) latestMeta = fresh.metadata;
        } catch {
          // fallback to initial metadata
        }
        chrome.runtime.sendMessage(
          { type: "NOWEN_QUICK_BACKFILL", metadata: latestMeta },
          (resp) => {
            btn.disabled = false;
            if (chrome.runtime.lastError) {
              btn.textContent = "回填失败";
              statusPill.textContent = chrome.runtime.lastError.message || "扩展通信异常";
              return;
            }
            if (resp?.ok) {
              btn.textContent = "已回填 ✓";
              btn.style.background = "#059669";
              const parts = [];
              if (resp.cover_transferred) parts.push("含封面直传");
              if (resp.danmaku_imported > 0) parts.push(`本次写入短评 ${resp.danmaku_imported} 条`);
              statusPill.textContent = parts.length ? parts.join(" · ") : "已同步";
              statusPill.style.color = "#34d399";
            } else {
              btn.textContent = "重试回填";
              statusPill.textContent = resp?.error || "回填失败";
              statusPill.style.color = "#fca5a5";
            }
          },
        );
      });

      chrome.runtime.sendMessage({ type: "NOWEN_CHECK_OWNED", code: meta.code }, (resp) => {
        if (chrome.runtime.lastError || !resp?.ok || !resp.owned) return;
        statusPill.textContent = "库内已拥有";
        statusPill.style.color = "#34d399";
        const heading = document.querySelector("h2.title, h3, .video-detail h2");
        if (heading && !heading.querySelector(".nowen-owned-badge")) {
          const badge = document.createElement("span");
          badge.className = "nowen-owned-badge";
          badge.textContent = "✓ Nowen 已拥有";
          heading.appendChild(badge);
        }
      });
    } else if (extracted.kind === "idol") {
      const idol = extracted.idol;
      const cupBadge = idol.cup ? ` · ${idol.cup}杯` : "";
      label.textContent = `Nowen 女优 · ${idol.chinese_name || idol.name}${cupBadge}`;
      btn.textContent = "回填女优到 Nowen";
      btn.addEventListener("click", () => {
        btn.disabled = true;
        btn.textContent = "回填档案与头像...";
        chrome.runtime.sendMessage(
          { type: "NOWEN_QUICK_BACKFILL_IDOL", idol: extractPage().idol },
          (resp) => {
            btn.disabled = false;
            if (chrome.runtime.lastError) {
              btn.textContent = "回填失败";
              statusPill.textContent = chrome.runtime.lastError.message || "扩展通信异常";
              return;
            }
            if (resp?.ok) {
              btn.textContent = "已回填 ✓";
              btn.style.background = "#059669";
              statusPill.textContent = resp.message || "已同步";
              statusPill.style.color = "#34d399";
            } else {
              btn.textContent = "重试回填";
              statusPill.textContent = resp?.error || "回填失败";
              statusPill.style.color = "#fca5a5";
            }
          },
        );
      });
    }

    bar.append(label, statusPill, btn);
    document.body.appendChild(bar);
  };

  const boot = async () => {
    await mirrorsReady;
    if (dynamicMirror && !mirrorSource) return;
    initFloatingBar();
    scanListOwnedBadges();
    const observer = new MutationObserver(() => {
      clearTimeout(scanListTimer);
      scanListTimer = setTimeout(scanListOwnedBadges, 400);
    });
    observer.observe(document.body, { childList: true, subtree: true });
  };

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot, { once: true });
  } else {
    boot();
  }
})();

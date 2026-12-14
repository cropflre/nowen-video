var NowenMirrors = (() => {
  const sources = Object.freeze({
    javdb: "JavDB", javbus: "JavBus", minnano: "Minnano-AV",
    avwiki: "AV-Wiki", zhwiki: "中文维基",
  });

  const parse = (inputs) => {
    const seen = new Map();
    const sites = {};
    const matches = [];
    for (const [source, name] of Object.entries(sources)) {
      for (const line of (inputs[source] || "").split(/\r?\n/)) {
        const value = line.trim();
        if (!value) continue;
        const invalid = () => new Error(name + "：请输入域名或 HTTP(S) 站点地址，不要填写路径、端口或通配符。");
        if (/[\s\\*?#@]/.test(value)) throw invalid();
        const raw = /^[a-z][a-z\d+.-]*:\/\//i.test(value) ? value : "https://" + value;
        if (!/^https?:\/\/[^/:]+\/?$/i.test(raw)) throw invalid();
        let url;
        try { url = new URL(raw); } catch { throw invalid(); }
        const host = url.hostname;
        if (!/^(?:[a-z\d](?:[a-z\d-]*[a-z\d])?\.)+[a-z\d](?:[a-z\d-]*[a-z\d])?$/i.test(host) && host !== "localhost") {
          throw invalid();
        }
        if (seen.has(url.origin)) {
          if (seen.get(url.origin) !== source) throw new Error(url.origin + " 已分配给另一来源。");
          continue;
        }
        if (matches.length >= 30) throw new Error("最多可配置 30 个不同的镜像站点。");
        seen.set(url.origin, source);
        (sites[source] ||= []).push(url.origin);
        matches.push(url.origin + "/*");
      }
    }
    return { sites, matches };
  };

  const sourceForOrigin = (sites, origin) => Object.keys(sources).find(
    (source) => Array.isArray(sites?.[source]) && sites[source].includes(origin),
  );
  return Object.freeze({ sources, parse, sourceForOrigin });
})();

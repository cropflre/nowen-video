(() => {
  const $ = (id) => document.getElementById(id);
  const update = (state) => {
    if (!state) return;
    const running = state.status === "running" || state.status === "pausing";
    $("batchStart").hidden = running || state.status === "paused";
    $("batchPause").hidden = state.status !== "running";
    $("batchResume").hidden = state.status !== "paused";
    $("batchFinish").hidden = state.status !== "paused";
    $("batchSource").disabled = running || state.status === "paused";
    if (state.source) $("batchSource").value = state.source;
    const counts = state.counts || {};
    $("batchStatus").textContent = (state.message || "") + (state.counts ?
      `
已补齐 ${counts.ok} 部，跳过 ${counts.skip} 部，失败 ${counts.fail} 部${counts.partial ? `（另有 ${counts.partial} 部部分完成）` : ""}` : "");
    const issues = state.issues || [];
    $("batchDetails").hidden = !issues.length;
    $("batchIssues").replaceChildren(...issues.map(({ code, message }) => {
      const li = document.createElement("li");
      li.textContent = `${code || "无可靠番号"}：${message}`;
      return li;
    }));
  };
  const request = async (action) => {
    try {
      const response = await chrome.runtime.sendMessage({ type: "NOWEN_BATCH", action, source: $("batchSource").value });
      if (!response?.ok) throw new Error(response?.error || "无法连接扩展后台");
      update(response.state);
    } catch (error) {
      $("batchStatus").textContent = error.message;
    }
  };
  $("batchStart").onclick = () => request("start");
  $("batchPause").onclick = () => request("pause");
  $("batchResume").onclick = () => request("resume");
  $("batchFinish").onclick = () => request("finish");
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "local" && changes.nowenBackfillBatch) update(changes.nowenBackfillBatch.newValue);
  });
  request("status");
})();

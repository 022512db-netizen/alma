const words = {
  en: { on: "Connected to Alma", off: "Not connected to Alma", onHint: "Alma works in tabs of its own, in an “Alma” group. Your tabs stay as they are.", offHint: "Check that Alma is running. This connects by itself.", more: "Advanced", port: "Port (empty finds it by itself)", save: "Save and reconnect" },
  zh: { on: "已连接 Alma", off: "未连接 Alma", onHint: "Alma 只在自己的 “Alma” 标签页组里操作，不会动你的标签页。", offHint: "请确认 Alma 正在运行，扩展会自动连接。", more: "高级", port: "端口（留空自动查找）", save: "保存并重连" },
  ja: { on: "Alma に接続済み", off: "Alma に未接続", onHint: "Alma は自分の「Alma」グループのタブだけを使います。あなたのタブには触れません。", offHint: "Alma が起動しているか確認してください。自動で接続します。", more: "詳細", port: "ポート（空欄で自動検出）", save: "保存して再接続" },
  ru: { on: "Подключено к Alma", off: "Нет связи с Alma", onHint: "Alma работает только в своей группе вкладок «Alma». Ваши вкладки остаются нетронутыми.", offHint: "Проверьте, что Alma запущена. Подключение произойдёт само.", more: "Дополнительно", port: "Порт (пусто — найти автоматически)", save: "Сохранить и подключиться" },
};
const say = words[navigator.language.slice(0, 2).toLowerCase()] || words.en;
const el = (id) => document.getElementById(id);

async function show() {
  const { status } = await chrome.storage.session.get("status");
  const on = !!(status && status.connected);
  el("dot").classList.toggle("on", on);
  el("state").textContent = on ? say.on : say.off;
  el("hint").textContent = on ? say.onHint : say.offHint;
}

el("more").textContent = say.more;
el("portLabel").textContent = say.port;
el("save").textContent = say.save;
chrome.storage.local.get(["relayPort", "pinned"]).then(({ relayPort, pinned }) => { el("port").value = pinned ? relayPort : ""; });
el("save").addEventListener("click", async () => {
  const port = Number(el("port").value.trim());
  if (port > 0 && port < 65536) await chrome.storage.local.set({ relayPort: port, pinned: true });
  else await chrome.storage.local.remove("pinned");
  chrome.runtime.sendMessage({ type: "reconnect" }).catch(() => {});
});
chrome.storage.onChanged.addListener((c, area) => { if (area === "session" && c.status) show(); });
show();

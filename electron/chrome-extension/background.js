// Alma Browser: Alma's server on this computer hands this extension what
// its agents do in the browser, and it carries that out in tabs of their
// own (agent.js), signed in to whatever the user is.
//
// Two kinds of calls come over the one socket. An agent's carry its
// session, and stay in its tab group. A person's own (Remote Browser on
// their phone, a link opened for them) carry none, and act in the tab they
// picked.

import { attach, attachedTabs, capture, detach, dropKept, forget, keep, onAttached, release, send, state } from "./cdp.js";
import { closeOwn, listed, open, ours, run, said, tabFor } from "./agent.js";

const VERSION = chrome.runtime.getManifest().version;
const PORT = 23001;

// ---- the connection to Alma ----------------------------------------------

let ws = null;
let retry = 1000;
let connecting = false;
let lastHeard = 0;

const saved = (keys) => chrome.storage.local.get(keys).catch(() => ({}));

// the port and token Alma wrote beside this file when it put the extension
// on disk, read anew each time: Alma may have written them again since
async function written() {
  try { return await (await fetch(chrome.runtime.getURL("config.json"), { cache: "no-store" })).json(); } catch { return {}; }
}

// where is Alma's server: the port set in the popup, else the ones it may
// be on. The first that answers says its token too.
async function where() {
  const { relayPort, authToken, pinned } = await saved(["relayPort", "authToken", "pinned"]);
  const file = await written();
  const ports = pinned && relayPort ? [relayPort] : [file.port, relayPort, PORT];
  for (const port of new Set(ports.map(Number).filter((p) => p > 0))) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/api/browser-relay/config`, { signal: AbortSignal.timeout(3000) });
      if (!r.ok) continue;
      const c = await r.json();
      if (!c || !c.token) continue;
      const at = { port: pinned ? port : c.port || port, token: c.token };
      if (at.port !== relayPort || at.token !== authToken) await chrome.storage.local.set({ relayPort: at.port, authToken: at.token }).catch(() => {});
      return at;
    } catch {}
  }
  return { port: relayPort || file.port || PORT, token: authToken || file.token || "" };
}

async function connect() {
  if (connecting || (ws && ws.readyState <= 1)) return;
  connecting = true;
  const { port, token } = await where();
  let s;
  try {
    s = new WebSocket(`ws://127.0.0.1:${port}/ws/browser-relay?token=${encodeURIComponent(token)}`);
  } catch {
    connecting = false;
    setStatus({ connected: false, port });
    return later();
  }
  ws = s;
  // a socket that never opens is given up, so the next try can start
  const slow = setTimeout(() => { if (s.readyState === 0) s.close(); }, 20000);
  s.onopen = () => {
    clearTimeout(slow);
    connecting = false;
    retry = 1000;
    lastHeard = Date.now();
    say({ type: "hello", version: VERSION, agent: navigator.userAgent });
    say({ type: "status", attachedTabs: attachedTabs() });
    setStatus({ connected: true, port });
  };
  s.onmessage = (ev) => {
    lastHeard = Date.now();
    let m;
    try { m = JSON.parse(ev.data); } catch { return; }
    if (m.type === "ping") return say({ type: "pong" });
    if (!m.id || !m.method) return;
    const answer = (a) => { if (s.readyState === 1) s.send(JSON.stringify({ id: m.id, ...a })); };
    command(m.method, m.params || {}).then(
      (result) => answer({ result }),
      (e) => answer({ error: { message: (e && e.message) || String(e), ...(e && e.code ? { code: e.code } : {}) } }),
    );
  };
  s.onclose = () => {
    clearTimeout(slow);
    if (ws !== s) return;
    connecting = false;
    ws = null;
    dropKept(); // nobody watches from a phone any more
    setStatus({ connected: false, port });
    later();
  };
  s.onerror = () => {};
}

function say(m) {
  if (ws && ws.readyState === 1) ws.send(JSON.stringify(m));
}

let timer = 0;
function later() {
  clearTimeout(timer);
  timer = setTimeout(connect, retry);
  retry = Math.min(retry * 2, 15000);
}

function again() {
  retry = 1000;
  if (ws) ws.close();
  else connect();
}

function setStatus(s) {
  chrome.storage.session.set({ status: { ...s, at: Date.now() } }).catch(() => {});
  chrome.action.setBadgeText({ text: s.connected ? "" : "off" }).catch(() => {});
  chrome.action.setBadgeBackgroundColor({ color: "#8a8a8a" }).catch(() => {});
}

onAttached(() => say({ type: "status", attachedTabs: attachedTabs() }));

// a message every 20s keeps the service worker alive while connected; a
// server that went silent is let go for a new socket. The alarm brings the
// worker back to connect when Chrome stopped it.
setInterval(() => {
  if (!ws || ws.readyState !== 1) return;
  if (Date.now() - lastHeard > 60000) return again();
  say({ type: "ping" });
}, 20000);
chrome.alarms.create("alma-reconnect", { periodInMinutes: 0.5 });
chrome.alarms.onAlarm.addListener(() => connect());
chrome.runtime.onStartup.addListener(() => connect());
chrome.runtime.onInstalled.addListener(() => connect());
chrome.runtime.onMessage.addListener((m, _s, reply) => {
  if (m && m.type === "reconnect") {
    again();
    reply({ ok: true });
  }
});

// ---- commands --------------------------------------------------------------

// plainChromium is a browser that names no brand but Chromium's own (or is
// Chrome for Testing): the ones that still take --load-extension.
function plainChromium() {
  const brands = (navigator.userAgentData?.brands || []).map((b) => b.brand);
  return !brands.some((b) => !/^(Chromium|HeadlessChrome|Google Chrome for Testing)$|not.*brand/i.test(b));
}

async function command(method, p) {
  const session = p.session;
  switch (method) {
    case "agent.call":
      return run({ tool: p.tool, session, args: p.args });

    // the tab an agent's call works in, which is never one of the user's:
    // one it names is opened again in a tab of its own
    case "agent.tab": {
      const tabId = await tabFor(session || "default", { tab: p.tabId });
      const note = said.get(session || "default");
      said.delete(session || "default");
      return { tabId, ...(note ? { note } : {}) };
    }

    case "ext.reload":
      // an unpacked extension is read from its folder again; the answer goes
      // out first. A plain Chromium may have it from --load-extension, with
      // developer mode off: a reload there turns it off, so it is left for
      // the browser's next start, which reads the folder anyway.
      if (plainChromium()) return { version: VERSION, later: true };
      setTimeout(() => chrome.runtime.reload(), 200);
      return { version: VERSION };

    case "tabs.list":
      return listed(session);

    case "tabs.create": {
      const url = p.url || "about:blank";
      const tab = session ? await open(session, url, p.active === true) : await chrome.tabs.create({ url, active: p.active !== false });
      return { id: tab.id, url: tab.url || tab.pendingUrl, title: tab.title, windowId: tab.windowId };
    }

    case "tabs.close":
      need(p, "tabId");
      if (session) await closeOwn(p.tabId);
      else await chrome.tabs.remove(p.tabId).catch(async (e) => {
        // one that was gone already isn't attached either
        if (!(await chrome.tabs.get(p.tabId).catch(() => null))) forget(p.tabId);
        throw e;
      });
      return { success: true, tabId: p.tabId };

    case "tabs.navigate": {
      need(p, "tabId", "url");
      const own = !session || (await ours(await chrome.tabs.get(p.tabId)));
      // the user's tab stays where it is: the address opens in the agent's
      const tab = own ? await chrome.tabs.update(p.tabId, { url: p.url }) : await open(session, p.url, false);
      return { id: tab.id, url: tab.url || tab.pendingUrl, title: tab.title };
    }

    case "tabs.screenshot":
      return screenshot(p.tabId || (session ? await tabFor(session, {}) : await shown()));

    case "debugger.attach": {
      need(p, "tabId");
      if (state(p.tabId).attached) return { alreadyAttached: true };
      await attach(p.tabId);
      return { attached: true };
    }

    case "debugger.detach":
      need(p, "tabId");
      if (!state(p.tabId).attached) return { alreadyDetached: true };
      await detach(p.tabId);
      return { detached: true };

    case "cdp.send": {
      need(p, "tabId", "method");
      // an agent's never goes to a tab of the user's, whatever Alma asks
      if (session && !(await ours(await chrome.tabs.get(p.tabId)))) throw new Error("That tab is the user's own: an agent works in tabs of its own.");
      const t = await attach(p.tabId);
      if (!session) t.person = true;
      try {
        return (await send(p.tabId, p.method, p.params || {})) || {};
      } finally {
        if (p.method === "Page.startScreencast") keep(p.tabId, true);
        else if (p.method === "Page.stopScreencast") keep(p.tabId, false);
        else release(p.tabId);
      }
    }
  }
  throw new Error(`Unknown method: ${method}`);
}

function need(p, ...names) {
  for (const n of names) if (!p[n]) throw new Error(`${n} is required`);
}

async function shown() {
  const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
  if (!tab) throw new Error("No active tab found");
  return tab.id;
}

async function screenshot(tabId) {
  const t = await attach(tabId);
  try {
    const shot = await capture(t, { format: "jpeg", quality: 80 });
    if (!shot) throw new Error("the tab wasn't drawn in 20s");
    const m = await send(tabId, "Page.getLayoutMetrics").catch(() => ({}));
    const view = m.cssVisualViewport || m.visualViewport || {};
    const tab = await chrome.tabs.get(tabId);
    return { success: true, image_base64: shot.data, width: view.clientWidth || 0, height: view.clientHeight || 0, url: tab.url || "", title: tab.title || "", tabId };
  } finally {
    release(tabId);
  }
}

// what a page a person drives tells back (its picture, what their taps
// called): the network's chatter, watched to know when a page is quiet,
// stays here
chrome.debugger.onEvent.addListener((src, method, params) => {
  if (!src.tabId || src.sessionId || method.startsWith("Network.")) return;
  if (state(src.tabId).person) say({ type: "cdp_event", tabId: src.tabId, method, params: params || {} });
});

connect();

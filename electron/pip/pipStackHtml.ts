/**
 * The PIP panel's renderer document.
 *
 * Preload-free by design (the panel must never hold app privileges): it polls
 * the local frame endpoint over HTTP and "navigates" to sentinel URLs for its
 * controls, which the main process intercepts.
 *
 * Chrome philosophy follows Codex: content-first. The frame fills a rounded,
 * native-vibrancy surface; the whole surface drags; the controls ("control fog")
 * and the item switcher only fade in on hover. Nothing is drawn when a single
 * item is present — no tab bar, no title.
 */

export interface PipStackHtmlItem {
    id: string;
    kind: 'browser' | 'computer';
    label: string;
    completing: boolean;
}

export interface PipStackHtmlArgs {
    items: PipStackHtmlItem[];
    activeId: string | null;
    apiBase: string;
    focusSentinel: string;
    selectSentinel: string;
    closeItemSentinel: string;
}

const esc = (s: string): string => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

const KIND_ICON: Record<'browser' | 'computer', string> = {
    // Globe
    browser:
        '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8"/><path d="M12 3a15 15 0 0 1 0 18a15 15 0 0 1 0-18"/></svg>',
    // Display
    computer:
        '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="4" width="19" height="12.5" rx="2"/><path d="M9 20.5h6M12 16.5v4"/></svg>',
};

export function pipStackHtml(args: PipStackHtmlArgs): string {
    const { items, activeId, apiBase, focusSentinel, selectSentinel, closeItemSentinel } = args;
    const active = items.find(i => i.id === activeId) ?? items[items.length - 1] ?? null;
    const multi = items.length > 1;

    const switcher = multi
        ? `<div id="switcher">${items
              .map(
                  i =>
                      `<button class="chip${i.id === active?.id ? ' on' : ''}" data-select="${esc(i.id)}" title="${esc(i.label)}">
                        <span class="chip-ico">${KIND_ICON[i.kind]}</span><span class="chip-label">${esc(i.label)}</span>
                       </button>`
              )
              .join('')}</div>`
        : '';

    return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { width: 100%; height: 100%; overflow: hidden; background: transparent;
    font: 12px/1.4 -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
    -webkit-user-select: none; user-select: none; cursor: default; }

  /* The whole surface drags — it is a view-only mirror. Controls opt out. */
  #stage { position: absolute; inset: 0; -webkit-app-region: drag; overflow: hidden; }

  #shot { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain;
    object-position: top center; opacity: 0; transition: opacity .18s ease; }
  #shot.on { opacity: 1; }

  /* Completion effect (Codex PIPStackItemCompletionEffect): scale + fade away. */
  #stage.done #shot { opacity: 0; transform: scale(.94); transition: opacity .38s ease, transform .38s cubic-bezier(.22,1,.36,1); }
  #stage.done #idle { opacity: 0; }

  /* The agent's pointer, drawn INSIDE this panel — Codex hands its cursor
     position to the PIP content rather than painting on the user's desktop.
     A ring over someone's real screen reads as the agent seizing their mouse. */
  #agent-cursor { position: absolute; width: 22px; height: 22px; margin: -11px 0 0 -11px;
    border-radius: 50%; pointer-events: none; opacity: 0;
    border: 2px solid rgba(255,255,255,0.9);
    box-shadow: 0 0 0 1px rgba(0,0,0,0.35), 0 1px 6px rgba(0,0,0,0.45);
    transition: left .12s ease, top .12s ease, opacity .2s ease; }
  #agent-cursor.on { opacity: 1; }
  #agent-cursor::after { content: ''; position: absolute; inset: 7px; border-radius: 50%;
    background: rgba(255,255,255,0.95); }

  #idle { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center;
    color: rgba(255,255,255,0.5); font-size: 12px; letter-spacing: .1px; transition: opacity .2s ease; }

  /* "Control fog": fades in on hover only. */
  #ctrls { position: absolute; top: 8px; right: 8px; display: flex; gap: 5px;
    -webkit-app-region: no-drag; opacity: 0; transform: translateY(-2px);
    transition: opacity .16s ease, transform .16s ease; }
  body:hover #ctrls { opacity: 1; transform: none; }
  .btn { width: 24px; height: 24px; display: flex; align-items: center; justify-content: center;
    border: none; border-radius: 7px; cursor: pointer; color: rgba(255,255,255,0.9);
    background: rgba(28,28,30,0.55); -webkit-backdrop-filter: blur(12px); backdrop-filter: blur(12px);
    transition: background .14s ease; }
  .btn:hover { background: rgba(28,28,30,0.8); }
  .btn svg { width: 13px; height: 13px; display: block; }

  /* Stack switcher — only when more than one presentation is live. */
  #switcher { position: absolute; left: 8px; bottom: 8px; right: 8px; display: flex; gap: 4px;
    -webkit-app-region: no-drag; opacity: 0; transform: translateY(3px);
    transition: opacity .16s ease, transform .16s ease; overflow-x: auto; scrollbar-width: none; }
  #switcher::-webkit-scrollbar { display: none; }
  body:hover #switcher { opacity: 1; transform: none; }
  .chip { display: flex; align-items: center; gap: 4px; max-width: 148px; flex: 0 0 auto;
    padding: 3px 8px; border: none; border-radius: 999px; cursor: pointer;
    color: rgba(255,255,255,0.72); background: rgba(28,28,30,0.55);
    -webkit-backdrop-filter: blur(12px); backdrop-filter: blur(12px);
    font: inherit; font-size: 11px; transition: background .14s ease, color .14s ease; }
  .chip:hover { background: rgba(28,28,30,0.8); color: #fff; }
  .chip.on { background: rgba(255,255,255,0.9); color: #1c1c1e; }
  .chip-ico { display: flex; }
  .chip-ico svg { width: 11px; height: 11px; display: block; }
  .chip-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
</head>
<body>
<div id="stage"${active?.completing ? ' class="done"' : ''}>
  <div id="idle">${active ? esc(active.kind === 'computer' ? 'Waiting for the screen…' : 'Waiting for the page…') : 'Nothing to show'}</div>
  <img id="shot" />
  <div id="agent-cursor"></div>
  <div id="ctrls">
    <button class="btn" id="expand" title="Bring Alma to the front">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6"/><path d="M9 21H3v-6"/><path d="M21 3l-7 7"/><path d="M3 21l7-7"/></svg>
    </button>
    <button class="btn" id="close" title="Close">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="M6 6l12 12"/></svg>
    </button>
  </div>
  ${switcher}
</div>
<script>
  const ACTIVE_ID = ${JSON.stringify(active?.id ?? null)};
  const API = ${JSON.stringify(apiBase)};
  const FOCUS = ${JSON.stringify(focusSentinel)};
  const SELECT = ${JSON.stringify(selectSentinel)};
  const CLOSE_ITEM = ${JSON.stringify(closeItemSentinel)};
  const COMPLETING = ${JSON.stringify(!!active?.completing)};

  document.getElementById('expand').addEventListener('click', () => { location.href = FOCUS; });
  // Closing the last item closes the panel; with a stack it retires just this one.
  document.getElementById('close').addEventListener('click', () => {
    if (${JSON.stringify(items.length)} > 1 && ACTIVE_ID) location.href = CLOSE_ITEM + encodeURIComponent(ACTIVE_ID);
    else window.close();
  });
  for (const chip of document.querySelectorAll('[data-select]')) {
    chip.addEventListener('click', () => { location.href = SELECT + encodeURIComponent(chip.dataset.select); });
  }

  const img = document.getElementById('shot');
  const idle = document.getElementById('idle');
  const agentCursor = document.getElementById('agent-cursor');
  let alive = true;
  async function poll() {
    if (!alive || !ACTIVE_ID || COMPLETING) return;
    try {
      const r = await fetch(API + '/api/pip/frame?item=' + encodeURIComponent(ACTIVE_ID), { cache: 'no-store' });
      if (r.ok) {
        const b = await r.json();
        if (b.success && b.image_base64) {
          img.src = 'data:image/jpeg;base64,' + b.image_base64;
          img.classList.add('on');
          idle.style.display = 'none';
          // Map the 0…1 point onto the letterboxed image box (object-fit: contain),
          // so the marker sits on the pixel the agent actually touched.
          if (b.cursor && img.naturalWidth > 0) {
            const bw = img.clientWidth, bh = img.clientHeight;
            const scale = Math.min(bw / img.naturalWidth, bh / img.naturalHeight);
            const dw = img.naturalWidth * scale, dh = img.naturalHeight * scale;
            const ox = (bw - dw) / 2, oy = 0; // object-position: top center
            agentCursor.style.left = (ox + b.cursor.x * dw) + 'px';
            agentCursor.style.top = (oy + b.cursor.y * dh) + 'px';
            agentCursor.classList.add('on');
          } else {
            agentCursor.classList.remove('on');
          }
        } else {
          img.classList.remove('on');
          idle.style.display = 'flex';
        }
      }
    } catch {}
    setTimeout(poll, 220);
  }
  window.addEventListener('beforeunload', () => { alive = false; });
  poll();
</script>
</body>
</html>`;
}

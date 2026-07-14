import { BrowserWindow, screen } from 'electron';

/**
 * Picture-in-Picture for the in-app browser (artifact Preview panel).
 *
 * A small, always-on-top, all-Spaces floating window that mirrors the in-app
 * <webview> live, so the user can watch the agent drive the page while working
 * in another app — without switching back to Alma. This is the direct analog of
 * Codex's Computer Use "Picture in Picture".
 *
 * Codex detaches the live browser webContents into a natively-composited overlay
 * (a `vibrancy` material window). Alma runs a stock <webview> (not a
 * reparentable WebContentsView), so instead we mirror it by polling small JPEG
 * frames (CDP Page.captureScreenshot via iabManager) — same screenshot-poll
 * approach as computer-use-pip.ts.
 *
 * Chrome philosophy (matching Codex): content-first. No title bar, no status
 * dot, no label. The mirrored page fills a rounded, native-vibrancy window;
 * the only control — a close button — fades in on hover. Drag anywhere to move,
 * drag edges to resize.
 */

let win: BrowserWindow | null = null;
let activeWorkspace: string | undefined;

const FOCUS_SENTINEL = 'https://alma.pip.local/focus-main';

function pipHtml(workspace: string | undefined): string {
    const wsQuery = workspace ? `?workspace=${encodeURIComponent(workspace)}` : '';
    return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { width: 100%; height: 100%; overflow: hidden; background: transparent;
    font: 12px/1.4 -apple-system, BlinkMacSystemFont, system-ui, sans-serif; -webkit-user-select: none; user-select: none; cursor: default; }
  /* Whole surface is draggable (it's a view-only mirror); controls opt out. */
  #stage { position: absolute; inset: 0; -webkit-app-region: drag; overflow: hidden; }
  #shot { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; object-position: top center;
    opacity: 0; transition: opacity .18s ease; }
  #shot.on { opacity: 1; }
  /* Idle state sits on the native vibrancy material — no card, no decoration. */
  #idle { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center;
    color: rgba(255,255,255,0.5); font-size: 12px; letter-spacing: .1px; }
  /* Controls: fade in on hover, top-right, translucent — no glow, no label. */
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
</style>
</head>
<body>
<div id="stage">
  <div id="idle">Waiting for the preview…</div>
  <img id="shot" />
  <div id="ctrls">
    <button class="btn" id="expand" title="Bring Alma to the front">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6"/><path d="M9 21H3v-6"/><path d="M21 3l-7 7"/><path d="M3 21l7-7"/></svg>
    </button>
    <button class="btn" id="close" title="Close">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="M6 6l12 12"/></svg>
    </button>
  </div>
</div>
<script>
  document.getElementById('close').addEventListener('click', () => window.close());
  document.getElementById('expand').addEventListener('click', () => { location.href = '${FOCUS_SENTINEL}'; });
  const img = document.getElementById('shot');
  const idle = document.getElementById('idle');
  let alive = true;
  async function poll() {
    if (!alive) return;
    try {
      const r = await fetch('http://localhost:23001/api/iab/pip/frame${wsQuery}', { cache: 'no-store' });
      if (r.ok) {
        const b = await r.json();
        if (b.success && b.image_base64) {
          img.src = 'data:image/jpeg;base64,' + b.image_base64;
          img.classList.add('on');
          idle.style.display = 'none';
        } else {
          img.classList.remove('on');
          idle.style.display = 'flex';
        }
      }
    } catch {}
    setTimeout(poll, 250);
  }
  window.addEventListener('beforeunload', () => { alive = false; });
  poll();
</script>
</body>
</html>`;
}

/** Bring the main Alma window to the front (the PIP's "expand" affordance). */
function focusMainWindow(): void {
    for (const w of BrowserWindow.getAllWindows()) {
        if (w === win || w.isDestroyed()) continue;
        if (w.isMinimized()) w.restore();
        w.show();
        w.focus();
        break;
    }
}

/** Open (or refocus) the Preview PIP mirroring the given workspace's in-app browser. */
export function showPreviewPip(workspace?: string): void {
    activeWorkspace = workspace;
    if (win && !win.isDestroyed()) {
        win.loadURL('data:text/html;charset=utf-8,' + encodeURIComponent(pipHtml(activeWorkspace)));
        win.showInactive();
        return;
    }
    const display = screen.getPrimaryDisplay();
    const w = 380;
    const h = 250;
    const margin = 16;
    win = new BrowserWindow({
        width: w,
        height: h,
        minWidth: 220,
        minHeight: 150,
        x: display.workArea.x + display.workArea.width - w - margin,
        y: display.workArea.y + margin,
        frame: false,
        resizable: true,
        alwaysOnTop: true,
        skipTaskbar: true,
        hasShadow: true,
        roundedCorners: true,
        // Native macOS frosted material for the letterbox / idle surface — the
        // elegant, native-feeling backdrop Codex uses (vibrancy). Ignored off mac.
        vibrancy: 'hud',
        visualEffectState: 'active',
        show: false,
        // Fallback backdrop if the OS can't composite vibrancy — a clean dark
        // panel, never pure black. Ignored on macOS when vibrancy renders.
        backgroundColor: '#1c1c1e',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
        },
    });
    // Stay with the user across Spaces / full-screen apps — the whole point.
    win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
    win.setAlwaysOnTop(true, 'floating');
    // The "expand" control navigates to a sentinel URL; intercept it to focus
    // Alma instead of actually navigating (keeps the PIP renderer preload-free).
    win.webContents.on('will-navigate', (e, url) => {
        if (url.startsWith(FOCUS_SENTINEL)) {
            e.preventDefault();
            focusMainWindow();
        }
    });
    win.loadURL('data:text/html;charset=utf-8,' + encodeURIComponent(pipHtml(activeWorkspace)));
    win.once('ready-to-show', () => win?.showInactive());
    win.on('closed', () => {
        win = null;
        activeWorkspace = undefined;
    });
}

export function hidePreviewPip(): void {
    if (win && !win.isDestroyed()) win.close();
    win = null;
    activeWorkspace = undefined;
}

export function isPreviewPipOpen(): boolean {
    return !!(win && !win.isDestroyed());
}

export function getPreviewPipWorkspace(): string | undefined {
    return activeWorkspace;
}

import { BrowserWindow, screen } from 'electron';

/**
 * Picture-in-Picture for the in-app browser (artifact Preview panel).
 *
 * A small, always-on-top, all-Spaces, frameless BrowserWindow that mirrors the
 * in-app <webview> live, so the user can watch the agent drive the page while
 * working in another app — without keeping Alma frontmost or the artifact panel
 * open. This is the direct analog of Codex's Computer Use "Picture in Picture":
 * Codex detaches the live browser webContents into an always-on-top host; we run
 * a stock <webview> (not a reparentable WebContentsView), so instead we mirror
 * it by polling small JPEG frames (CDP Page.captureScreenshot via iabManager)
 * — the same screenshot-poll approach as computer-use-pip.ts.
 *
 * The window content is a single self-contained HTML page (data: URL, no extra
 * renderer bundle) that polls `/api/iab/pip/frame?workspace=<id>` and swaps an
 * <img>. Frameless with a draggable header + an in-window close button
 * (window.close(), no preload needed).
 */

let win: BrowserWindow | null = null;
let activeWorkspace: string | undefined;

function pipHtml(workspace: string | undefined): string {
    const wsQuery = workspace ? `?workspace=${encodeURIComponent(workspace)}` : '';
    return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { width: 100%; height: 100%; background: transparent; overflow: hidden; font: 12px -apple-system, system-ui; }
  #card { position: absolute; inset: 0; border-radius: 10px; overflow: hidden;
    background: #0c0c0e; box-shadow: 0 8px 32px rgba(0,0,0,0.45); border: 1px solid rgba(255,255,255,0.1); display: flex; flex-direction: column; }
  #bar { -webkit-app-region: drag; flex: none; display: flex; align-items: center; gap: 6px;
    padding: 5px 8px; color: #dcdfe4; background: rgba(20,22,26,0.96); border-bottom: 1px solid rgba(255,255,255,0.07); }
  #bar .dot { flex: none; width: 6px; height: 6px; background: #34d399; border-radius: 50%; box-shadow: 0 0 8px #34d399; }
  #ttl { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; color: #c1c6d0; }
  #x { -webkit-app-region: no-drag; flex: none; width: 18px; height: 18px; border: none; border-radius: 5px; cursor: pointer;
    background: transparent; color: #8b92a4; font-size: 15px; line-height: 1; display: flex; align-items: center; justify-content: center; }
  #x:hover { background: rgba(255,255,255,0.1); color: #fff; }
  #view { position: relative; flex: 1; min-height: 0; background: #fff; }
  #shot { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; object-position: top; display: none; background: #fff; }
  #empty { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; color: rgba(255,255,255,0.4); background: #0c0c0e; }
</style>
</head>
<body>
<div id="card">
  <div id="bar"><span class="dot"></span><span id="ttl">Alma · Preview</span><button id="x" title="Close">×</button></div>
  <div id="view">
    <div id="empty">Waiting for the Preview panel…</div>
    <img id="shot" />
  </div>
</div>
<script>
  document.getElementById('x').addEventListener('click', () => window.close());
  const img = document.getElementById('shot');
  const empty = document.getElementById('empty');
  const ttl = document.getElementById('ttl');
  let alive = true;
  async function poll() {
    if (!alive) return;
    try {
      const r = await fetch('http://localhost:23001/api/iab/pip/frame${wsQuery}', { cache: 'no-store' });
      if (r.ok) {
        const b = await r.json();
        if (b.success && b.image_base64) {
          img.src = 'data:image/jpeg;base64,' + b.image_base64;
          img.style.display = 'block';
          empty.style.display = 'none';
          if (b.title || b.url) ttl.textContent = b.title || b.url;
        } else {
          img.style.display = 'none';
          empty.style.display = 'flex';
          empty.textContent = 'Waiting for the Preview panel…';
        }
      }
    } catch {}
    setTimeout(poll, 280);
  }
  window.addEventListener('beforeunload', () => { alive = false; });
  poll();
</script>
</body>
</html>`;
}

/** Open (or refocus) the Preview PIP mirroring the given workspace's in-app browser. */
export function showPreviewPip(workspace?: string): void {
    activeWorkspace = workspace;
    if (win && !win.isDestroyed()) {
        // Re-point at the (possibly new) workspace and bring it forward.
        win.loadURL('data:text/html;charset=utf-8,' + encodeURIComponent(pipHtml(activeWorkspace)));
        win.showInactive();
        return;
    }
    const display = screen.getPrimaryDisplay();
    const w = 384;
    const h = 260;
    const margin = 16;
    win = new BrowserWindow({
        width: w,
        height: h,
        minWidth: 240,
        minHeight: 170,
        x: display.workArea.x + display.workArea.width - w - margin,
        y: display.workArea.y + margin,
        frame: false,
        transparent: false,
        resizable: true,
        alwaysOnTop: true,
        skipTaskbar: true,
        hasShadow: true,
        show: false,
        backgroundColor: '#0c0c0e',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
        },
    });
    // Stay with the user across Spaces / full-screen apps — the whole point.
    win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
    win.setAlwaysOnTop(true, 'floating');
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

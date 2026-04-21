import { BrowserWindow, screen } from 'electron';
import * as fs from 'node:fs';
import * as path from 'node:path';

/**
 * Picture-in-picture preview for Computer Use.
 *
 * A small, always-on-top, click-through, frameless BrowserWindow that
 * shows whatever the Computer Use daemon last screenshotted. The window
 * content is a one-file HTML page (served via a `data:` URL so we don't
 * need to ship another renderer bundle) that polls for the latest
 * screenshot every 500ms and replaces an <img> src.
 *
 * Codex's equivalent feature is their PIP mode, which shows whichever
 * background app Alma is currently driving. Same idea here — the user
 * gets a live feed without the target app ever coming to the front.
 *
 * Screenshot source: the MCP server writes post-action screenshots to
 * `/tmp/alma-cu-state-*.jpg` (see computer-use/src/Daemon.swift's
 * `get_app_state` handler). We just find the newest match.
 */

let win: BrowserWindow | null = null;

const PIP_HTML = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { width: 100%; height: 100%; background: transparent; -webkit-app-region: drag; overflow: hidden; }
  #card {
    position: absolute; inset: 0; border-radius: 10px; overflow: hidden;
    background: rgba(0, 0, 0, 0.82);
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.4);
    border: 1px solid rgba(255, 255, 255, 0.1);
  }
  #label {
    position: absolute; top: 0; left: 0; right: 0;
    padding: 6px 10px; font: 11px -apple-system, system-ui;
    color: #fff; background: linear-gradient(to bottom, rgba(0,0,0,0.8), transparent);
    z-index: 2; display: flex; align-items: center; gap: 6px;
  }
  #label .dot { width: 6px; height: 6px; background: #34d399; border-radius: 50%; box-shadow: 0 0 8px #34d399; }
  #shot { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; }
  #empty { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center;
    color: rgba(255,255,255,0.4); font: 12px -apple-system, system-ui; }
</style>
</head>
<body>
<div id="card">
  <div id="label"><span class="dot"></span><span>Alma · Computer Use</span></div>
  <div id="empty">Waiting for activity…</div>
  <img id="shot" style="display:none" />
</div>
<script>
  let lastMtime = 0;
  async function poll() {
    try {
      const r = await fetch('http://localhost:23001/api/computer-use/pip/latest?since=' + lastMtime, { cache: 'no-store' });
      if (r.ok) {
        const body = await r.json();
        if (body.path && body.mtime_ms > lastMtime) {
          lastMtime = body.mtime_ms;
          const img = document.getElementById('shot');
          img.src = 'file://' + body.path + '?t=' + lastMtime;
          img.style.display = 'block';
          document.getElementById('empty').style.display = 'none';
        }
      }
    } catch {}
    setTimeout(poll, 500);
  }
  poll();
</script>
</body>
</html>`;

/** Return the newest /tmp/alma-cu-state-*.jpg by mtime, or null. */
export function findLatestPipScreenshot(): { path: string; mtimeMs: number } | null {
    try {
        const entries = fs.readdirSync('/tmp');
        let best: { path: string; mtimeMs: number } | null = null;
        for (const name of entries) {
            if (!name.startsWith('alma-cu-state-') || !name.endsWith('.jpg')) continue;
            const full = path.join('/tmp', name);
            try {
                const st = fs.statSync(full);
                if (!best || st.mtimeMs > best.mtimeMs) {
                    best = { path: full, mtimeMs: st.mtimeMs };
                }
            } catch {
                /* skip unreadable */
            }
        }
        return best;
    } catch {
        return null;
    }
}

/** Open the PIP window (or focus it if already open). Idempotent. */
export function showPipWindow(): void {
    if (win && !win.isDestroyed()) {
        win.show();
        return;
    }
    const display = screen.getPrimaryDisplay();
    const w = 320;
    const h = 220;
    const margin = 16;
    win = new BrowserWindow({
        width: w,
        height: h,
        x: display.workArea.x + display.workArea.width - w - margin,
        y: display.workArea.y + margin,
        frame: false,
        transparent: true,
        resizable: true,
        alwaysOnTop: true,
        skipTaskbar: true,
        hasShadow: false,
        focusable: false,
        show: false,
        backgroundColor: '#00000000',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
        },
    });
    // Visible on all Spaces — the whole point of the PIP is that it
    // stays with the user as they switch Spaces.
    win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
    win.setAlwaysOnTop(true, 'floating');
    // Click-through so the user can keep using their frontmost app
    // without accidentally interacting with the PIP.
    win.setIgnoreMouseEvents(true, { forward: true });

    win.loadURL('data:text/html;charset=utf-8,' + encodeURIComponent(PIP_HTML));
    win.once('ready-to-show', () => {
        win?.show();
    });
    win.on('closed', () => {
        win = null;
    });
}

export function hidePipWindow(): void {
    if (win && !win.isDestroyed()) {
        win.close();
    }
    win = null;
}

export function isPipWindowOpen(): boolean {
    return !!(win && !win.isDestroyed());
}

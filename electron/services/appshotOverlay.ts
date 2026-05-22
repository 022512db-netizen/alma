import { BrowserWindow, screen } from 'electron';
import { promises as fsp } from 'node:fs';
import * as os from 'node:os';
import path from 'node:path';

/**
 * "Fly to composer" overlay — Alma's analogue of Codex's NSWindow Appshot
 * transition. After a successful capture, we briefly stage the screenshot
 * over the user's screen and slide it to the main chat window's composer
 * attachment tray, then dissolve. The actual chip is committed by the
 * renderer once the overlay closes.
 *
 * Why an Electron overlay instead of a native NSWindow:
 *   - Keeps the animation in one process (renderer), so timing / easing /
 *     image scaling all run on the same compositor as the rest of Alma.
 *   - Avoids a second native helper bundle for what is ultimately a
 *     visual sugar layer. The daemon already does the hard parts
 *     (ScreenCaptureKit + AX).
 *
 * Window setup:
 *   - Frameless, transparent, focusable: false, alwaysOnTop with
 *     `screen-saver` level so it floats above full-screen apps.
 *   - Covers the union of all displays (so source/dest coords are valid
 *     no matter which monitor the user is on).
 *   - Ignores mouse events end-to-end so the user can keep working
 *     during the ~600ms animation.
 */

let activeOverlay: BrowserWindow | null = null;

export interface OverlayRequest {
    requestId: string;
    sourceFrameScreen: { x: number; y: number; width: number; height: number };
    destFrameScreen: { x: number; y: number; width: number; height: number };
    imageDataUrl: string;
    cornerRadius?: number;
    durationMs?: number;
}

export async function playAppshotFlyOverlay(req: OverlayRequest): Promise<void> {
    // Tear down any in-flight overlay first — back-to-back captures are
    // rare but possible if the user mashes the hotkey.
    if (activeOverlay && !activeOverlay.isDestroyed()) {
        try {
            activeOverlay.close();
        } catch {
            /* tolerate */
        }
        activeOverlay = null;
    }

    // Cover the union of all displays so screen-space coords resolve
    // anywhere the user has windows.
    const displays = screen.getAllDisplays();
    if (displays.length === 0) return;
    const xs = displays.map(d => d.bounds.x);
    const ys = displays.map(d => d.bounds.y);
    const xe = displays.map(d => d.bounds.x + d.bounds.width);
    const ye = displays.map(d => d.bounds.y + d.bounds.height);
    const union = {
        x: Math.min(...xs),
        y: Math.min(...ys),
        width: Math.max(...xe) - Math.min(...xs),
        height: Math.max(...ye) - Math.min(...ys),
    };

    const overlay = new BrowserWindow({
        x: union.x,
        y: union.y,
        width: union.width,
        height: union.height,
        frame: false,
        transparent: true,
        backgroundColor: '#00000000',
        hasShadow: false,
        resizable: false,
        movable: false,
        minimizable: false,
        maximizable: false,
        skipTaskbar: true,
        focusable: false,
        alwaysOnTop: true,
        show: false,
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
            sandbox: true,
            devTools: false,
        },
    });
    overlay.setIgnoreMouseEvents(true, { forward: false });
    overlay.setAlwaysOnTop(true, 'screen-saver');
    activeOverlay = overlay;

    const duration = req.durationMs ?? 550;
    const radius = req.cornerRadius ?? 14;

    // Translate screen-space → overlay-window-local coords.
    const localSrc = {
        x: req.sourceFrameScreen.x - union.x,
        y: req.sourceFrameScreen.y - union.y,
        width: req.sourceFrameScreen.width,
        height: req.sourceFrameScreen.height,
    };
    const localDst = {
        x: req.destFrameScreen.x - union.x,
        y: req.destFrameScreen.y - union.y,
        width: req.destFrameScreen.width,
        height: req.destFrameScreen.height,
    };

    const html = renderOverlayHtml({
        src: localSrc,
        dst: localDst,
        radius,
        duration,
        imageDataUrl: req.imageDataUrl,
    });

    // Write to a temp file rather than data:URL — image dataURLs blow past
    // Chrome's URL length limits on big shots.
    const tmpPath = path.join(os.tmpdir(), `alma-appshot-overlay-${req.requestId}.html`);
    await fsp.writeFile(tmpPath, html, 'utf8');

    await overlay.loadFile(tmpPath);
    overlay.showInactive();
    // GC the temp file once the renderer has parsed it.
    setTimeout(() => {
        fsp.unlink(tmpPath).catch(() => {});
    }, 1500);

    // Auto-close after the animation completes. We add a small buffer for
    // the fade-out tail.
    setTimeout(() => {
        if (overlay && !overlay.isDestroyed()) {
            try {
                overlay.close();
            } catch {
                /* tolerate */
            }
        }
        if (activeOverlay === overlay) activeOverlay = null;
    }, duration + 250);
}

function renderOverlayHtml(p: {
    src: { x: number; y: number; width: number; height: number };
    dst: { x: number; y: number; width: number; height: number };
    radius: number;
    duration: number;
    imageDataUrl: string;
}): string {
    // The animation runs entirely inside this static HTML, started by an
    // inline <script> at parse time, using the Web Animations API for
    // smooth keyframes (CSS transition can't easily animate width+height
    // without layout thrash). 1:1 mirror of Codex's NSWindow approach:
    // translate + scale + cornerRadius + alpha all on the same timing curve.
    return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8" />
<style>
  html, body { margin: 0; padding: 0; background: transparent; overflow: hidden; }
  body { width: 100vw; height: 100vh; }
  .shot {
    position: absolute;
    will-change: transform, opacity, border-radius, width, height;
    box-shadow: 0 12px 48px rgba(0, 0, 0, 0.35), 0 2px 8px rgba(0, 0, 0, 0.2);
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    pointer-events: none;
    transform-origin: top left;
  }
</style>
</head>
<body>
  <div id="shot" class="shot"
       style="
         left: ${p.src.x}px;
         top: ${p.src.y}px;
         width: ${p.src.width}px;
         height: ${p.src.height}px;
         border-radius: ${p.radius}px;
         background-image: url('${p.imageDataUrl}');
         opacity: 0.96;
       "></div>
<script>
  const el = document.getElementById('shot');
  const dst = { x: ${p.dst.x}, y: ${p.dst.y}, width: ${p.dst.width}, height: ${p.dst.height} };
  const src = { x: ${p.src.x}, y: ${p.src.y}, width: ${p.src.width}, height: ${p.src.height} };
  const duration = ${p.duration};
  // Animate via WAAPI — translates + size in one ticker, hardware-accelerated
  // on macOS. Easing matches Codex's curve (close to easeInOutCubic).
  el.animate(
    [
      {
        transform: 'translate(0, 0) scale(1)',
        width: src.width + 'px',
        height: src.height + 'px',
        borderRadius: '${p.radius}px',
        opacity: 0.96,
        offset: 0,
      },
      {
        transform: 'translate(' + (dst.x - src.x + (dst.width - src.width) * 0.5) + 'px, ' + (dst.y - src.y + (dst.height - src.height) * 0.5) + 'px) scale(' + (dst.width / src.width) + ', ' + (dst.height / src.height) + ')',
        // The transform handles size at the GPU; width/height stay at the
        // source to avoid CPU layout passes. Border-radius interpolates
        // so the rounded chip lands cleanly on the destination.
        borderRadius: '${Math.max(6, p.radius * 0.8)}px',
        opacity: 1,
        offset: 0.82,
      },
      {
        transform: 'translate(' + (dst.x - src.x + (dst.width - src.width) * 0.5) + 'px, ' + (dst.y - src.y + (dst.height - src.height) * 0.5) + 'px) scale(' + (dst.width / src.width) + ', ' + (dst.height / src.height) + ')',
        opacity: 0,
        offset: 1,
      },
    ],
    {
      duration: duration,
      easing: 'cubic-bezier(0.25, 0.8, 0.25, 1)',
      fill: 'forwards',
    }
  );
</script>
</body>
</html>`;
}

export function teardownAppshotOverlay(): void {
    if (activeOverlay && !activeOverlay.isDestroyed()) {
        try {
            activeOverlay.close();
        } catch {
            /* tolerate */
        }
    }
    activeOverlay = null;
}

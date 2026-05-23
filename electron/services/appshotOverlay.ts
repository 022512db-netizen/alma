import { BrowserWindow, screen } from 'electron';
import { promises as fsp } from 'node:fs';
import * as os from 'node:os';
import path from 'node:path';

/**
 * "Fly to composer" overlay — Alma's analogue of Codex's NSWindow Appshot
 * transition. We keep ONE persistent BrowserWindow alive across the
 * lifetime of the app, pre-loaded with a static HTML that exposes
 * `window.__appshotAnim(params)`. On hotkey we just reposition + show +
 * executeJavaScript('__appshotAnim(...)'), avoiding the 100-300ms cost
 * of creating a new BrowserWindow + writing a per-shot HTML temp file.
 *
 * Result: from hotkey-down to animation-visible is now bounded by
 * (fast CGWindowList capture) + (executeJavaScript hop) ≈ 50-100ms,
 * vs ~300-500ms with the previous per-shot window.
 */

export interface OverlayRequest {
    requestId: string;
    sourceFrameScreen: { x: number; y: number; width: number; height: number };
    destFrameScreen: { x: number; y: number; width: number; height: number };
    imageDataUrl: string;
    cornerRadius?: number;
    durationMs?: number;
    appIconDataUrl?: string | null;
}

export interface OverlayHandle {
    /** Resolves once the overlay reports the WAAPI animation has started
     *  (image decoded, two RAFs landed). Used by the caller to bring the
     *  main chat window forward in lockstep. */
    started: Promise<void>;
    /** Resolves once the animation has fully completed. */
    closed: Promise<void>;
}

let persistentOverlay: BrowserWindow | null = null;
let overlayReady: Promise<void> | null = null;

function computeDisplayUnion(): { x: number; y: number; width: number; height: number } | null {
    const displays = screen.getAllDisplays();
    if (displays.length === 0) return null;
    const xs = displays.map(d => d.bounds.x);
    const ys = displays.map(d => d.bounds.y);
    const xe = displays.map(d => d.bounds.x + d.bounds.width);
    const ye = displays.map(d => d.bounds.y + d.bounds.height);
    return {
        x: Math.min(...xs),
        y: Math.min(...ys),
        width: Math.max(...xe) - Math.min(...xs),
        height: Math.max(...ye) - Math.min(...ys),
    };
}

/**
 * Prepare the persistent overlay window. Idempotent. Called at app start
 * via appshotService.prewarm() so the first hotkey press doesn't pay the
 * BrowserWindow-creation cost (~100-200ms cold).
 */
export async function ensureOverlayReady(): Promise<void> {
    if (persistentOverlay && !persistentOverlay.isDestroyed()) return;
    if (overlayReady) return overlayReady;
    overlayReady = (async () => {
        const union = computeDisplayUnion();
        if (!union) return;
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
                autoplayPolicy: 'no-user-gesture-required',
            },
        });
        overlay.setIgnoreMouseEvents(true, { forward: false });
        overlay.setAlwaysOnTop(true, 'screen-saver');

        const tmpPath = path.join(os.tmpdir(), `alma-appshot-overlay-static.html`);
        await fsp.writeFile(tmpPath, STATIC_OVERLAY_HTML, 'utf8');
        await overlay.loadFile(tmpPath);
        // Leave the static HTML on disk — it's read once and the file
        // path is stable, so a stale temp file across alma restarts is
        // harmless. fs.unlink would only fight loadFile cache hits.

        persistentOverlay = overlay;
    })();
    return overlayReady;
}

export async function playAppshotFlyOverlay(req: OverlayRequest): Promise<OverlayHandle> {
    if (!req.imageDataUrl || req.imageDataUrl.length === 0) {
        return { started: Promise.resolve(), closed: Promise.resolve() };
    }
    await ensureOverlayReady();
    const overlay = persistentOverlay;
    if (!overlay || overlay.isDestroyed()) {
        return { started: Promise.resolve(), closed: Promise.resolve() };
    }

    // Recompute the display union — covers the case where the user
    // plugged / unplugged a monitor since startup.
    const union = computeDisplayUnion();
    if (!union) {
        return { started: Promise.resolve(), closed: Promise.resolve() };
    }
    const currentBounds = overlay.getBounds();
    if (currentBounds.x !== union.x || currentBounds.y !== union.y || currentBounds.width !== union.width || currentBounds.height !== union.height) {
        overlay.setBounds(union);
    }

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

    const params = {
        src: localSrc,
        dst: localDst,
        imageDataUrl: req.imageDataUrl,
        appIconDataUrl: req.appIconDataUrl ?? null,
        radius: req.cornerRadius ?? 14,
        durationMs: req.durationMs ?? 1100,
    };

    // Show the window NOW. The static HTML is already loaded; the call
    // below starts the WAAPI keyframes immediately on the next paint.
    if (!overlay.isVisible()) {
        overlay.showInactive();
    }
    overlay.setAlwaysOnTop(true, 'screen-saver');

    // Started promise resolves as soon as we hand off the params; the
    // animation script begins composing its DOM the same microtask.
    // Closed promise resolves when the WAAPI animation completes.
    let resolveStarted!: () => void;
    let resolveClosed!: () => void;
    const started = new Promise<void>(r => (resolveStarted = r));
    const closed = new Promise<void>(r => (resolveClosed = r));

    const script = `window.__appshotAnim(${JSON.stringify(params)})`;
    overlay.webContents
        .executeJavaScript(script, true)
        .then(() => {
            resolveStarted();
            resolveClosed();
            // Hide so click-through doesn't claim screen-saver-level focus
            // unnecessarily while idle.
            if (persistentOverlay && !persistentOverlay.isDestroyed()) {
                persistentOverlay.hide();
            }
        })
        .catch(err => {
            process.stderr.write(`[appshot-overlay] executeJavaScript failed: ${String(err)}\n`);
            resolveStarted();
            resolveClosed();
            if (persistentOverlay && !persistentOverlay.isDestroyed()) {
                persistentOverlay.hide();
            }
        });

    // The animation script kicks WAAPI on the next paint; ~16ms.
    // Caller's `started` listener fires basically immediately so the
    // main window can come forward in lockstep.
    setTimeout(() => resolveStarted(), 50);

    return { started, closed };
}

export function teardownAppshotOverlay(): void {
    if (persistentOverlay && !persistentOverlay.isDestroyed()) {
        try {
            persistentOverlay.close();
        } catch {
            /* tolerate */
        }
    }
    persistentOverlay = null;
    overlayReady = null;
}

// Static HTML — loaded once at startup, reused for every appshot.
// Animation logic lives entirely inside __appshotAnim and rebuilds the
// shot/badge DOM each call, so we don't need to repopulate via setStyle
// on every shot.
const STATIC_OVERLAY_HTML = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8" />
<style>
  html, body { margin: 0; padding: 0; background: transparent; overflow: hidden; }
  body { width: 100vw; height: 100vh; }
  .shot {
    position: absolute;
    will-change: transform, opacity, border-radius;
    box-shadow: 0 22px 70px rgba(0, 0, 0, 0.32), 0 6px 18px rgba(0, 0, 0, 0.20);
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    pointer-events: none;
    /* center-origin: scaling the shot keeps its visual centre pinned to
       the source window's centre, so 'shrink + float up' looks like the
       card is collapsing in place rather than collapsing toward the
       top-left corner. */
    transform-origin: center center;
    opacity: 0;
  }
  .badge {
    position: absolute;
    left: 50%;
    bottom: 0;
    width: 22%;
    aspect-ratio: 1 / 1;
    max-width: 96px;
    min-width: 44px;
    transform: translate(-50%, 50%);
    border-radius: 50%;
    background-size: cover;
    background-position: center;
    background-color: rgba(20, 20, 20, 0.6);
    box-shadow:
      0 0 0 4px rgba(255, 255, 255, 0.95),
      0 8px 24px rgba(0, 0, 0, 0.35),
      0 2px 6px rgba(0, 0, 0, 0.20);
    pointer-events: none;
  }
</style>
</head>
<body>
<div id="stage"></div>
<script>
(() => {
  const stage = document.getElementById('stage');

  window.__appshotAnim = async function (params) {
    const src = params.src, dst = params.dst;
    const radius = params.radius || 14;
    const totalMs = params.durationMs || 1100;

    // Clear any leftover element from a previous run.
    stage.innerHTML = '';

    // Build the shot card + badge fresh each call.
    const shot = document.createElement('div');
    shot.className = 'shot';
    shot.style.left = src.x + 'px';
    shot.style.top = src.y + 'px';
    shot.style.width = src.width + 'px';
    shot.style.height = src.height + 'px';
    shot.style.borderRadius = radius + 'px';
    shot.style.backgroundImage = "url('" + params.imageDataUrl + "')";

    if (params.appIconDataUrl) {
      const badge = document.createElement('div');
      badge.className = 'badge';
      badge.style.backgroundImage = "url('" + params.appIconDataUrl + "')";
      shot.appendChild(badge);
    }

    stage.appendChild(shot);

    // Pre-decode the bitmap so the first paint doesn't flash white. For
    // big images this can take ~50-200ms but it happens off the
    // animation timeline — the user's already seen audio feedback so
    // the wait is masked.
    try {
      const probe = new Image();
      probe.src = params.imageDataUrl;
      if (probe.decode) { await probe.decode(); }
      else { await new Promise(r => { probe.onload = r; probe.onerror = r; }); }
    } catch (e) { /* tolerate */ }

    // Two RAFs so the image is composited at the source position before
    // the timeline starts — without this the first keyframe can flash
    // somewhere unexpected.
    await new Promise(r => requestAnimationFrame(r));
    await new Promise(r => requestAnimationFrame(r));

    // Centre-to-centre translation deltas: with transform-origin: center,
    // scaling pivots around the element's own centre. Translating by the
    // top-left delta would drift the scaled element off-target. The
    // centre-to-centre delta keeps the visual centre pinned where it
    // should be at each keyframe.
    const srcCenterX = src.x + src.width / 2;
    const srcCenterY = src.y + src.height / 2;
    const dstCenterX = dst.x + dst.width / 2;
    const dstCenterY = dst.y + dst.height / 2;
    const dx = dstCenterX - srcCenterX;
    const dy = dstCenterY - srcCenterY;
    const sx = dst.width / src.width;
    const sy = dst.height / src.height;

    const liftScale = 0.36;
    const liftY = -80;

    const anim = shot.animate(
      [
        // Materialise at source full size.
        { transform: 'translate(0, 0) scale(1, 1)',
          borderRadius: radius + 'px', opacity: 0, offset: 0,
          easing: 'cubic-bezier(0.22, 0.8, 0.36, 1)' },
        { transform: 'translate(0, 0) scale(1, 1)',
          borderRadius: radius + 'px', opacity: 1, offset: 0.06,
          easing: 'cubic-bezier(0.32, 0.72, 0, 1)' },
        // Smoothly shrink + float up — the "丝滑变小浮上来" beat.
        { transform: 'translate(0, ' + liftY + 'px) scale(' + liftScale + ', ' + liftScale + ')',
          borderRadius: Math.max(10, radius * 0.9) + 'px', opacity: 1, offset: 0.32,
          easing: 'linear' },
        // Brief hover.
        { transform: 'translate(0, ' + liftY + 'px) scale(' + liftScale + ', ' + liftScale + ')',
          borderRadius: Math.max(10, radius * 0.9) + 'px', opacity: 1, offset: 0.40,
          easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
        // Smooth fly to dest.
        { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
          borderRadius: Math.max(6, radius * 0.6) + 'px', opacity: 1, offset: 0.85,
          easing: 'cubic-bezier(0.34, 1.10, 0.40, 1)' },
        // Magnetic snap: compress slightly into the slot.
        { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + (sx * 0.92) + ', ' + (sy * 0.92) + ')',
          borderRadius: Math.max(6, radius * 0.6) + 'px', opacity: 1, offset: 0.91,
          easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
        // Bloom click — bounces past final by 6%.
        { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + (sx * 1.06) + ', ' + (sy * 1.06) + ')',
          borderRadius: Math.max(6, radius * 0.6) + 'px', opacity: 1, offset: 0.95,
          easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
        // Settle exact dest.
        { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
          borderRadius: Math.max(6, radius * 0.6) + 'px', opacity: 1, offset: 0.98,
          easing: 'ease-out' },
        // Fade out so the renderer-rendered chip in the composer takes
        // over cleanly without a double-image flash.
        { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
          borderRadius: Math.max(6, radius * 0.6) + 'px', opacity: 0, offset: 1 },
      ],
      {
        duration: totalMs,
        easing: 'linear',
        fill: 'forwards',
      }
    );

    await anim.finished.catch(() => {});
    shot.remove();
    return 'done';
  };
})();
</script>
</body>
</html>`;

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
    /** Source app icon — rendered as a circular badge half-overlapping the
     *  bottom edge of the flying card, exactly like Codex does. Optional;
     *  the card flies without a badge if the daemon couldn't read an icon. */
    appIconDataUrl?: string | null;
}

export interface OverlayHandle {
    /** Resolves once the overlay reports the WAAPI animation has actually started
     *  (image decoded, two RAFs landed, document.title = "animating"). Used by
     *  the caller to bring the main chat window forward in lockstep. */
    started: Promise<void>;
    /** Resolves once the overlay window has been closed. */
    closed: Promise<void>;
}

export async function playAppshotFlyOverlay(req: OverlayRequest): Promise<OverlayHandle> {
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
    if (!req.imageDataUrl || req.imageDataUrl.length === 0) {
        // Nothing to fly; resolve immediately so the caller's `started`
        // await doesn't deadlock.
        return { started: Promise.resolve(), closed: Promise.resolve() };
    }

    // Cover the union of all displays so screen-space coords resolve
    // anywhere the user has windows.
    const displays = screen.getAllDisplays();
    if (displays.length === 0) return { started: Promise.resolve(), closed: Promise.resolve() };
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
            // Allow the Web Audio shutter sound to fire even though this is
            // a brand-new BrowserWindow with no user-gesture history.
            autoplayPolicy: 'no-user-gesture-required',
        },
    });
    overlay.setIgnoreMouseEvents(true, { forward: false });
    overlay.setAlwaysOnTop(true, 'screen-saver');
    activeOverlay = overlay;

    const duration = req.durationMs ?? 1100;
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
        appIconDataUrl: req.appIconDataUrl ?? null,
    });

    // Write to a temp file rather than data:URL — image dataURLs blow past
    // Chrome's URL length limits on big shots.
    const tmpPath = path.join(os.tmpdir(), `alma-appshot-overlay-${req.requestId}.html`);
    await fsp.writeFile(tmpPath, html, 'utf8');

    // Title-handshake setup: the inline script flips document.title to
    // "animating" once the image is decoded + two RAFs have landed, then
    // to "done" when the keyframes finish. We listen to those transitions
    // to surface the started/closed promises to the caller.
    let resolveStarted!: () => void;
    let resolveClosed!: () => void;
    const started = new Promise<void>(r => (resolveStarted = r));
    const closed = new Promise<void>(r => (resolveClosed = r));

    overlay.webContents.on('page-title-updated', (_event, title) => {
        if (title === 'animating') {
            resolveStarted();
        }
    });
    overlay.on('closed', () => {
        if (activeOverlay === overlay) activeOverlay = null;
        resolveStarted(); // be tolerant if window died early
        resolveClosed();
    });

    await overlay.loadFile(tmpPath);
    overlay.showInactive();
    // GC the temp file once the renderer has parsed it.
    setTimeout(() => {
        fsp.unlink(tmpPath).catch(() => {});
    }, 1500);

    // Hard fallback: in case the title-update event never lands (e.g.
    // image decode failed silently), kick the started promise after a
    // generous timeout so the caller doesn't hang forever.
    setTimeout(() => resolveStarted(), 600);

    // Auto-close after the animation completes. Buffer for the fade-out tail.
    setTimeout(() => {
        if (overlay && !overlay.isDestroyed()) {
            try {
                overlay.close();
            } catch {
                /* tolerate */
            }
        }
    }, duration + 350);

    return { started, closed };
}

function renderOverlayHtml(p: {
    src: { x: number; y: number; width: number; height: number };
    dst: { x: number; y: number; width: number; height: number };
    radius: number;
    duration: number;
    imageDataUrl: string;
    appIconDataUrl: string | null;
}): string {
    // Single-pass continuous animation. Earlier versions broke this into
    // multiple `.animate()` calls chained via `await flyAnim.finished`, which
    // introduced micro-stutters at each handoff — the user reported the fly
    // as "stiff / not silky". One big WAAPI keyframes array runs as a single
    // interpolation timeline with no inter-frame seams.
    //
    // Choreography (offsets within the unified timeline):
    //   0       — card at source position, full size, alpha 0 (invisible)
    //   0.08    — card fully visible at source, scale 1.0 (materialised)
    //   0.32    — card has shrunk to ~36% and floated up ~80px (the "丝滑变小浮上来" beat)
    //   0.40    — brief hover at the smaller floating position
    //   0.85    — card has flown to dest position + final chip scale
    //             (smooth Material standard ease, no mid-arc bloom — the
    //             previous mid-flight 1.28x bloom is what felt jerky)
    //   0.92    — small compress (0.93x) — the magnetic-snap beat
    //   0.97    — bloom 1.06x — the "click" landing
    //   1.0     — settle + fade out
    //
    // Audio: shutter "ka-cha" is played by the main process the moment the
    // hotkey fires, so we don't synthesise here anymore — eliminates the
    // perceived audio delay caused by waiting for this BrowserWindow to load.
    const totalMs = p.duration;
    return `<!DOCTYPE html>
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
  <div id="shot" class="shot"
       style="
         left: ${p.src.x}px;
         top: ${p.src.y}px;
         width: ${p.src.width}px;
         height: ${p.src.height}px;
         border-radius: ${p.radius}px;
         background-image: url('${p.imageDataUrl}');
       ">
    ${p.appIconDataUrl ? `<div class="badge" style="background-image: url('${p.appIconDataUrl}');"></div>` : ''}
  </div>
<script>
(async () => {
  const shot = document.getElementById('shot');
  const dst = { x: ${p.dst.x}, y: ${p.dst.y}, width: ${p.dst.width}, height: ${p.dst.height} };
  const src = { x: ${p.src.x}, y: ${p.src.y}, width: ${p.src.width}, height: ${p.src.height} };
  // With transform-origin: center, scaling pivots around the element's
  // own centre. To land at the dest rect we translate by the centre-to-
  // centre delta (NOT the top-left delta). Without this correction the
  // shot's visual centre drifts off-target as it scales.
  const srcCenterX = src.x + src.width / 2;
  const srcCenterY = src.y + src.height / 2;
  const dstCenterX = dst.x + dst.width / 2;
  const dstCenterY = dst.y + dst.height / 2;
  const dx = dstCenterX - srcCenterX;
  const dy = dstCenterY - srcCenterY;
  const sx = dst.width / src.width;
  const sy = dst.height / src.height;
  const totalMs = ${totalMs};

  // Pre-decode the bitmap so the first paint doesn't flash white.
  try {
    const probe = new Image();
    probe.src = ${JSON.stringify(p.imageDataUrl)};
    if (probe.decode) { await probe.decode(); }
    else { await new Promise(r => { probe.onload = r; probe.onerror = r; }); }
  } catch (e) { /* tolerate */ }

  // Two RAFs so the image is composited at the SOURCE position for a beat
  // before the timeline starts — without this the first keyframe can flash
  // somewhere unexpected.
  await new Promise(r => requestAnimationFrame(r));
  await new Promise(r => requestAnimationFrame(r));

  // The intermediate "shrunk + floated up" pose. Scale shrinks aggressively
  // (0.36x) and the card lifts ~80px so it visibly "comes out" of the source
  // window before flying to the composer.
  const liftScale = 0.36;
  const liftY = -80;

  // Tell the main process the animation is visually beginning — bring Alma
  // forward now so the composer destination is mounted by the time the shot
  // gets there.
  document.title = 'animating';

  // ONE continuous timeline, ~totalMs total. Per-keyframe easings give each
  // segment its own personality without breaking the interpolation chain.
  const anim = shot.animate(
    [
      // Materialise at source full size.
      { transform: 'translate(0, 0) scale(1, 1)',
        borderRadius: '${p.radius}px',
        opacity: 0,
        offset: 0,
        easing: 'cubic-bezier(0.22, 0.8, 0.36, 1)' },
      { transform: 'translate(0, 0) scale(1, 1)',
        borderRadius: '${p.radius}px',
        opacity: 1,
        offset: 0.06,
        easing: 'cubic-bezier(0.32, 0.72, 0, 1)' },
      // Smoothly shrink + float up — the "丝滑地变小浮上来" beat.
      { transform: 'translate(0, ' + liftY + 'px) scale(' + liftScale + ', ' + liftScale + ')',
        borderRadius: '${Math.max(10, p.radius * 0.9)}px',
        opacity: 1,
        offset: 0.32,
        easing: 'linear' },
      // Brief hover at the smaller, floating size.
      { transform: 'translate(0, ' + liftY + 'px) scale(' + liftScale + ', ' + liftScale + ')',
        borderRadius: '${Math.max(10, p.radius * 0.9)}px',
        opacity: 1,
        offset: 0.40,
        easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
      // Smooth fly to dest — Material standard ease, no mid-arc bloom, no
      // overshoot during the travel itself. The overshoot lives in the
      // snap phase below where it reads as a deliberate magnetic click.
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.85,
        easing: 'cubic-bezier(0.34, 1.10, 0.40, 1)' },
      // Magnetic snap: compress slightly into the slot.
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + (sx * 0.92) + ', ' + (sy * 0.92) + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.91,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
      // Bloom click — bounces past final by 6%.
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + (sx * 1.06) + ', ' + (sy * 1.06) + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.95,
        easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
      // Settle exact dest.
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.98,
        easing: 'ease-out' },
      // Fade out so the renderer-rendered chip in the composer takes over
      // cleanly without a double-image flash.
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 0,
        offset: 1 },
    ],
    {
      duration: totalMs,
      // Per-keyframe easings drive the personality; linear timeline easing
      // avoids the double-ease problem.
      easing: 'linear',
      fill: 'forwards',
    }
  );
  anim.onfinish = () => { document.title = 'done'; };
})();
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

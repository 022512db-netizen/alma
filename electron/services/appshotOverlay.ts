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
}): string {
    // The animation runs entirely inside this static HTML. We wait for the
    // image to decode AND a paint to land before starting WAAPI keyframes —
    // otherwise the very first frame can flash at the destination (the
    // browser advances the animation clock while the image is still
    // decoding). The "ready" handshake to main goes through document.title:
    // 1:1 with Codex's NSWindow approach, just JS-flavoured.
    //   - opacity / scale / position / border-radius all on one easing curve
    //   - transform-origin: top left so the math is plain translate+scale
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
    box-shadow: 0 18px 60px rgba(0, 0, 0, 0.30), 0 4px 14px rgba(0, 0, 0, 0.18);
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    pointer-events: none;
    transform-origin: top left;
    opacity: 0;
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
       "></div>
<script>
(async () => {
  const el = document.getElementById('shot');
  const dst = { x: ${p.dst.x}, y: ${p.dst.y}, width: ${p.dst.width}, height: ${p.dst.height} };
  const src = { x: ${p.src.x}, y: ${p.src.y}, width: ${p.src.width}, height: ${p.src.height} };
  const duration = ${p.duration};
  const dx = dst.x - src.x;
  const dy = dst.y - src.y;
  const sx = dst.width / src.width;
  const sy = dst.height / src.height;

  // Pre-decode the bitmap so the first frame doesn't flash white.
  try {
    const probe = new Image();
    probe.src = ${JSON.stringify(p.imageDataUrl)};
    if (probe.decode) {
      await probe.decode();
    } else {
      await new Promise(r => { probe.onload = r; probe.onerror = r; });
    }
  } catch (e) { /* tolerate */ }

  // Two RAFs so the image is composited at the SOURCE position for a
  // beat before we kick off the move — gives the user a perception that
  // the shot was "grabbed" from the original window before sliding away.
  await new Promise(r => requestAnimationFrame(r));
  await new Promise(r => requestAnimationFrame(r));
  el.style.opacity = '0.98';
  await new Promise(r => requestAnimationFrame(r));

  // Tell the main process we're about to start moving — it brings the
  // Alma window forward in lockstep so the destination chip is visible
  // when the shot lands.
  document.title = 'animating';

  // Spring-style keyframes. Codex's animation feels "Q-elastic" because
  // the shot doesn't just decelerate into the chip — it overshoots a touch,
  // squeezes past the target, and settles. We approximate that here with
  // multi-stage WAAPI keyframes and a back-out easing curve:
  //   0%   — at source
  //   8%   — tiny anticipation pop (1.04x) before launching
  //   65%  — overshoot the destination scale (slightly SMALLER than final),
  //          giving the impression of a spring tightening past target
  //   78%  — bounce back to the final dest size (overshoot the OTHER way)
  //   90%  — settle at final pos+scale, opacity 1
  //   100% — fade out
  // Easing is split across stages so each segment has its own feel: an
  // ease-in for the wind-up, a back-out (cubic-bezier 0.34, 1.56, 0.64, 1)
  // for the main fly, and a soft ease for the settle.
  const overshootScaleX = sx * 0.93;
  const overshootScaleY = sy * 0.93;
  const bounceScaleX = sx * 1.06;
  const bounceScaleY = sy * 1.06;
  const anticPop = 1.04;
  const anim = el.animate(
    [
      {
        transform: 'translate(0, 0) scale(1, 1)',
        borderRadius: '${p.radius}px',
        opacity: 0.98,
        offset: 0,
        easing: 'cubic-bezier(0.4, 0, 0.2, 1)',
      },
      {
        transform: 'translate(0, 0) scale(' + anticPop + ', ' + anticPop + ')',
        borderRadius: '${p.radius}px',
        opacity: 1,
        offset: 0.06,
        easing: 'cubic-bezier(0.34, 1.56, 0.64, 1)',
      },
      {
        // The "throw" — overshoots the destination, lands slightly smaller
        // than the final chip size as if the spring is tightening past target.
        transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + overshootScaleX + ', ' + overshootScaleY + ')',
        borderRadius: '${Math.max(6, p.radius * 0.55)}px',
        opacity: 1,
        offset: 0.62,
        easing: 'cubic-bezier(0.34, 1.56, 0.64, 1)',
      },
      {
        // Spring snaps back — overshoots LARGER than the final size briefly,
        // making the chip feel like it bounces into place rather than gliding.
        transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + bounceScaleX + ', ' + bounceScaleY + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.75,
        easing: 'cubic-bezier(0.4, 0, 0.6, 1)',
      },
      {
        // Settle at exact dest.
        transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 1,
        offset: 0.86,
        easing: 'cubic-bezier(0.4, 0, 0.2, 1)',
      },
      {
        transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px',
        opacity: 0,
        offset: 1,
        easing: 'cubic-bezier(0.4, 0, 0.2, 1)',
      },
    ],
    {
      duration: duration,
      // Per-keyframe easings drive the springy feel; the timeline easing
      // is linear so each segment's curve isn't double-applied.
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

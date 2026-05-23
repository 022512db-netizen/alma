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
    // Five-stage animation choreography. The goal is the Codex feel:
    //   1. Source flash      (~140ms) — a white pulse over the source window
    //                                    frame so the user perceives "snapshot
    //                                    taken" at the original location.
    //   2. Lift-off           (~220ms) — the shot card materialises at source
    //                                    pos, scales 0.95 → 1.06 → 1.00 (a
    //                                    little pop), opacity 0 → 1.
    //   3. Hover              (~120ms) — brief settle at source so the eye
    //                                    catches the image before it moves.
    //   4. Fly + shrink       (~440ms) — smooth springy travel to the composer
    //                                    chip, with a slight overshoot for
    //                                    momentum.
    //   5. Snap-click + fade  (~280ms) — quick compress (0.88x) followed by a
    //                                    bloom (1.10x) settling to dest, then
    //                                    alpha down. This is the "吸附" beat.
    //
    // The shutter sound (synthesised via Web Audio: short noise burst + a
    // low-frequency click) fires the moment we begin the source flash so the
    // user hears the cause of the visual.
    //
    // The app icon badge sits at the bottom-center of the shot card,
    // half-overlapping the bottom edge — 1:1 with Codex's badge style.
    // It's a child of the shot div so the same WAAPI transform applies and
    // it scales with the card automatically.
    const totalMs = p.duration;
    // Per-segment durations (sum ≤ totalMs).
    const t1Flash = 140;
    const t2Lift = 220;
    const t3Hover = 120;
    const t4Fly = Math.max(360, totalMs - (t1Flash + t2Lift + t3Hover + 240));
    const t5Snap = 240;
    return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8" />
<style>
  html, body { margin: 0; padding: 0; background: transparent; overflow: hidden; }
  body { width: 100vw; height: 100vh; }
  .flash {
    position: absolute;
    background: rgba(255, 255, 255, 0.9);
    box-shadow: 0 0 80px 30px rgba(255, 255, 255, 0.55);
    pointer-events: none;
    opacity: 0;
    will-change: opacity;
  }
  .shot {
    position: absolute;
    will-change: transform, opacity, border-radius;
    box-shadow: 0 22px 70px rgba(0, 0, 0, 0.32), 0 6px 18px rgba(0, 0, 0, 0.20);
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    pointer-events: none;
    transform-origin: top left;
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
  <div id="flash" class="flash"
       style="
         left: ${p.src.x}px;
         top: ${p.src.y}px;
         width: ${p.src.width}px;
         height: ${p.src.height}px;
         border-radius: ${p.radius}px;
       "></div>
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
  const flash = document.getElementById('flash');
  const dst = { x: ${p.dst.x}, y: ${p.dst.y}, width: ${p.dst.width}, height: ${p.dst.height} };
  const src = { x: ${p.src.x}, y: ${p.src.y}, width: ${p.src.width}, height: ${p.src.height} };
  const dx = dst.x - src.x;
  const dy = dst.y - src.y;
  const sx = dst.width / src.width;
  const sy = dst.height / src.height;
  const T_FLASH = ${t1Flash};
  const T_LIFT  = ${t2Lift};
  const T_HOVER = ${t3Hover};
  const T_FLY   = ${t4Fly};
  const T_SNAP  = ${t5Snap};

  // Pre-decode the bitmap so the first paint doesn't flash white.
  try {
    const probe = new Image();
    probe.src = ${JSON.stringify(p.imageDataUrl)};
    if (probe.decode) { await probe.decode(); }
    else { await new Promise(r => { probe.onload = r; probe.onerror = r; }); }
  } catch (e) { /* tolerate */ }

  // Synthesise a camera-shutter "ka-cha" via Web Audio. Two halves:
  //   - opening (T+0):    short bright noise burst, high-pass + band-pass.
  //   - closing (T+60ms): lower, fuller noise burst (the satisfying "thunk").
  // Sounds convincingly mechanical without needing an external audio file.
  function playShutter() {
    try {
      const ctx = new (window.AudioContext || window.webkitAudioContext)();
      const now = ctx.currentTime;
      const dur = 0.22;
      const bufferSize = Math.floor(dur * ctx.sampleRate);
      const buf = ctx.createBuffer(1, bufferSize, ctx.sampleRate);
      const data = buf.getChannelData(0);
      // Two-burst envelope: bright click at t=0, lower thunk at t=0.06s.
      for (let i = 0; i < bufferSize; i++) {
        const t = i / ctx.sampleRate;
        // Burst envelopes (exponential decay).
        const a = t < 0.04 ? Math.exp(-t * 75) : 0;
        const b = t > 0.06 && t < 0.18 ? Math.exp(-(t - 0.06) * 32) : 0;
        // Bright noise + mellower noise mixed.
        const bright = (Math.random() * 2 - 1) * a;
        const body = (Math.random() * 2 - 1) * b * 0.85;
        data[i] = bright * 0.55 + body * 0.45;
      }
      const noiseSrc = ctx.createBufferSource();
      noiseSrc.buffer = buf;
      // Two parallel filters mimic the metallic + body character.
      const bright = ctx.createBiquadFilter();
      bright.type = 'bandpass';
      bright.frequency.value = 5200;
      bright.Q.value = 1.2;
      const body = ctx.createBiquadFilter();
      body.type = 'bandpass';
      body.frequency.value = 850;
      body.Q.value = 1.5;
      const merger = ctx.createGain();
      merger.gain.value = 0.55;
      const splitterSrc = ctx.createBufferSource();
      splitterSrc.buffer = buf;
      noiseSrc.connect(bright).connect(merger);
      splitterSrc.connect(body).connect(merger);
      merger.connect(ctx.destination);
      noiseSrc.start(now);
      splitterSrc.start(now);
      noiseSrc.stop(now + dur);
      splitterSrc.stop(now + dur);
      setTimeout(() => { try { ctx.close(); } catch (e) {} }, 600);
    } catch (e) { /* audio blocked — silent fallback */ }
  }

  // Step 0: settle one paint at source position before kicking off.
  await new Promise(r => requestAnimationFrame(r));
  await new Promise(r => requestAnimationFrame(r));

  // Step 1: flash + shutter sound, in lockstep.
  playShutter();
  flash.animate(
    [
      { opacity: 0, offset: 0 },
      { opacity: 0.95, offset: 0.20 },
      { opacity: 0, offset: 1 },
    ],
    { duration: T_FLASH, easing: 'cubic-bezier(0.32, 0, 0.18, 1)', fill: 'forwards' }
  );

  // Step 2: lift-off — shot card materialises a tick after the flash peaks.
  const liftDelay = Math.round(T_FLASH * 0.35);
  await new Promise(r => setTimeout(r, liftDelay));
  // Signal main process: animation has *visually started* — bring the Alma
  // window forward now so the composer destination is ready when the shot
  // arrives there in T_HOVER + T_FLY ms.
  document.title = 'animating';
  const liftAnim = shot.animate(
    [
      { transform: 'translate(0, 0) scale(0.95, 0.95)', opacity: 0, borderRadius: '${p.radius}px', offset: 0 },
      { transform: 'translate(0, -8px) scale(1.06, 1.06)', opacity: 1, borderRadius: '${p.radius}px', offset: 0.55 },
      { transform: 'translate(0, -4px) scale(1.00, 1.00)', opacity: 1, borderRadius: '${p.radius}px', offset: 1 },
    ],
    { duration: T_LIFT, easing: 'cubic-bezier(0.34, 1.56, 0.64, 1)', fill: 'forwards' }
  );
  await liftAnim.finished.catch(() => {});

  // Step 3: brief hover.
  await new Promise(r => setTimeout(r, T_HOVER));

  // Step 4: fly + shrink with a touch of springy overshoot.
  const overshootSx = sx * 0.88;
  const overshootSy = sy * 0.88;
  const flyAnim = shot.animate(
    [
      { transform: 'translate(0, -4px) scale(1.00, 1.00)',
        borderRadius: '${p.radius}px', offset: 0 },
      { transform: 'translate(' + (dx * 0.7) + 'px, ' + (dy * 0.7) + 'px) scale(' + (sx * 1.28) + ', ' + (sy * 1.28) + ')',
        borderRadius: '${Math.max(8, p.radius * 0.85)}px', offset: 0.55, easing: 'cubic-bezier(0.22, 0.61, 0.36, 1)' },
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + overshootSx + ', ' + overshootSy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.55)}px', offset: 1 },
    ],
    { duration: T_FLY, easing: 'cubic-bezier(0.34, 1.56, 0.64, 1)', fill: 'forwards' }
  );
  await flyAnim.finished.catch(() => {});

  // Step 5: snap — chip compresses INTO the slot then blooms once to mark
  // the magnetic adhesion, settling at exact dest. Final opacity fades out
  // so the renderer-rendered chip on the composer side takes over cleanly.
  const snap = shot.animate(
    [
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + overshootSx + ', ' + overshootSy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.55)}px', opacity: 1, offset: 0, easing: 'cubic-bezier(0.42, 0, 1, 1)' },
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + (sx * 1.08) + ', ' + (sy * 1.08) + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px', opacity: 1, offset: 0.50, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px', opacity: 1, offset: 0.78, easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
      { transform: 'translate(' + dx + 'px, ' + dy + 'px) scale(' + sx + ', ' + sy + ')',
        borderRadius: '${Math.max(6, p.radius * 0.6)}px', opacity: 0, offset: 1, easing: 'cubic-bezier(0.4, 0, 0.2, 1)' },
    ],
    { duration: T_SNAP, fill: 'forwards' }
  );
  snap.onfinish = () => { document.title = 'done'; };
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

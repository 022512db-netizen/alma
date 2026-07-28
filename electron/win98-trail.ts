import { BrowserWindow, screen } from 'electron';

/**
 * Win98 easter egg: dragging the window leaves the classic hung-app window
 * trail (多重影分身) — the un-repainted framebuffer smear of a frozen app.
 * Active only while the win98 theme is configured.
 *
 * Faithfulness notes: the real artifact stamped an OPAQUE stale frame at
 * every position the window passed through, and the pile persisted until
 * the screen repainted. So: one frame captured at drag start, stamped onto
 * a screen-sized click-through canvas overlay on EVERY move event (no
 * fading, no gaps), the whole smear "repainting" away shortly after the
 * drag ends.
 */

const SESSION_END_QUIET_MS = 250;
const LINGER_AFTER_DRAG_MS = 700;
/* Gap between trail copies. 'move' events arrive far sparser than this on a
   fast drag, so the segment between events is interpolated — the pile must
   be tightly packed (紧挨着), like the real un-repainted smear. */
const STAMP_STEP_PX = 6;

const OVERLAY_HTML = `<!doctype html><meta charset="utf-8"><style>
html,body{margin:0;height:100%;overflow:hidden;background:transparent}
canvas{display:block}
</style><canvas id="c"></canvas>
<script>
var c = document.getElementById('c');
var ctx = c.getContext('2d');
var img = null, ox = 0, oy = 0, stamps = [], erasing = false;
function wipe() {
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, c.width, c.height);
    ctx.restore();
}
function redraw(list) {
    wipe();
    for (var i = 0; i < list.length; i++) {
        var s = list[i];
        ctx.drawImage(img, s[0], s[1], s[2], s[3]);
    }
}
window.__trail = {
    init: function (src, x, y, w, h, dpr) {
        ox = x; oy = y; stamps = []; erasing = false;
        c.width = Math.round(w * dpr); c.height = Math.round(h * dpr);
        c.style.width = w + 'px'; c.style.height = h + 'px';
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        img = new Image(); img.src = src;
    },
    stampMany: function (pts, w, h) {
        if (!img || !img.complete || erasing) return;
        for (var i = 0; i < pts.length; i++) {
            var x = pts[i][0] - ox, y = pts[i][1] - oy;
            ctx.drawImage(img, x, y, w, h);
            stamps.push([x, y, w, h]);
        }
    },
    /* The pile un-paints the way it was painted: oldest first. Resolves
       when the erase animation finishes. */
    clear: function () {
        if (!stamps.length || !img) { wipe(); stamps = []; return Promise.resolve(); }
        erasing = true;
        var per = Math.max(1, Math.ceil(stamps.length / 24));
        return new Promise(function (resolve) {
            var i = 0;
            function step() {
                if (!erasing) { resolve(); return; }
                i += per;
                redraw(stamps.slice(i));
                if (i < stamps.length) setTimeout(step, 28);
                else { stamps = []; erasing = false; resolve(); }
            }
            step();
        });
    }
};
</script>`;

export function attachWin98Trail(mainWin: BrowserWindow, isWin98Active: () => boolean): void {
    let overlay: BrowserWindow | null = null;
    let inSession = false;
    let frameReady = false;
    let lastStamp = { x: 0, y: 0 };
    let lastSize = { width: 0, height: 0 };
    let endTimer: NodeJS.Timeout | null = null;
    let clearTimer: NodeJS.Timeout | null = null;

    const ensureOverlay = (): BrowserWindow => {
        if (overlay && !overlay.isDestroyed()) return overlay;
        overlay = new BrowserWindow({
            width: 100,
            height: 100,
            show: false,
            frame: false,
            transparent: true,
            resizable: false,
            movable: false,
            focusable: false,
            skipTaskbar: true,
            hasShadow: false,
            alwaysOnTop: false,
            fullscreenable: false,
            hiddenInMissionControl: true,
            title: 'Alma',
            webPreferences: { nodeIntegration: false, contextIsolation: true },
        });
        overlay.setIgnoreMouseEvents(true);
        overlay.excludedFromShownWindowsMenu = true;
        overlay.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(OVERLAY_HTML)}`);
        return overlay;
    };

    const run = (js: string) => {
        if (overlay && !overlay.isDestroyed()) overlay.webContents.executeJavaScript(js).catch(() => {});
    };

    const beginSession = (bounds: Electron.Rectangle) => {
        inSession = true;
        frameReady = false;
        lastSize = { width: bounds.width, height: bounds.height };
        lastStamp = { x: bounds.x, y: bounds.y };
        if (clearTimer) {
            clearTimeout(clearTimer);
            clearTimer = null;
        }
        const display = screen.getDisplayMatching(bounds);
        const ov = ensureOverlay();
        ov.setBounds(display.bounds);
        ov.showInactive();
        // The smear must sit UNDER the window being dragged.
        try {
            mainWin.moveAbove(ov.getMediaSourceId());
        } catch {
            /* ordering is cosmetic; never break the drag */
        }
        mainWin.webContents
            .capturePage()
            .then(image => {
                if (!inSession) return;
                const { x, y, width, height } = display.bounds;
                run(`window.__trail && window.__trail.init(${JSON.stringify(image.toDataURL())}, ${x}, ${y}, ${width}, ${height}, ${display.scaleFactor})`);
                frameReady = true;
            })
            .catch(() => {});
    };

    const endSession = () => {
        inSession = false;
        frameReady = false;
        if (endTimer) {
            clearTimeout(endTimer);
            endTimer = null;
        }
        // The pile lingers a beat, then un-paints oldest-first; the overlay
        // hides only once the erase animation has finished (unless a new
        // drag session reclaimed it meanwhile).
        clearTimer = setTimeout(() => {
            if (!overlay || overlay.isDestroyed()) return;
            overlay.webContents
                .executeJavaScript('window.__trail ? window.__trail.clear() : null')
                .catch(() => {})
                .finally(() => {
                    if (!inSession && overlay && !overlay.isDestroyed()) overlay.hide();
                });
        }, LINGER_AFTER_DRAG_MS);
    };

    mainWin.on('move', () => {
        if (mainWin.isDestroyed()) return;
        if (!inSession && !isWin98Active()) return;
        if (mainWin.isFullScreen() || mainWin.isMaximized()) return;
        const bounds = mainWin.getBounds();
        if (!inSession) {
            beginSession(bounds);
        } else {
            // A resize also emits 'move' when the top/left edge is dragged —
            // a size change means this is not a window drag; end quietly.
            if (bounds.width !== lastSize.width || bounds.height !== lastSize.height) {
                endSession();
                return;
            }
            const dist = Math.hypot(bounds.x - lastStamp.x, bounds.y - lastStamp.y);
            if (frameReady && dist >= STAMP_STEP_PX) {
                // The trail is of PREVIOUS states only: interpolate from the
                // last stamped position up to (but excluding) the current one
                // — the live window always sits on top of the pile, never
                // under a copy of itself at its current spot.
                const steps = Math.floor(dist / STAMP_STEP_PX);
                const pts: number[][] = [];
                for (let k = 0; k < steps; k++) {
                    const t = k / steps;
                    pts.push([Math.round(lastStamp.x + (bounds.x - lastStamp.x) * t), Math.round(lastStamp.y + (bounds.y - lastStamp.y) * t)]);
                }
                run(`window.__trail && window.__trail.stampMany(${JSON.stringify(pts)}, ${bounds.width}, ${bounds.height})`);
                lastStamp = { x: bounds.x, y: bounds.y };
            }
        }
        if (endTimer) clearTimeout(endTimer);
        endTimer = setTimeout(endSession, SESSION_END_QUIET_MS);
    });

    mainWin.on('closed', () => {
        if (endTimer) clearTimeout(endTimer);
        if (clearTimer) clearTimeout(clearTimer);
        if (overlay && !overlay.isDestroyed()) overlay.destroy();
        overlay = null;
    });
}

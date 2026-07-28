import { BrowserWindow } from 'electron';

/**
 * Win98 easter egg: dragging the window leaves a trail of frozen "ghost"
 * frames behind it — the classic window-trail artifact of a hung Win98 app
 * (fondly, 多重影分身). Active only while the win98 theme is configured.
 *
 * Mechanics: on drag start we capture ONE frame (the period-correct bug
 * repeated a stale frame, and it keeps captures cheap), then stamp
 * click-through ghost windows along the drag path, each fading out on its
 * own. Ghosts are pooled and reused round-robin.
 */

const POOL_SIZE = 6;
const STAMP_INTERVAL_MS = 90;
const MIN_STAMP_DISTANCE_PX = 32;
const FADE_MS = 550;
const SESSION_END_QUIET_MS = 250;

const GHOST_HTML = `<!doctype html><meta charset="utf-8"><style>
html,body{margin:0;height:100%;overflow:hidden;background:transparent}
img{width:100%;height:100%;display:block;opacity:0}
</style><img id="g">
<script>
window.__stamp = function (src, fadeMs) {
    var g = document.getElementById('g');
    var go = function () {
        g.style.transition = 'none';
        g.style.opacity = '0.92';
        requestAnimationFrame(function () {
            requestAnimationFrame(function () {
                g.style.transition = 'opacity ' + fadeMs + 'ms linear';
                g.style.opacity = '0';
            });
        });
    };
    if (g.getAttribute('src') === src) go();
    else { g.onload = go; g.src = src; }
};
</script>`;

type Ghost = {
    win: BrowserWindow;
    hideTimer: NodeJS.Timeout | null;
    /** Drag-session marker so we only ship the (large) frame data URL once per ghost per session. */
    sessionId: number;
};

export function attachWin98Trail(mainWin: BrowserWindow, isWin98Active: () => boolean): void {
    const pool: Ghost[] = [];
    let poolCursor = 0;
    let sessionId = 0;
    let inSession = false;
    let frameDataUrl: string | null = null;
    let capturing = false;
    let lastStamp = { x: 0, y: 0, t: 0 };
    let lastSize = { width: 0, height: 0 };
    let endTimer: NodeJS.Timeout | null = null;

    const ensurePool = () => {
        while (pool.length < POOL_SIZE) {
            const ghost = new BrowserWindow({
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
                hiddenInMissionControl: true,
                title: 'Alma',
                webPreferences: { nodeIntegration: false, contextIsolation: true },
            });
            ghost.setIgnoreMouseEvents(true);
            ghost.excludedFromShownWindowsMenu = true;
            ghost.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(GHOST_HTML)}`);
            pool.push({ win: ghost, hideTimer: null, sessionId: -1 });
        }
    };

    const stamp = (bounds: Electron.Rectangle) => {
        if (!frameDataUrl) return;
        const ghost = pool[poolCursor];
        if (!ghost || ghost.win.isDestroyed()) return;
        poolCursor = (poolCursor + 1) % pool.length;
        if (ghost.hideTimer) clearTimeout(ghost.hideTimer);
        ghost.win.setBounds(bounds);
        // Same-session ghosts already hold the frame; __stamp skips the reload.
        const src = ghost.sessionId === sessionId ? 'null' : JSON.stringify(frameDataUrl);
        ghost.sessionId = sessionId;
        ghost.win.webContents
            .executeJavaScript(`window.__stamp && window.__stamp(${src} || document.getElementById('g').getAttribute('src'), ${FADE_MS})`)
            .catch(() => {});
        ghost.win.showInactive();
        ghost.hideTimer = setTimeout(() => {
            if (!ghost.win.isDestroyed()) ghost.win.hide();
        }, FADE_MS + 100);
    };

    const endSession = () => {
        inSession = false;
        frameDataUrl = null;
        if (endTimer) {
            clearTimeout(endTimer);
            endTimer = null;
        }
    };

    const beginSession = (bounds: Electron.Rectangle) => {
        inSession = true;
        sessionId += 1;
        capturing = true;
        lastSize = { width: bounds.width, height: bounds.height };
        lastStamp = { x: bounds.x, y: bounds.y, t: Date.now() };
        ensurePool();
        mainWin.webContents
            .capturePage()
            .then(image => {
                if (!inSession) return;
                // 1x is plenty for a half-second ghost and keeps the payload small.
                const resized = image.resize({ width: bounds.width, height: bounds.height });
                frameDataUrl = resized.toDataURL();
            })
            .catch(() => {})
            .finally(() => {
                capturing = false;
            });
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
            // a size change means this is not a window drag; bail out.
            if (bounds.width !== lastSize.width || bounds.height !== lastSize.height) {
                endSession();
                return;
            }
            const now = Date.now();
            const dist = Math.hypot(bounds.x - lastStamp.x, bounds.y - lastStamp.y);
            if (!capturing && now - lastStamp.t >= STAMP_INTERVAL_MS && dist >= MIN_STAMP_DISTANCE_PX) {
                lastStamp = { x: bounds.x, y: bounds.y, t: now };
                stamp(bounds);
            }
        }
        if (endTimer) clearTimeout(endTimer);
        endTimer = setTimeout(endSession, SESSION_END_QUIET_MS);
    });

    mainWin.on('closed', () => {
        endSession();
        for (const ghost of pool) {
            if (ghost.hideTimer) clearTimeout(ghost.hideTimer);
            if (!ghost.win.isDestroyed()) ghost.win.destroy();
        }
        pool.length = 0;
    });
}

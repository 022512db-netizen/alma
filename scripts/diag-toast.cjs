// Standalone toast diagnostic harness. Run with:
//   node_modules/electron/dist/Electron.app/Contents/MacOS/Electron \
//     scripts/diag-toast.cjs > /tmp/alma-toast-diag.log 2>&1
//
// Avoids pnpm dev / Vite / Alma's main.ts entirely so we can answer the
// isolated question: "Does our native NSWindow + Transient/IgnoresCycle
// implementation hide the dock icon in a fresh Electron context?"
//
// The harness:
//  1. Logs NSApp activation policy at boot, then opens a regular dock-iconned
//     window so we definitely start as Regular.
//  2. After a few seconds, calls native.show() with a real toast.
//  3. Polls activation policy at 0/50/250/500/1000/2000ms post-show.
//  4. Quits after ~5s so we can read the log.

const { app, BrowserWindow, Tray, Menu, nativeImage } = require('electron');
const path = require('path');

const LOG = (...args) => {
    const ts = ((Date.now() - bootTime) / 1000).toFixed(3);
    console.log(`[+${ts}s]`, ...args);
};
const bootTime = Date.now();

let native;
try {
    native = require(path.join(__dirname, '..', 'node_modules', 'alma-notifications'));
    LOG('addon loaded; exports:', Object.keys(native).join(', '));
} catch (err) {
    LOG('FATAL: addon load failed:', err);
    process.exit(1);
}

LOG('boot — activation policy:', native.getActivationPolicy());

// Hook native event callback (the WKWebView posts 'ready' / 'click' /
// 'close' / 'pause' / 'resume' here).
native.setEventCallback((id, type) => {
    LOG('event:', { id, type });
    if (type === 'ready') {
        LOG('  → reveal');
        native.reveal(id);
        sample('reveal+0');
        setTimeout(() => sample('reveal+50'), 50);
        setTimeout(() => sample('reveal+250'), 250);
        setTimeout(() => sample('reveal+500'), 500);
        setTimeout(() => sample('reveal+1000'), 1000);
        setTimeout(() => sample('reveal+2000'), 2000);
    }
});

function sample(label) {
    LOG(`policy@${label}:`, native.getActivationPolicy());
}

app.whenReady().then(async () => {
    LOG('app.whenReady — activation policy:', native.getActivationPolicy());

    // Create a regular BrowserWindow so we definitely have a real dock app
    // for AppKit to demote (or not). Match Alma's main window shape.
    // Match Alma's main window flags to see if the frameless / transparent
    // / hiddenInset combo is what nudges AppKit toward demote.
    const win = new BrowserWindow({
        width: 800,
        height: 600,
        title: 'Alma toast diagnostic',
        transparent: true,
        backgroundColor: undefined,
        frame: false,
        titleBarStyle: 'hiddenInset',
        trafficLightPosition: { x: -100, y: -100 },
        webPreferences: {
            webviewTag: true,
        },
        show: true,
    });
    await win.loadURL('data:text/html;charset=utf-8,' + encodeURIComponent(
        '<html><body style="font-family:-apple-system;padding:24px;color:#222;">' +
        '<h2>Alma toast diagnostic</h2>' +
        '<p>This harness fires a native toast in 3s.</p>' +
        '<p>Watch the dock icon. The log goes to /tmp/alma-toast-diag.log.</p>' +
        '</body></html>'
    ));
    LOG('main window shown — activation policy:', native.getActivationPolicy());

    // Apply liquid glass — Alma does this on did-finish-load. The native
    // module manipulates NSVisualEffectView; could be the trigger.
    try {
        const moduleExports = require('electron-liquid-glass');
        const glass = moduleExports.default || moduleExports;
        if (glass && typeof glass.addView === 'function') {
            glass.addView(win.getNativeWindowHandle(), { cornerRadius: 26 });
            LOG('liquid glass applied — activation policy:', native.getActivationPolicy());
        } else {
            LOG('liquid glass module loaded but has no addView');
        }
    } catch (err) {
        LOG('liquid glass failed:', err.message);
    }

    // Add a tray to mirror Alma's setup. Alma has Tray; raw Electron
    // diagnostic harness doesn't. Test if this is the trigger.
    try {
        const trayIcon = nativeImage.createEmpty();
        // Empty image will render as a blank tray slot — fine for diag.
        const tray = new Tray(trayIcon);
        tray.setToolTip('Alma diag tray');
        tray.setContextMenu(Menu.buildFromTemplate([{ label: 'Quit', click: () => app.quit() }]));
        global.__diagTray = tray; // prevent GC
        LOG('tray created — activation policy:', native.getActivationPolicy());
    } catch (err) {
        LOG('tray create failed:', err.message);
    }

    // Make sure we start as Regular (it should already be, but assert it).
    if (app.dock) {
        app.dock.show().catch(() => {});
    }
    LOG('after dock.show — activation policy:', native.getActivationPolicy());

    // Send the Electron app to background by activating Finder so toast
    // fires while we're in background (matches user's reproduction).
    setTimeout(() => {
        const { exec } = require('child_process');
        exec("osascript -e 'tell application \"Finder\" to activate'", () => {
            LOG('Finder activated — activation policy:', native.getActivationPolicy());
        });
    }, 1500);

    setTimeout(() => fireToast(), 3000);
});

function fireToast() {
    LOG('about to call native.show()');
    LOG('  policy right before show:', native.getActivationPolicy());

    const html = buildToastHtml();
    const id = 'diag-' + Date.now();
    native.show({ id, html, x: 1200, y: 800, width: 360, height: 100 });

    sample('show+0');
    setTimeout(() => sample('show+50'), 50);
    setTimeout(() => sample('show+250'), 250);
    setTimeout(() => sample('show+500'), 500);

    setTimeout(() => {
        LOG('quitting after diagnostic complete');
        try { native.close(id); } catch (_) { /* ignore */ }
        setTimeout(() => app.quit(), 300);
    }, 5000);
}

function buildToastHtml() {
    return `<!doctype html><html><head><style>
        html, body { margin:0; padding:0; background:transparent; height:100%; font-family: -apple-system, BlinkMacSystemFont, sans-serif; }
        .card {
            margin: 8px 0;
            border-radius: 18px;
            background: rgba(255, 255, 255, 0.92);
            box-shadow: 0 12px 32px -4px rgba(0,0,0,0.30), 0 2px 6px rgba(0,0,0,0.10);
            padding: 14px 16px;
            color: #222;
        }
        .t { font-weight: 600; font-size: 13px; }
        .m { font-size: 12px; color: #555; margin-top: 4px; }
    </style></head><body>
    <div class="card"><div class="t">Diagnostic toast</div><div class="m">If dock disappears now, native+collection-flags are NOT enough.</div></div>
    <script>
        (function () {
            function post(t) { try { window.webkit.messageHandlers.toast.postMessage({type:t}); } catch(e){} }
            requestAnimationFrame(function(){ post('ready'); });
        })();
    </script>
    </body></html>`;
}

// Safety net: if anything stalls, force-quit at 12s.
setTimeout(() => {
    LOG('hard-timeout reached, force quit');
    process.exit(0);
}, 12000);

import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import type { BrowserTab } from '@/atoms/browserTabs';
import { createLoadingWatchdog } from '@/lib/loadingWatchdog';
import i18n from '@/lib/i18n';
import { remoteNetworkLink, webviewHost, type WebviewHost } from '@/lib/webviewSupport';

// <webview> exists only in Electron. The web UI served by alma-server and the
// remote-computer window (connected.html) run this renderer as a plain page,
// where the element is an unknown tag that paints nothing, so a tab there says
// so and offers the page in a real browser.
const host = (): WebviewHost => webviewHost();
const hasWebview = (): boolean => host() === 'electron';

// Main asks a tab to draw its <webview> larger than its box (scaled back down
// with a transform) while a phone watches it on video, so the guest holds 2x
// the pixels on a 1x display; see IabManager.setHdRender.
interface HdRenderBridge {
    onHdRender?: (cb: (p: { webContentsId: number; factor: number }) => void) => () => void;
    reportHdViewport?: (webContentsId: number, width: number, height: number) => void;
}
const hdRenderBridge = (): HdRenderBridge | undefined => (window as unknown as { almaIab?: HdRenderBridge }).almaIab;

// Electron <webview> element surface we use.
interface WebviewElement extends HTMLElement {
    src: string;
    reload: () => void;
    goBack: () => void;
    goForward: () => void;
    canGoBack: () => boolean;
    canGoForward: () => boolean;
    getURL: () => string;
    getTitle: () => string;
    getWebContentsId: () => number;
    loadURL: (url: string) => Promise<void>;
    executeJavaScript: <T = unknown>(code: string) => Promise<T>;
    addEventListener: (
        event: string,
        cb: (event: Event & { url?: string; title?: string; errorDescription?: string; params?: WebviewContextMenuParams }) => void
    ) => void;
    removeEventListener: (
        event: string,
        cb: (event: Event & { url?: string; title?: string; errorDescription?: string; params?: WebviewContextMenuParams }) => void
    ) => void;
}

/** The subset of Electron's ContextMenuParams the guest page's right-click hands us. */
export interface WebviewContextMenuParams {
    x: number;
    y: number;
    linkURL: string;
    srcURL: string;
    pageURL: string;
    titleText: string;
    mediaType: 'none' | 'image' | 'audio' | 'video' | 'canvas' | 'file' | 'plugin';
    selectionText: string;
}

export interface BrowserTabHandle {
    reload: () => void;
    goBack: () => void;
    goForward: () => void;
    loadURL: (url: string) => void;
    getWebContentsId: () => number | null;
    /** Run a script in the guest page (whole-page capture for 「加入参考」). */
    executeJavaScript: <T = unknown>(code: string) => Promise<T | null>;
}

interface BrowserTabViewProps {
    tab: BrowserTab;
    active: boolean;
    /**
     * Keep the guest painting while another tab is shown (the agent's tab
     * browsing behind the user's page). A `display:none` webview stops
     * producing frames, which blanks the agent's screenshots and PIP mirror;
     * an invisible, unclickable one underneath the active tab keeps them live.
     */
    keepPainting?: boolean;
    /**
     * Whether the browser is on screen at all. The keep-alive host parks the
     * whole browser invisibly over the app while the sidebar is closed, and
     * `pointer-events` is per element: the active tab's own `auto` would win
     * over the host's `none` and turn the invisible guest into a click-eating
     * wall over the thread list (Been's 空气墙). Off → no tab takes input.
     */
    interactive?: boolean;
    partition: string;
    /** Report live nav-state changes (url/title/history/loading) back to the tab store. */
    onNavState: (patch: Partial<BrowserTab>) => void;
    /** Report the guest WebContents id once (re)ready, so the parent can bind the tab to CDP. */
    onReady: (webContentsId: number) => void;
    /** A full document navigation happened (drop inspect overlay etc.). */
    onDidNavigate?: () => void;
    /** The guest page was right-clicked: the parent draws Alma's own menu over it. */
    onContextMenu?: (params: WebviewContextMenuParams) => void;
    /**
     * Text was selected (or the selection collapsed → null) in the guest page,
     * reported by the guest preload (electron/webview-preload.ts). The rect is
     * in the guest's viewport coordinates, which are the <webview>'s own.
     */
    onSelection?: (selection: GuestSelection | null) => void;
}

export interface GuestSelection {
    text: string;
    rect: { x: number; y: number; width: number; height: number };
    viewport: { width: number; height: number };
}

function isGuestSelection(value: unknown): value is GuestSelection {
    if (!value || typeof value !== 'object') return false;
    const v = value as Partial<GuestSelection>;
    return typeof v.text === 'string' && !!v.rect && typeof v.rect.x === 'number' && typeof v.rect.y === 'number' && !!v.viewport;
}

/**
 * One live browser tab: a single <webview> that stays mounted while its tab
 * exists (hidden, not destroyed, when inactive — so background tabs keep their
 * page, history and scroll). The parent PreviewContainer renders one of these
 * per tab, shows only the active one, and drives it through the imperative
 * handle. The parent owns the CDP binding (see onReady) so exactly one tab —
 * the agent's while it has one, else the active one — is bound to IabManager
 * at a time.
 */
export const BrowserTabView = forwardRef<BrowserTabHandle, BrowserTabViewProps>(function BrowserTabView(
    { tab, active, keepPainting = false, interactive = true, partition, onNavState, onReady, onDidNavigate, onContextMenu, onSelection },
    ref
) {
    const webviewRef = useRef<WebviewElement | null>(null);
    const detachRef = useRef<(() => void) | null>(null);
    // The <webview> src is captured once, at the tab's first real URL. All later
    // navigation goes through the imperative loadURL so did-navigate updates
    // (redirects, link clicks, back/forward) never feed back into src — which
    // would re-navigate or loop. tab.url still tracks the committed URL for the
    // address bar, tab label and session-restore.
    const initialSrcRef = useRef<string>('');
    if (!initialSrcRef.current && tab.url) initialSrcRef.current = tab.url;

    // Latest callbacks in a ref so the listeners (attached once, when the element
    // mounts) always call the current props without needing to re-attach.
    const cbRef = useRef({ onNavState, onReady, onDidNavigate, onContextMenu, onSelection });
    cbRef.current = { onNavState, onReady, onDidNavigate, onContextMenu, onSelection };

    useImperativeHandle(
        ref,
        () => ({
            reload: () => webviewRef.current?.reload(),
            goBack: () => {
                if (webviewRef.current?.canGoBack()) webviewRef.current.goBack();
            },
            goForward: () => {
                if (webviewRef.current?.canGoForward()) webviewRef.current.goForward();
            },
            loadURL: (url: string) => {
                if (!hasWebview()) {
                    cbRef.current.onNavState({ url, title: url, loading: false });
                    return;
                }
                void webviewRef.current?.loadURL(url);
            },
            getWebContentsId: () => {
                try {
                    return webviewRef.current?.getWebContentsId() ?? null;
                } catch {
                    return null;
                }
            },
            executeJavaScript: async <T,>(code: string) => {
                try {
                    return (await webviewRef.current?.executeJavaScript<T>(code)) ?? null;
                } catch {
                    return null;
                }
            },
        }),
        []
    );

    // Callback ref: attach listeners exactly when the <webview> element mounts
    // (which, for a tab that starts blank, is only after its first navigation —
    // a plain useEffect([]) would have run before the element existed and missed
    // dom-ready, so the tab would never bind to CDP).
    const setWebviewNode = useCallback((node: HTMLElement | null) => {
        // Tear down any previous element's listeners first.
        detachRef.current?.();
        detachRef.current = null;
        webviewRef.current = node as WebviewElement | null;
        if (!node) return;
        const webview = node as WebviewElement;
        const loadingWatchdog = createLoadingWatchdog(() => cbRef.current.onNavState({ loading: false }), 30_000);

        const syncHistory = () => cbRef.current.onNavState({ canGoBack: webview.canGoBack(), canGoForward: webview.canGoForward() });
        const handleDidNavigate = (e: Event & { url?: string }) => {
            cbRef.current.onNavState({ url: e.url || webview.getURL(), canGoBack: webview.canGoBack(), canGoForward: webview.canGoForward(), loading: false });
            cbRef.current.onDidNavigate?.();
        };
        const handleDidNavigateInPage = (e: Event & { url?: string }) => {
            cbRef.current.onNavState({ url: e.url || webview.getURL(), canGoBack: webview.canGoBack(), canGoForward: webview.canGoForward() });
        };
        const handleStart = () => {
            cbRef.current.onNavState({ loading: true });
            // Some pages keep subresources alive forever or crash before
            // did-stop-loading. A tab spinner must never become permanent.
            loadingWatchdog.start();
        };
        const handleStop = () => {
            loadingWatchdog.clear();
            cbRef.current.onNavState({ loading: false });
            syncHistory();
        };
        const handleFailure = () => {
            loadingWatchdog.clear();
            cbRef.current.onNavState({ loading: false });
        };
        const handleTitle = (e: Event & { title?: string }) => {
            if (e.title) cbRef.current.onNavState({ title: e.title });
        };
        const handleDomReady = () => {
            try {
                const id = webview.getWebContentsId();
                if (typeof id === 'number') cbRef.current.onReady(id);
            } catch {
                // not attached yet
            }
        };
        const handleContextMenu = (e: Event & { params?: WebviewContextMenuParams }) => {
            if (e.params) cbRef.current.onContextMenu?.(e.params);
        };
        const handleIpcMessage = (e: Event & { channel?: string; args?: unknown[] }) => {
            if (e.channel !== 'alma:selection') return;
            const payload = e.args?.[0];
            cbRef.current.onSelection?.(isGuestSelection(payload) ? payload : null);
        };

        webview.addEventListener('did-navigate', handleDidNavigate);
        webview.addEventListener('did-navigate-in-page', handleDidNavigateInPage);
        webview.addEventListener('did-start-loading', handleStart);
        webview.addEventListener('did-stop-loading', handleStop);
        webview.addEventListener('did-fail-load', handleFailure);
        webview.addEventListener('render-process-gone', handleFailure);
        webview.addEventListener('page-title-updated', handleTitle);
        webview.addEventListener('dom-ready', handleDomReady);
        webview.addEventListener('context-menu', handleContextMenu);
        webview.addEventListener('ipc-message', handleIpcMessage);
        detachRef.current = () => {
            loadingWatchdog.clear();
            webview.removeEventListener('did-navigate', handleDidNavigate);
            webview.removeEventListener('did-navigate-in-page', handleDidNavigateInPage);
            webview.removeEventListener('did-start-loading', handleStart);
            webview.removeEventListener('did-stop-loading', handleStop);
            webview.removeEventListener('did-fail-load', handleFailure);
            webview.removeEventListener('render-process-gone', handleFailure);
            webview.removeEventListener('page-title-updated', handleTitle);
            webview.removeEventListener('dom-ready', handleDomReady);
            webview.removeEventListener('context-menu', handleContextMenu);
            webview.removeEventListener('ipc-message', handleIpcMessage);
        };
    }, []);

    // HD render: how many times larger than its box the element is drawn.
    const [hdFactor, setHdFactor] = useState(1);
    useEffect(() => {
        const bridge = hdRenderBridge();
        if (!bridge?.onHdRender) return;
        return bridge.onHdRender(({ webContentsId, factor }) => {
            let own: number | null = null;
            try {
                own = webviewRef.current?.getWebContentsId() ?? null;
            } catch {
                // not attached yet
            }
            if (own !== webContentsId) return;
            setHdFactor(factor > 1 ? factor : 1);
        });
    }, []);
    // While enlarged, the page must keep laying out at the box's own size:
    // report it (and every resize of the sidebar) to main.
    const wasHdRef = useRef(false);
    useEffect(() => {
        const webview = webviewRef.current;
        const box = webview?.parentElement;
        const bridge = hdRenderBridge();
        if (!webview || !box || !bridge?.reportHdViewport) return;
        if (hdFactor <= 1) {
            // Back to normal: tell main once the shrunk element has painted,
            // so it can drop the metrics override (a clear sent before the
            // shrink lands is swallowed by the guest).
            if (!wasHdRef.current) return;
            wasHdRef.current = false;
            let raf = requestAnimationFrame(() => {
                raf = requestAnimationFrame(() => {
                    try {
                        bridge.reportHdViewport!(webview.getWebContentsId(), 0, 0);
                    } catch {
                        // detached
                    }
                });
            });
            return () => cancelAnimationFrame(raf);
        }
        wasHdRef.current = true;
        const report = () => {
            let id: number | null = null;
            try {
                id = webview.getWebContentsId();
            } catch {
                return;
            }
            const rect = box.getBoundingClientRect();
            if (rect.width > 0 && rect.height > 0) bridge.reportHdViewport!(id, rect.width, rect.height);
        };
        report();
        const observer = new ResizeObserver(report);
        observer.observe(box);
        return () => observer.disconnect();
    }, [hdFactor]);

    // A blank "new tab" has never navigated — render nothing; the parent shows the idle state.
    if (!initialSrcRef.current) return null;

    if (!hasWebview()) {
        if (!active) return null;
        return (
            <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 px-6 text-center text-sm text-muted-foreground">
                <p>{i18n.t(host() === 'remote-window' ? 'artifactsUi.browserRemoteWindow' : 'artifactsUi.browserDesktopOnly')}</p>
                {host() === 'remote-window' && (
                    // The native window opens it in a window that browses
                    // through the remote computer (ho_remote_net.go).
                    <a
                        href={remoteNetworkLink(tab.url)}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="max-w-full truncate text-foreground underline underline-offset-4"
                    >
                        {i18n.t('artifactsUi.openThroughRemote', { url: tab.url })}
                    </a>
                )}
                <a
                    href={tab.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={
                        host() === 'remote-window'
                            ? 'max-w-full truncate text-xs underline underline-offset-4'
                            : 'max-w-full truncate text-foreground underline underline-offset-4'
                    }
                >
                    {i18n.t(host() === 'remote-window' ? 'artifactsUi.openInLocalBrowser' : 'artifactsUi.openInNewTab', { url: tab.url })}
                </a>
            </div>
        );
    }

    return (
        <webview
            ref={setWebviewNode as unknown as React.RefObject<HTMLElement>}
            src={initialSrcRef.current}
            partition={partition}
            // Keep painting when backgrounded so the PIP mirror / CDP capture stays live.
            webpreferences="backgroundThrottling=false"
            style={{
                position: 'absolute',
                inset: 0,
                width: hdFactor > 1 ? `${hdFactor * 100}%` : '100%',
                height: hdFactor > 1 ? `${hdFactor * 100}%` : '100%',
                transform: hdFactor > 1 ? `scale(${1 / hdFactor})` : undefined,
                transformOrigin: '0 0',
                border: 'none',
                display: active || keepPainting ? 'flex' : 'none',
                opacity: active ? 1 : 0,
                pointerEvents: active && interactive ? 'auto' : 'none',
                zIndex: active ? 1 : 0,
            }}
            // @ts-expect-error webview is an Electron-specific element
            allowpopups="true"
        />
    );
});

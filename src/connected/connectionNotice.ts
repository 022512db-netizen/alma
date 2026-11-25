import { subscribePhoneConnection, getPhoneConnectionState, type PhoneConnectionState } from '@/lib/phoneConnection';

// The window that shows another computer's Alma learns its theme, its
// settings and its threads through the tunnel. Until the tunnel first comes
// up, the app behind this notice has nothing to draw, so a road that never
// opens (relay unreachable, blocked network) left the window blank white.
// This notice says what is happening instead: connecting, or the error and a
// way to try again. It is plain DOM, not part of the React tree, so it shows
// even when the app itself fails to start.

type Lang = 'en' | 'zh' | 'ja';

const STRINGS: Record<Lang, { connecting: string; connectingBare: string; failed: string; retry: string }> = {
    en: { connecting: 'Connecting to {peer}…', connectingBare: 'Connecting…', failed: 'Can’t reach the other computer', retry: 'Try again' },
    zh: { connecting: '正在连接 {peer}…', connectingBare: '正在连接…', failed: '连不上另一台电脑', retry: '重试' },
    ja: { connecting: '{peer} に接続中…', connectingBare: '接続中…', failed: 'もう一台のコンピュータに接続できません', retry: '再試行' },
};

function pickLang(languages: readonly string[]): Lang {
    for (const l of languages) {
        const base = l.toLowerCase().split('-')[0];
        if (base === 'zh' || base === 'ja' || base === 'en') return base;
    }
    return 'en';
}

/** Shown while the tunnel has not come up yet, after this long. */
const CONNECTING_DELAY_MS = 800;
/** A tunnel still connecting after this long gets the retry button too. */
const SLOW_RETRY_MS = 15_000;

export interface ConnectionNoticeOptions {
    doc?: Document;
    languages?: readonly string[];
    reload?: () => void;
    subscribe?: (listener: () => void) => () => void;
    getState?: () => PhoneConnectionState;
}

/**
 * Covers the window until the tunnel is first online. Returns a disposer.
 * After the first `online`, it removes itself: later drops are the app's to
 * show and retry, with its UI already on screen.
 */
export function installConnectionNotice(opts: ConnectionNoticeOptions = {}): () => void {
    const doc = opts.doc ?? document;
    const s = STRINGS[pickLang(opts.languages ?? navigator.languages ?? [navigator.language])];
    const reload = opts.reload ?? (() => window.location.reload());
    const subscribe = opts.subscribe ?? subscribePhoneConnection;
    const getState = opts.getState ?? getPhoneConnectionState;

    const el = doc.createElement('div');
    el.setAttribute('data-connection-notice', '');
    el.setAttribute('role', 'status');
    el.style.cssText =
        'position:fixed;inset:0;z-index:2147483647;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:12px;padding:0 32px;text-align:center;font:14px system-ui,sans-serif;';
    // The theme comes from the host, so there is none yet: follow the system's.
    el.style.colorScheme = 'light dark';
    el.style.background = 'Canvas';
    el.style.color = 'CanvasText';
    const title = doc.createElement('div');
    title.style.fontWeight = '600';
    const detail = doc.createElement('div');
    detail.style.opacity = '0.7';
    detail.style.maxWidth = '480px';
    detail.style.wordBreak = 'break-word';
    const button = doc.createElement('button');
    button.type = 'button';
    button.textContent = s.retry;
    button.style.cssText =
        'margin-top:4px;padding:6px 14px;border-radius:6px;border:1px solid currentColor;background:transparent;color:inherit;font:inherit;cursor:pointer;';
    button.addEventListener('click', () => reload());
    el.append(title, detail, button);

    let shown = false;
    let failure: string | null = null;
    let slow = false;
    const slowTimer = setTimeout(() => {
        slow = true;
        render();
    }, SLOW_RETRY_MS);
    let done = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const show = () => {
        if (!shown && !done) {
            doc.body.appendChild(el);
            shown = true;
        }
    };

    const render = () => {
        if (done) return;
        const st = getState();
        // 'local' is the store's default, before the bridge dials: not ours.
        if (st.status === 'online' && st.kind !== 'local') {
            dispose();
            return;
        }
        if (st.status === 'error' || st.status === 'offline') {
            failure = [st.peer, st.error].filter(Boolean).join(' — ') || failure || st.status;
        }
        if (failure !== null) {
            // The app keeps redialing a failed tunnel; while it does, the
            // window still says it failed rather than flick back to
            // "Connecting…" with no way to act.
            if (timer) clearTimeout(timer);
            timer = null;
            title.textContent = s.failed;
            detail.textContent = failure;
            button.hidden = false;
            show();
            return;
        }
        title.textContent = st.peer ? s.connecting.replace('{peer}', st.peer) : s.connectingBare;
        detail.textContent = '';
        button.hidden = !slow;
        if (!shown && !timer) timer = setTimeout(show, CONNECTING_DELAY_MS);
    };

    const unsubscribe = subscribe(render);
    function dispose() {
        done = true;
        unsubscribe();
        if (timer) clearTimeout(timer);
        clearTimeout(slowTimer);
        el.remove();
    }
    render();
    return dispose;
}

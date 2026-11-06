/**
 * What Alma opens when it starts or its icon is clicked with no window open
 * (X request from a user who keeps an always-on Mac as the Alma host: "在客户端电脑上
 * 点 Alma 图标，打开的是本地的 Alma… 每次都得进设置再点 handoff").
 *
 * Settings → Remote Access keeps `remoteLaunch`:
 *  - openOnLaunch: 'lastRemote' (default) reopens the remembered host the user was
 *    last working in; 'local' always opens this computer's Alma; 'ask' asks.
 *  - clientOnly: this computer never runs its own Alma backend and goes straight to
 *    a remembered host (also `--client-only` on the command line, for that launch).
 *  - lastHostId / lastWindow: server-owned runtime state — which remembered host the
 *    user was last in, and whether the last focused window was a host window.
 *
 * Only the host is restored, never a workspace: the host window opens on the
 * host's own default.
 */

export type RemoteLaunchOpen = 'lastRemote' | 'local' | 'ask';

export interface RemoteLaunchSettings {
    openOnLaunch: RemoteLaunchOpen;
    clientOnly: boolean;
    lastHostId: string | null;
    lastWindow: 'local' | 'remote';
}

export const DEFAULT_REMOTE_LAUNCH: RemoteLaunchSettings = {
    openOnLaunch: 'lastRemote',
    clientOnly: false,
    lastHostId: null,
    lastWindow: 'local',
};

/** Keys the renderer must never write back: main owns them (a stale settings copy would roll them back). */
export const SERVER_OWNED_REMOTE_LAUNCH_KEYS = ['lastHostId', 'lastWindow'] as const;

export const CLIENT_ONLY_FLAG = '--client-only';

export function normalizeRemoteLaunch(raw: unknown): RemoteLaunchSettings {
    const source = raw && typeof raw === 'object' && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {};
    const open = source.openOnLaunch;
    return {
        openOnLaunch: open === 'local' || open === 'ask' || open === 'lastRemote' ? open : DEFAULT_REMOTE_LAUNCH.openOnLaunch,
        clientOnly: source.clientOnly === true,
        lastHostId: typeof source.lastHostId === 'string' && source.lastHostId ? source.lastHostId : null,
        lastWindow: source.lastWindow === 'remote' ? 'remote' : 'local',
    };
}

/** The `remoteLaunch` section of a stored settings JSON string (defaults when unreadable). */
export function remoteLaunchFromSettingsJson(json: string | null | undefined): RemoteLaunchSettings {
    if (!json) return { ...DEFAULT_REMOTE_LAUNCH };
    try {
        return normalizeRemoteLaunch((JSON.parse(json) as Record<string, unknown> | null)?.remoteLaunch);
    } catch {
        return { ...DEFAULT_REMOTE_LAUNCH };
    }
}

/**
 * Applies a patch to `remoteLaunch` inside a whole settings JSON string; every
 * other section is kept byte-for-byte as parsed.
 */
export function patchRemoteLaunchJson(json: string | null | undefined, patch: Partial<RemoteLaunchSettings>): string {
    let data: Record<string, unknown> = {};
    if (json) {
        try {
            const parsed: unknown = JSON.parse(json);
            if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) data = parsed as Record<string, unknown>;
        } catch {
            // Unparseable settings are not ours to repair; only remoteLaunch is written.
        }
    }
    const current = data.remoteLaunch && typeof data.remoteLaunch === 'object' && !Array.isArray(data.remoteLaunch) ? data.remoteLaunch : {};
    data.remoteLaunch = { ...(current as Record<string, unknown>), ...patch };
    return JSON.stringify(data);
}

/**
 * A settings save from a renderer carries the copy it loaded; the host it was
 * last in may have changed since. Replace those keys with the stored ones.
 */
export function keepServerOwnedRemoteLaunch(incoming: Record<string, unknown>, stored: Record<string, unknown>): void {
    const next = incoming.remoteLaunch;
    if (!next || typeof next !== 'object' || Array.isArray(next)) return;
    const prev = stored.remoteLaunch && typeof stored.remoteLaunch === 'object' ? (stored.remoteLaunch as Record<string, unknown>) : {};
    const out = next as Record<string, unknown>;
    for (const key of SERVER_OWNED_REMOTE_LAUNCH_KEYS) {
        if (key in prev) out[key] = prev[key];
        else delete out[key];
    }
}

export function clientOnlyRequested(argv: readonly string[], settings: RemoteLaunchSettings): boolean {
    return argv.includes(CLIENT_ONLY_FLAG) || settings.clientOnly;
}

export interface SavedHostRef {
    id: string;
    label: string;
}

export type LaunchTarget = { kind: 'local' } | { kind: 'remote'; hostId: string } | { kind: 'ask'; hosts: SavedHostRef[] };

/**
 * The window Alma opens on launch / Dock click with nothing open.
 * `hosts` are the remembered hosts, most recently opened first.
 */
export function decideLaunchTarget(settings: RemoteLaunchSettings, hosts: readonly SavedHostRef[], clientOnly: boolean): LaunchTarget {
    const preferred = clientOnlyHost(settings, hosts);
    if (clientOnly) return preferred ? { kind: 'remote', hostId: preferred } : { kind: 'ask', hosts: [] };
    if (hosts.length === 0) return { kind: 'local' };
    if (settings.openOnLaunch === 'ask') return { kind: 'ask', hosts: [...hosts] };
    if (settings.openOnLaunch === 'local') return { kind: 'local' };
    // lastRemote: only when the user was last in a host window, and that host is still remembered.
    if (settings.lastWindow === 'remote' && settings.lastHostId && hosts.some(h => h.id === settings.lastHostId)) {
        return { kind: 'remote', hostId: settings.lastHostId };
    }
    return { kind: 'local' };
}

/** The host a client-only computer connects to: the last one used, else the most recent remembered. */
export function clientOnlyHost(settings: RemoteLaunchSettings, hosts: readonly SavedHostRef[]): string | null {
    if (settings.lastHostId && hosts.some(h => h.id === settings.lastHostId)) return settings.lastHostId;
    return hosts[0]?.id ?? null;
}

/** Runs `probe`, failing with `Timed out` after `ms` if it has not settled. */
export async function withTimeout<T>(probe: Promise<T>, ms: number): Promise<T> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    try {
        return await Promise.race([
            probe,
            new Promise<never>((_, reject) => {
                timer = setTimeout(() => reject(new Error(`Timed out after ${Math.round(ms / 1000)}s`)), ms);
            }),
        ]);
    } finally {
        if (timer) clearTimeout(timer);
    }
}

/** The app language setting (general.language) from a stored settings JSON string. */
export function languageFromSettingsJson(json: string | null | undefined): string | undefined {
    if (!json) return undefined;
    try {
        const language = (JSON.parse(json) as { general?: { language?: unknown } } | null)?.general?.language;
        return typeof language === 'string' && language ? language : undefined;
    } catch {
        return undefined;
    }
}

export interface RemoteLaunchCopy {
    askTitle: string;
    askMessage: string;
    thisComputer: string;
    cannotReach: (host: string) => string;
    retry: string;
    otherHost: string;
    chooseHost: string;
    useClipboardLink: string;
    runLocally: string;
    quit: string;
    cancel: string;
    noHostMessage: string;
    noHostDetail: string;
    clientOnlyDetail: string;
    hostsMenu: string;
}

/** Native dialog/menu text for the launch path (it runs before any renderer, so no i18next). */
export function remoteLaunchCopy(locale: string): RemoteLaunchCopy {
    const lang = locale.toLowerCase();
    if (lang.startsWith('zh'))
        return {
            askTitle: '打开 Alma',
            askMessage: '打开哪台电脑上的 Alma？',
            thisComputer: '这台电脑',
            cannotReach: host => `连不上 ${host}`,
            retry: '重试',
            otherHost: '换一台主机…',
            chooseHost: '连接哪台主机？',
            useClipboardLink: '使用剪贴板里的配对链接',
            runLocally: '以本地模式运行 Alma',
            quit: '退出',
            cancel: '取消',
            noHostMessage: '还没有记住任何主机',
            noHostDetail:
                '这台电脑设置为只作为客户端运行。复制主机的配对链接（设置 → 远程访问）后选「使用剪贴板里的配对链接」，或以本地模式运行 Alma 再去设置里添加。',
            clientOnlyDetail: '这台电脑只作为客户端运行，没有启动本地的 Alma。',
            hostsMenu: '主机',
        };
    if (lang.startsWith('ja'))
        return {
            askTitle: 'Alma を開く',
            askMessage: 'どのコンピューターの Alma を開きますか？',
            thisComputer: 'このコンピューター',
            cannotReach: host => `${host} に接続できません`,
            retry: '再試行',
            otherHost: '別のホスト…',
            chooseHost: '接続するホストは？',
            useClipboardLink: 'クリップボードのペアリングリンクを使う',
            runLocally: 'ローカルモードで Alma を実行',
            quit: '終了',
            cancel: 'キャンセル',
            noHostMessage: '記憶されたホストがありません',
            noHostDetail:
                'このコンピューターはクライアント専用に設定されています。ホストのペアリングリンク（設定 → リモートアクセス）をコピーして「クリップボードのペアリングリンクを使う」を選ぶか、ローカルモードで起動して設定から追加してください。',
            clientOnlyDetail: 'このコンピューターはクライアント専用で、ローカルの Alma は起動していません。',
            hostsMenu: 'ホスト',
        };
    return {
        askTitle: 'Open Alma',
        askMessage: 'Which computer’s Alma do you want to open?',
        thisComputer: 'This computer',
        cannotReach: host => `Can’t reach ${host}`,
        retry: 'Retry',
        otherHost: 'Another host…',
        chooseHost: 'Connect to which host?',
        useClipboardLink: 'Use the pairing link on the clipboard',
        runLocally: 'Run Alma locally',
        quit: 'Quit',
        cancel: 'Cancel',
        noHostMessage: 'No remembered host yet',
        noHostDetail:
            'This computer is set to run only as a client. Copy your host’s pairing link (Settings → Remote Access) and choose “Use the pairing link on the clipboard”, or run Alma locally and add the host in Settings.',
        clientOnlyDetail: 'This computer runs only as a client; its own Alma is not running.',
        hostsMenu: 'Hosts',
    };
}

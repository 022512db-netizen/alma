import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { useLocation } from 'react-router-dom';
import { herdrHosts, type HerdrHost, type HostsState } from './hosts';
import { AgentsStore, type AgentsState } from './agentsStore';
import { ChatStore, type ChatState } from './chatStore';
import { attentionCount, useActivity } from './activity';

export function useHerdrHosts(): HostsState {
    return useSyncExternalStore(herdrHosts.subscribe, herdrHosts.getState);
}

/** The selected computer and its agents. */
export function useSelectedHost(): { host: HerdrHost | null; store: AgentsStore | null } {
    const hosts = useHerdrHosts();
    const host = hosts.hosts.find(h => h.id === hosts.selected) ?? null;
    const store = useMemo(() => (hosts.ready && host ? herdrHosts.store(host.id) : null), [hosts.ready, host]);
    return { host, store };
}

const EMPTY_SUBSCRIBE = () => () => {};
const NO_STATE = () => null;

export function useAgents(store: AgentsStore | null): AgentsState | null {
    return useSyncExternalStore(store?.subscribe ?? EMPTY_SUBSCRIBE, store?.getState ?? NO_STATE);
}

/** One pane's conversation, followed while mounted. */
export function useChat(store: AgentsStore | null, paneID: string): { chat: ChatStore | null; state: ChatState | null } {
    const chat = useMemo(() => (store ? new ChatStore(store.backend, paneID) : null), [store, paneID]);
    useEffect(() => {
        chat?.start();
        return () => chat?.stop();
    }, [chat]);
    const state = useSyncExternalStore(chat?.subscribe ?? EMPTY_SUBSCRIBE, chat?.getState ?? NO_STATE);
    return { chat, state };
}

export const isAgentsPath = (path: string) => path === '/agents' || path.startsWith('/agents/');

/** The pane a route shows: /agents/<host>/<pane>. */
export function agentsRoute(path: string): { host: string; pane: string } | null {
    const m = /^\/agents\/([^/]+)\/([^/]+)\/?$/.exec(path);
    return m ? { host: decodeURIComponent(m[1]), pane: decodeURIComponent(m[2]) } : null;
}

export const paneRoute = (host: string, pane: string) => `/agents/${encodeURIComponent(host)}/${encodeURIComponent(pane)}`;

/** A remote computer's whole screen. */
export const screenRoute = (host: string) => `/agents/${encodeURIComponent(host)}/screen`;

const LAST_AGENTS = 'alma.herdr.lastAgentsPath';
const LAST_ALMA = 'alma.herdr.lastAlmaPath';

/** Remembers where each side of the sidebar toggle was, so switching back returns there. */
export function useRememberSidePaths(): void {
    const { pathname, search } = useLocation();
    useEffect(() => {
        try {
            sessionStorage.setItem(isAgentsPath(pathname) ? LAST_AGENTS : LAST_ALMA, pathname + search);
        } catch {
            /* falls back to the side's root */
        }
    }, [pathname, search]);
}

export function lastSidePath(agents: boolean): string {
    try {
        return sessionStorage.getItem(agents ? LAST_AGENTS : LAST_ALMA) || (agents ? '/agents' : '/');
    } catch {
        return agents ? '/agents' : '/';
    }
}

/** How many conversations on the selected computer ask something or have news. */
export function useNeedsYouCount(): number {
    const { store } = useSelectedHost();
    const agents = useAgents(store);
    const activity = useActivity(store);
    return agents ? attentionCount(agents.snapshot, activity) : 0;
}

/** Ticks every `ms` while mounted, for stopwatches. */
export function useNow(ms: number, on = true): number {
    const [now, setNow] = useState(() => Date.now());
    useEffect(() => {
        if (!on) return;
        const t = setInterval(() => setNow(Date.now()), ms);
        return () => clearInterval(t);
    }, [ms, on]);
    return now;
}

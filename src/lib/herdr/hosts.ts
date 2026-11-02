// The computers whose herdr this window can drive: this one, and the ones
// remembered from a pairing link (reached LAN-direct or through the relay by
// the main process's tunnel). Each has one AgentsStore for the life of the
// window, started the first time something looks at it.

import { backendFor, localBaseURL, LOCAL_HOST_ID } from './backend';
import { AgentsStore } from './agentsStore';

export type HostRoute = 'direct' | 'relay';

export interface HostTunnelStatus {
    state: 'idle' | 'connecting' | 'ready' | 'closed' | 'error';
    route: HostRoute | null;
    error?: string;
    switching: boolean;
    /** The computer replaced this pairing code; it has to be paired again. */
    repair?: boolean;
}

export interface HerdrHost {
    id: string;
    label: string;
    remote: boolean;
    /** The tunnel to a remembered computer; null for this one. */
    status: HostTunnelStatus | null;
}

export interface HostsState {
    ready: boolean;
    hosts: HerdrHost[];
    /** Remembering computers needs the system keychain. */
    canRemember: boolean;
    selected: string;
}

const SELECTED_KEY = 'alma.herdr.host';
/** A computer away this long gets its tunnel started over, then twice as long each time after. */
const HEAL_FIRST_MS = 60_000;
const HEAL_MAX_MS = 5 * 60_000;

function readSelected(): string {
    try {
        return localStorage.getItem(SELECTED_KEY) || LOCAL_HOST_ID;
    } catch {
        return LOCAL_HOST_ID;
    }
}

class HostsRegistry {
    private state: HostsState = { ready: false, hosts: [], canRemember: false, selected: readSelected() };
    private listeners = new Set<() => void>();
    private stores = new Map<string, AgentsStore>();
    private redials = new Map<string, Set<() => void>>();
    private base: string | null = null;
    private token = '';
    private loading: Promise<void> | null = null;
    private unsubscribe: (() => void) | null = null;
    private heal = new Map<string, { timer: ReturnType<typeof setTimeout> | null; delay: number }>();

    getState = (): HostsState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        void this.load();
        return () => this.listeners.delete(fn);
    };

    /** Called whenever the host's tunnel comes back or moves between the relay and the LAN. */
    onRedial(id: string, fn: () => void): () => void {
        const set = this.redials.get(id) ?? new Set();
        this.redials.set(id, set);
        set.add(fn);
        return () => set.delete(fn);
    }

    private set(patch: Partial<HostsState>): void {
        this.state = { ...this.state, ...patch };
        for (const fn of this.listeners) fn();
    }

    load(): Promise<void> {
        if (!this.loading) {
            this.loading = this.refresh().catch(() => {
                this.loading = null;
            });
        }
        return this.loading;
    }

    /** Reads the remembered computers again, after one was added, renamed or forgotten. */
    async refresh(): Promise<void> {
        this.base = await localBaseURL();
        const api = window.almaHerdrRemote;
        const info = api ? await api.info() : { token: '', canRemember: false, hosts: [] };
        this.token = info.token;
        if (api && !this.unsubscribe) {
            this.unsubscribe = api.onStatus(({ id, status }) => this.takeStatus(id, status as HostTunnelStatus));
        }
        const previous = new Map(this.state.hosts.map(h => [h.id, h]));
        const hosts: HerdrHost[] = [
            { id: LOCAL_HOST_ID, label: '', remote: false, status: null },
            ...info.hosts.map(h => ({ id: h.id, label: h.label, remote: true, status: previous.get(h.id)?.status ?? null })),
        ];
        for (const [id, store] of this.stores) {
            if (!hosts.some(h => h.id === id)) {
                store.stop();
                this.stores.delete(id);
            }
        }
        const selected = hosts.some(h => h.id === this.state.selected) ? this.state.selected : LOCAL_HOST_ID;
        this.set({ ready: true, hosts, canRemember: info.canRemember, selected });
        for (const h of hosts) {
            if (h.remote && !h.status) void api?.status(h.id).then(s => this.takeStatus(h.id, s as HostTunnelStatus));
        }
    }

    private takeStatus(id: string, status: HostTunnelStatus): void {
        const i = this.state.hosts.findIndex(h => h.id === id);
        if (i < 0) return;
        const before = this.state.hosts[i].status;
        const hosts = this.state.hosts.slice();
        hosts[i] = { ...hosts[i], status };
        this.set({ hosts });
        // The tunnel came back, or moved between the relay and the LAN: redial now rather than after a backoff.
        if (status.state === 'ready' && (before?.state !== 'ready' || before.route !== status.route)) {
            this.stores.get(id)?.kick();
            for (const fn of this.redials.get(id) ?? []) fn();
        }
        this.watchHealth(id, status);
    }

    /**
     * A computer that stays away while its agents are on screen gets the
     * tunnel and the store started over, the way a relaunch would: a link
     * wedged in "Connecting…" used to need exactly that.
     */
    private watchHealth(id: string, status: HostTunnelStatus): void {
        const entry = this.heal.get(id) ?? { timer: null, delay: HEAL_FIRST_MS };
        this.heal.set(id, entry);
        if (status.state === 'ready') {
            if (entry.timer) clearTimeout(entry.timer);
            entry.timer = null;
            entry.delay = HEAL_FIRST_MS;
            return;
        }
        if (entry.timer || !this.stores.has(id)) return;
        entry.timer = setTimeout(() => {
            entry.timer = null;
            const host = this.state.hosts.find(h => h.id === id);
            if (!host || host.status?.state === 'ready' || !this.stores.has(id)) return;
            this.reconnect(id);
            entry.delay = Math.min(entry.delay * 2, HEAL_MAX_MS);
            if (host.status) this.watchHealth(id, host.status);
        }, entry.delay);
    }

    /** Start a remembered computer's link over: a new tunnel, and the agents redialled on it. */
    reconnect(id: string): void {
        if (id === LOCAL_HOST_ID) return;
        void window.almaHerdrRemote
            ?.reconnect(id)
            .catch(() => {})
            .finally(() => this.stores.get(id)?.restart());
    }

    select(id: string): void {
        if (id === this.state.selected) return;
        try {
            localStorage.setItem(SELECTED_KEY, id);
        } catch {
            /* remembered for this window only */
        }
        this.set({ selected: id });
    }

    /** The host's store, started; null until the local server's address is known. */
    store(id: string): AgentsStore | null {
        if (!this.base) return null;
        let store = this.stores.get(id);
        if (!store) {
            if (id !== LOCAL_HOST_ID) void window.almaHerdrRemote?.connect(id).catch(() => {});
            store = new AgentsStore(backendFor(id, this.base, this.token));
            this.stores.set(id, store);
            store.start();
        }
        return store;
    }

    /** Stores already running, for counts across computers without dialing every one. */
    running(id: string): AgentsStore | null {
        return this.stores.get(id) ?? null;
    }
}

export const herdrHosts = new HostsRegistry();

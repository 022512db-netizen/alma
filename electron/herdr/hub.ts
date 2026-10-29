import fs from 'fs';
import os from 'os';
import { HerdrClient } from './client';

/** An agent moving between lifecycle states, e.g. working → blocked. */
export interface HerdrStatusChange {
    pane_id: string;
    tab_id: string;
    workspace_id: string;
    agent: string;
    title: string;
    from: string;
    to: string;
    at: number;
}

/** What the phone receives on /ws/herdr. */
export type HerdrHubMessage =
    | { type: 'snapshot'; snapshot: unknown }
    /** `reason` says why herdr is offline: where Alma looked, or what went wrong. */
    | { type: 'herdr'; online: boolean; reason?: string }
    | { type: 'status'; change: HerdrStatusChange };

interface SnapPane {
    pane_id: string;
    tab_id: string;
    workspace_id: string;
    agent?: string | null;
    agent_status?: string | null;
    terminal_title_stripped?: string | null;
}

type Listener = (message: HerdrHubMessage) => void;

const POLL_MS = 2_000;
const IDLE_POLL_MS = 10_000;
const DEBOUNCE_MS = 80;

/**
 * Keeps the latest herdr snapshot and fans changes out to the phone. herdr
 * events trigger a debounced refresh; a slow poll catches what the topology
 * events don't cover (agent status, titles). When herdr isn't running the
 * hub only checks for its socket now and then.
 */
export class HerdrHub {
    private snapshotJson: string | null = null;
    private snapshot: unknown = null;
    private status = new Map<string, string>();
    private online = false;
    private offlineReason: string | undefined;
    private listeners = new Set<Listener>();
    private pollTimer: NodeJS.Timeout | null = null;
    private debounceTimer: NodeJS.Timeout | null = null;
    private unsubscribe: (() => void) | null = null;
    private eventBackoff = 1_000;
    private eventRetryAt = 0;
    private refreshing = false;
    private stopped = true;

    constructor(readonly client: HerdrClient) {}

    start(): void {
        if (!this.stopped) return;
        this.stopped = false;
        void this.refresh();
    }

    stop(): void {
        this.stopped = true;
        if (this.pollTimer) clearTimeout(this.pollTimer);
        if (this.debounceTimer) clearTimeout(this.debounceTimer);
        this.pollTimer = this.debounceTimer = null;
        this.unsubscribe?.();
        this.unsubscribe = null;
    }

    /** Asks for a refresh soon, e.g. after the phone changed something. */
    kick(): void {
        if (this.stopped || this.debounceTimer) return;
        this.debounceTimer = setTimeout(() => {
            this.debounceTimer = null;
            void this.refresh();
        }, DEBOUNCE_MS);
    }

    /** Registers a listener and returns its first messages and a way to leave. */
    join(listener: Listener): { initial: HerdrHubMessage[]; leave: () => void } {
        this.listeners.add(listener);
        const initial: HerdrHubMessage[] = [{ type: 'herdr', online: this.online, reason: this.offlineReason }];
        if (this.snapshot) initial.push({ type: 'snapshot', snapshot: this.snapshot });
        return { initial, leave: () => this.listeners.delete(listener) };
    }

    currentSnapshot(): unknown {
        return this.snapshot;
    }

    isOnline(): boolean {
        return this.online;
    }

    /** Why herdr is offline, when it is. */
    whyOffline(): string | undefined {
        return this.offlineReason;
    }

    private schedulePoll(ms: number): void {
        if (this.stopped) return;
        if (this.pollTimer) clearTimeout(this.pollTimer);
        this.pollTimer = setTimeout(() => void this.refresh(), ms);
    }

    private async refresh(): Promise<void> {
        if (this.stopped || this.refreshing) return;
        this.refreshing = true;
        try {
            const snap = await this.read();
            if (!snap) return;
            this.setOnline(true);
            this.ensureEvents();
            this.apply(snap);
            this.schedulePoll(POLL_MS);
        } finally {
            this.refreshing = false;
        }
    }

    private apply(snap: Record<string, unknown>): void {
        const json = JSON.stringify(snap);
        const changed = json !== this.snapshotJson;
        const first = this.snapshotJson === null;
        this.snapshotJson = json;
        this.snapshot = snap;

        const panes = Array.isArray(snap.panes) ? (snap.panes as SnapPane[]) : [];
        const next = new Map<string, string>();
        const changes: HerdrStatusChange[] = [];
        const now = Date.now();
        for (const p of panes) {
            if (!p.agent) continue;
            const to = p.agent_status ?? '';
            next.set(p.pane_id, to);
            const prev = this.status.get(p.pane_id);
            if (!first && prev !== undefined && prev !== to) {
                changes.push({
                    pane_id: p.pane_id,
                    tab_id: p.tab_id,
                    workspace_id: p.workspace_id,
                    agent: p.agent,
                    title: p.terminal_title_stripped ?? '',
                    from: prev,
                    to,
                    at: now,
                });
            }
        }
        this.status = next;

        if (changed) this.broadcast({ type: 'snapshot', snapshot: snap });
        for (const change of changes) this.broadcast({ type: 'status', change });
    }

    private ensureEvents(): void {
        if (this.unsubscribe || this.stopped || Date.now() < this.eventRetryAt) return;
        const started = Date.now();
        this.unsubscribe = this.client.subscribe(
            () => this.kick(),
            () => {
                this.unsubscribe = null;
                if (this.stopped) return;
                if (Date.now() - started > 10_000) this.eventBackoff = 1_000;
                // The first refresh after the backoff reopens the stream.
                this.eventRetryAt = Date.now() + this.eventBackoff;
                this.eventBackoff = Math.min(this.eventBackoff * 2, 15_000);
            }
        );
    }

    /**
     * The snapshot from the socket in use, or else from the first other
     * candidate that answers, which becomes the one in use: herdr may live
     * under another config directory or session, and a socket file can
     * outlive its server.
     */
    private async read(): Promise<Record<string, unknown> | null> {
        const current = this.client.socket;
        const sockets = [current, ...this.client.sockets().filter(s => s !== current)].filter(s => fs.existsSync(s));
        if (!sockets.length) {
            this.setOnline(false, `No herdr socket at ${this.client.sockets().map(tilde).join(', ')}`);
            this.schedulePoll(IDLE_POLL_MS);
            return null;
        }
        let failure = '';
        for (const socket of sockets) {
            this.client.socket = socket;
            try {
                return await this.client.snapshot();
            } catch (err) {
                failure ||= `herdr at ${tilde(socket)} didn't answer: ${err instanceof Error ? err.message : String(err)}`;
            }
        }
        this.client.socket = current;
        this.setOnline(false, failure);
        this.schedulePoll(POLL_MS);
        return null;
    }

    private setOnline(on: boolean, reason?: string): void {
        const changed = this.online !== on || (!on && reason !== this.offlineReason);
        this.offlineReason = on ? undefined : reason;
        if (!changed) return;
        this.online = on;
        if (!on) {
            // Forget statuses so a herdr restart doesn't look like changes.
            this.status.clear();
            this.snapshotJson = null;
        }
        this.broadcast({ type: 'herdr', online: on, reason: this.offlineReason });
    }

    private broadcast(message: HerdrHubMessage): void {
        for (const listener of this.listeners) {
            try {
                listener(message);
            } catch {
                /* one bad listener doesn't stop the rest */
            }
        }
    }
}

const tilde = (p: string): string => (p.startsWith(os.homedir()) ? `~${p.slice(os.homedir().length)}` : p);

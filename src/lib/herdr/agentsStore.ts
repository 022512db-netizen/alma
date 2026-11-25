// The coding agents on one herdr host: state over /ws/herdr, actions over
// /api/herdr/rpc. A port of the iOS client's AgentsModel; one per host, so
// switching computers swaps it with everything else that belongs to a host.

/* eslint-disable @typescript-eslint/no-explicit-any */
import type { HerdrBackend } from './backend';
import {
    EMPTY_SNAPSHOT,
    findPane,
    firstString,
    moving,
    paneAgentName,
    paneCanRestart,
    parseSnapshot,
    restartErrorMessage,
    snapshotPanes,
    type AgentKind,
    type HerdrPane,
    type HerdrSnapshot,
    type HerdrTab,
    type HerdrWorkspace,
} from './models';

export class AgentError extends Error {}

export type RestartPhase = { kind: 'quitting' } | { kind: 'reopening' } | { kind: 'ready' } | { kind: 'done' } | { kind: 'failed'; message: string };

export interface AgentRestart {
    phase: RestartPhase;
    agentName: string;
    thenPrompt: string | null;
    started: number;
    finished: number | null;
    /** The request was cut off, so the snapshot says when it's done. */
    lost: boolean;
    afterItemID: string | null;
    anchored: boolean;
}

export const restartRunning = (r: AgentRestart | undefined) => !!r && (r.phase.kind === 'quitting' || r.phase.kind === 'reopening');

export interface AgentsState {
    /** null until the host answers; false when its Alma has no herdr support. */
    available: boolean | null;
    /** Whether herdr is running on the host. */
    herdrOnline: boolean;
    /** Why herdr is offline, as that computer's Alma says: where it looked, or what failed. */
    offlineReason: string | null;
    snapshot: HerdrSnapshot;
    /** The socket is open and has said hello. */
    connected: boolean;
    /** The snapshot came from the host, not from before a reconnect. */
    live: boolean;
    /** Workspaces muted for the phone; null when the host's Alma can't mute. */
    muted: Set<string> | null;
    mutedTabs: Set<string> | null;
    restarts: Record<string, AgentRestart>;
}

const sleep = (ms: number, signal?: AbortSignal) =>
    new Promise<void>(resolve => {
        const t = setTimeout(resolve, ms);
        signal?.addEventListener('abort', () => (clearTimeout(t), resolve()), { once: true });
    });

/** herdr's answer to a method it doesn't know, or an older host's to one it doesn't let clients call. */
export function lacksMethod(e: unknown): boolean {
    const m = e instanceof Error ? e.message : '';
    return m.includes('unknown variant') || m.includes('not available from the phone');
}

/**
 * herdr's answer to a prompt for an agent it started but never saw become
 * ready, or a herdr before 0.7.5's, which has no agent.prompt ("invalid
 * request: unknown variant `agent.prompt`"): either way the text is pasted.
 */
export function promptNotReady(e: unknown): boolean {
    return e instanceof Error && (e.message.includes('is not an active named agent') || e.message.includes('unknown variant'));
}

/** herdr's answer to `agent.start` in a pane whose shell isn't at its prompt yet. */
export function shellNotReady(e: unknown): boolean {
    return e instanceof Error && e.message.includes('not an available shell');
}

/** herdr-core's refusal of a shell whose startup asks a yes/no question ("Would you like to update? [Y/n]"). */
export function shellAsks(e: unknown): boolean {
    return e instanceof Error && e.message.includes('the shell asks');
}

// How long a new tab's shell gets to reach its prompt: 60 × 500ms.
const START_ATTEMPTS = 60;
const START_RETRY_MS = 500;

export class AgentsStore {
    private state: AgentsState = {
        available: null,
        herdrOnline: true,
        offlineReason: null,
        snapshot: EMPTY_SNAPSHOT,
        connected: false,
        live: false,
        muted: null,
        mutedTabs: null,
        restarts: {},
    };
    private listeners = new Set<() => void>();
    private abort: AbortController | null = null;
    private socket: WebSocket | null = null;

    constructor(readonly backend: HerdrBackend) {}

    getState = (): AgentsState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    };

    private set(patch: Partial<AgentsState>): void {
        this.state = { ...this.state, ...patch };
        for (const fn of this.listeners) fn();
    }

    start(): void {
        if (this.abort) return;
        this.abort = new AbortController();
        void this.run(this.abort.signal);
    }

    stop(): void {
        this.abort?.abort();
        this.abort = null;
        this.socket?.close();
        this.socket = null;
    }

    /** After the tunnel changed roads or the window woke: a dead socket redials now. */
    kick(): void {
        if (this.state.available === false) {
            this.set({ available: null });
            this.stop();
            this.start();
        } else {
            this.socket?.close();
        }
    }

    /** From the beginning, on a link that was just started over; what is on screen stays until the new snapshot. */
    restart(): void {
        if (this.state.available === false) this.set({ available: null });
        this.stop();
        this.start();
    }

    private async run(signal: AbortSignal): Promise<void> {
        // An older Alma answers unknown routes with its web app, not JSON.
        while (this.state.available === null && !signal.aborted) {
            try {
                const r = await this.backend.get('/api/herdr/info', signal);
                this.set({ available: r.ok && typeof r.json?.online === 'boolean' });
            } catch {
                await sleep(3000, signal);
            }
        }
        if (this.state.available !== true || signal.aborted) return;
        void this.loadMutes();
        let delay = 1000;
        // A socket that just closed redials once straight away before the page
        // says it lost the host: a tunnel moving between the relay and the LAN
        // closes every socket on purpose and is back within a second.
        let redialNow = false;
        while (!signal.aborted) {
            const heard = await this.listen(signal);
            if (signal.aborted) return;
            if (heard) {
                delay = 1000;
                redialNow = true;
                await sleep(200, signal);
                continue;
            }
            if (redialNow) {
                redialNow = false;
                await sleep(300, signal);
                continue;
            }
            this.set({ connected: false });
            await sleep(delay, signal);
            delay = Math.min(delay * 2, 8000);
        }
    }

    /** One socket's life; true when it delivered anything. */
    private listen(signal: AbortSignal): Promise<boolean> {
        return new Promise(resolve => {
            let heard = false;
            let ws: WebSocket;
            try {
                ws = this.backend.socket('/ws/herdr?client=desktop');
            } catch {
                resolve(false);
                return;
            }
            this.socket = ws;
            const done = () => {
                if (this.socket === ws) this.socket = null;
                signal.removeEventListener('abort', onAbort);
                resolve(heard);
            };
            const onAbort = () => ws.close();
            signal.addEventListener('abort', onAbort, { once: true });
            ws.onmessage = e => {
                let json: any;
                try {
                    json = JSON.parse(String(e.data));
                } catch {
                    return;
                }
                heard = true;
                if (!this.state.connected) this.set({ connected: true });
                this.apply(json);
            };
            ws.onclose = done;
            ws.onerror = () => ws.close();
        });
    }

    private apply(j: any): void {
        switch (j?.type) {
            case 'snapshot': {
                const snap = parseSnapshot(j.snapshot);
                this.set({ snapshot: snap, live: true });
                this.followRestarts();
                break;
            }
            case 'herdr': {
                const online = j.online !== false;
                const offlineReason = !online && typeof j.reason === 'string' ? j.reason : null;
                this.set(online ? { herdrOnline: true, offlineReason } : { herdrOnline: false, offlineReason, snapshot: EMPTY_SNAPSHOT, live: true });
                break;
            }
            default:
                // Status changes reach the user through the snapshot.
                break;
        }
    }

    // MARK: Actions

    async rpc(method: string, params: Record<string, unknown> = {}): Promise<any> {
        const r = await this.backend.post('/api/herdr/rpc', { method, params });
        if (r.json?.error) throw new AgentError(r.json.error.message ?? 'herdr error');
        if (!r.ok) throw new AgentError(`The computer answered with HTTP ${r.status}.`);
        return r.json?.result ?? null;
    }

    async prompt(pane: HerdrPane, text: string) {
        try {
            return await this.rpc('agent.prompt', { target: pane.id, text });
        } catch (e) {
            if (!promptNotReady(e)) throw e;
            // herdr never calls a pi it started with agent.start ready (its
            // hook owns the state, so the screen isn't checked) and turns every
            // prompt away (Discord: oioio). Paste it in and press Enter, as the
            // phone does.
            await this.rpc('pane.send_text', { pane_id: pane.id, text: `\x1b[200~${text}\x1b[201~` });
            await sleep(150);
            return this.rpc('pane.send_keys', { pane_id: pane.id, keys: ['enter'] });
        }
    }

    sendKeys(pane: HerdrPane, keys: string[]) {
        return this.rpc('pane.send_keys', { pane_id: pane.id, keys });
    }

    sendText(pane: HerdrPane, text: string) {
        return this.rpc('pane.send_text', { pane_id: pane.id, text });
    }

    /** Text the pane shows now. `ansi` keeps colors. */
    async screen(pane: HerdrPane, ansi: boolean): Promise<string> {
        const res = await this.rpc('pane.read', { pane_id: pane.id, source: 'visible', format: ansi ? 'ansi' : 'text' });
        return res?.read?.text ?? '';
    }

    // MARK: Restart

    private patchRestart(id: string, patch: Partial<AgentRestart> | null): void {
        const restarts = { ...this.state.restarts };
        if (patch === null) delete restarts[id];
        else if (restarts[id]) restarts[id] = { ...restarts[id], ...patch };
        else return;
        this.set({ restarts });
    }

    /**
     * Quits the pane's agent and opens its session again, then sends
     * `thenPrompt`. The host does it all in one request, so a client that
     * drops off halfway can't leave the agent quit.
     */
    restartAgent(pane: HerdrPane, thenPrompt: string | null = null): void {
        if (!paneCanRestart(pane) || restartRunning(this.state.restarts[pane.id])) return;
        const id = pane.id;
        const name = paneAgentName(pane);
        this.set({
            restarts: {
                ...this.state.restarts,
                [id]: {
                    phase: { kind: 'quitting' },
                    agentName: name,
                    thenPrompt,
                    started: Date.now(),
                    finished: null,
                    lost: false,
                    afterItemID: null,
                    anchored: false,
                },
            },
        });
        void (async () => {
            const body: Record<string, string> = { pane_id: id };
            if (thenPrompt) body.then_prompt = thenPrompt;
            try {
                const r = await this.backend.post('/api/herdr/restart-agent', body);
                if (r.status === 404) this.failRestart(id, `Update Alma on that computer to restart ${name} from here.`);
                else if (r.json?.error) this.failRestart(id, restartErrorMessage(r.json.error.code, r.json.error.message, name));
                else if (!r.ok) this.failRestart(id, `The computer answered with HTTP ${r.status}.`);
                else this.finishRestart(id);
            } catch {
                // The host carries on without us: follow it in the snapshot.
                this.patchRestart(id, { lost: true });
                this.followRestarts();
                await sleep(90_000);
                if (restartRunning(this.state.restarts[id])) {
                    this.failRestart(id, `Lost touch with the computer while ${name} restarted. Check the screen.`);
                }
            }
        })();
    }

    dismissRestart(paneID: string): void {
        const r = this.state.restarts[paneID];
        if (r && !restartRunning(r)) this.patchRestart(paneID, null);
    }

    /** Where the "Restarted" line goes: after the last chat item seen when the restart began. */
    anchorRestart(paneID: string, afterItemID: string | null): void {
        if (this.state.restarts[paneID]?.anchored === false) this.patchRestart(paneID, { afterItemID, anchored: true });
    }

    private followRestarts(): void {
        for (const [id, r] of Object.entries(this.state.restarts)) {
            if (!restartRunning(r)) continue;
            const pane = findPane(this.state.snapshot, id);
            if (!pane) continue;
            if (pane.agent === null && r.phase.kind === 'quitting') this.patchRestart(id, { phase: { kind: 'reopening' } });
            else if (pane.agent !== null && r.phase.kind === 'reopening' && r.lost) this.finishRestart(id);
        }
    }

    private finishRestart(id: string): void {
        if (!restartRunning(this.state.restarts[id])) return;
        this.patchRestart(id, { phase: { kind: 'ready' }, finished: Date.now() });
        setTimeout(() => {
            if (this.state.restarts[id]?.phase.kind === 'ready') this.patchRestart(id, { phase: { kind: 'done' } });
        }, 1500);
    }

    private failRestart(id: string, message: string): void {
        this.patchRestart(id, { phase: { kind: 'failed', message } });
    }

    // MARK: Tabs and workspaces

    /** Opens a tab in the workspace and starts the agent in it; returns its pane once the snapshot shows it. */
    async newAgentTab(workspace: HerdrWorkspace, cwd: string | null, agent: AgentKind = 'claude'): Promise<string | null> {
        const params: Record<string, unknown> = { workspace_id: workspace.id, focus: false };
        if (cwd) params.cwd = cwd;
        const res = await this.rpc('tab.create', params);
        const paneID = firstString('pane_id', res);
        if (!paneID) return null;
        void this.startAgent(agent, paneID);
        await this.waitForPane(paneID);
        return paneID;
    }

    /** Opens a workspace in `cwd` and, when asked, starts an agent in its first pane. */
    async newWorkspace(label: string | null, cwd: string | null, agent: AgentKind | null): Promise<string | null> {
        const params: Record<string, unknown> = { focus: false };
        if (label) params.label = label;
        if (cwd) params.cwd = cwd;
        const res = await this.rpc('workspace.create', params);
        const paneID = firstString('pane_id', res);
        if (!paneID) return null;
        if (agent) void this.startAgent(agent, paneID);
        await this.waitForPane(paneID);
        return paneID;
    }

    private async waitForPane(paneID: string): Promise<void> {
        for (let i = 0; i < 40 && !findPane(this.state.snapshot, paneID); i++) await sleep(100);
    }

    /**
     * herdr's `agent.start` types the command once the shell is at its
     * prompt, and refuses a pane whose shell is still reading its rc files
     * (a big repo, a slow prompt): that is asked again until the prompt is
     * up. A herdr or host without it, or a shell that never settles, gets
     * the command typed.
     */
    private startAgent(agent: AgentKind, paneID: string): Promise<void> {
        return (async () => {
            const name = `${agent}-${crypto.randomUUID().slice(0, 8)}`;
            for (let attempt = 0; ; attempt++) {
                try {
                    await this.rpc('agent.start', { name, kind: agent, pane_id: paneID });
                    return;
                } catch (e) {
                    if (shellNotReady(e) && attempt < START_ATTEMPTS - 1) {
                        await sleep(START_RETRY_MS);
                        continue;
                    }
                    // A question the shell's startup still waits on would take the typed command.
                    if (!lacksMethod(e) && (!shellNotReady(e) || shellAsks(e))) {
                        console.warn(`[herdr] agent.start ${agent} in ${paneID} failed:`, e);
                        return;
                    }
                    break;
                }
            }
            await this.rpc('pane.send_text', { pane_id: paneID, text: agent }).catch(() => {});
            await this.rpc('pane.send_keys', { pane_id: paneID, keys: ['enter'] }).catch(() => {});
        })();
    }

    rename(tab: HerdrTab, label: string) {
        return this.rpc('tab.rename', { tab_id: tab.id, label });
    }

    renameWorkspace(ws: HerdrWorkspace, label: string) {
        return this.rpc('workspace.rename', { workspace_id: ws.id, label });
    }

    close(tab: HerdrTab) {
        return this.rpc('tab.close', { tab_id: tab.id });
    }

    closeWorkspace(ws: HerdrWorkspace) {
        return this.rpc('workspace.close', { workspace_id: ws.id });
    }

    /** Moves a tab to `offset` among its workspace's tabs; shows at once, the next snapshot undoes a failed move. */
    moveTab(tab: HerdrTab, offset: number) {
        const s = this.state.snapshot;
        this.set({
            snapshot: {
                ...s,
                tabs: moving(
                    tab.id,
                    offset,
                    s.tabs,
                    t => t.id,
                    t => t.workspaceID === tab.workspaceID
                ),
            },
        });
        return this.rpc('tab.move', { tab_id: tab.id, insert_index: offset });
    }

    moveWorkspace(ws: HerdrWorkspace, offset: number) {
        const s = this.state.snapshot;
        this.set({
            snapshot: {
                ...s,
                workspaces: moving(
                    ws.id,
                    offset,
                    s.workspaces,
                    w => w.id,
                    () => true
                ),
            },
        });
        return this.rpc('workspace.move', { workspace_id: ws.id, insert_index: offset });
    }

    // MARK: Mutes (they silence the phone's pushes)

    private async loadMutes(): Promise<void> {
        try {
            const r = await this.backend.get('/api/herdr/mutes');
            if (r.ok) this.takeMutes(r.json);
        } catch {
            /* an older host: no mutes */
        }
    }

    private takeMutes(json: any): boolean {
        if (!Array.isArray(json?.workspaces)) return false;
        this.set({
            muted: new Set(json.workspaces.filter((x: unknown) => typeof x === 'string')),
            mutedTabs: Array.isArray(json.tabs) ? new Set(json.tabs.filter((x: unknown) => typeof x === 'string')) : null,
        });
        return true;
    }

    async setMuted(target: { workspace: HerdrWorkspace } | { tab: HerdrTab }, on: boolean): Promise<void> {
        const body = 'workspace' in target ? { workspace: target.workspace.id, muted: on } : { tab: target.tab.id, muted: on };
        const r = await this.backend.put('/api/herdr/mutes', body);
        if (!r.ok || !this.takeMutes(r.json)) throw new AgentError(`The computer answered with HTTP ${r.status}.`);
    }

    // MARK: Files

    /** Puts an image, or any file under `name`, on the host; returns its path there. */
    async upload(data: Blob, mimeType: string, name?: string): Promise<string> {
        const q = name ? `?name=${encodeURIComponent(name)}` : '';
        const r = await this.backend.request('POST', `/api/herdr/upload${q}`, {
            body: data,
            // A named file is bytes to the host, whatever it is: sent as
            // application/json, say, a host's JSON parser would take it first.
            headers: { 'content-type': name ? 'application/octet-stream' : mimeType || 'application/octet-stream' },
        });
        const path = r.json?.path;
        if (r.ok && typeof path === 'string') return path;
        if (r.status === 415 && name) throw new AgentError('Update Alma on that computer to send files.');
        throw new AgentError(typeof r.json?.error === 'string' ? r.json.error : `Upload failed (HTTP ${r.status}).`);
    }

    panesOf(tab: HerdrTab): HerdrPane[] {
        return snapshotPanes(this.state.snapshot, tab.id);
    }
}

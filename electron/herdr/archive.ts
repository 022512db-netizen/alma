/**
 * Archived chats: herdr tabs closed to free the computer, kept on record so
 * the user can open them again.
 *
 * Every herdr tab runs a coding agent, and each one holds hundreds of MB.
 * When a workspace has more tabs than the user's limit, the chats nobody
 * has used for a long time are archived: their tab is closed (the agent
 * quits), and what it takes to open the same session again — the agent,
 * its session, its flags, where it ran — goes on this list. Reopening
 * starts the agent on that session in a new tab of the same workspace.
 */
import fs from 'fs';
import path from 'path';
import { isResumable } from './restart';

export interface ArchivedChat {
    id: string;
    archived_at: number;
    /** 'auto': the workspace had too many tabs; 'manual': the user archived it. */
    reason: 'auto' | 'manual';
    workspace_id: string;
    workspace: string;
    /** The workspace's folder, to open it again if it is gone. */
    folder: string | null;
    /** The tab's own label, when it had one. */
    tab: string;
    /** What the chat was about: its latest turn, else the terminal title. */
    title: string;
    agent: string;
    /** The agent's session id (pi: its session file). */
    session: string;
    cwd: string | null;
    /** The flags the agent was started with (restart.ts keptFlags). */
    args: string[];
    /** When the chat was last used, before it was archived. */
    last_active_at: number | null;
}

export interface ArchiveSettings {
    /** Archive idle chats by themselves. */
    enabled: boolean;
    /** Tabs a workspace keeps before idle ones are archived. */
    max_tabs: number;
    /** How long a chat sits unused before it may be archived. */
    idle_hours: number;
    /** Quit the agents of idle chats and keep their tabs; the first input wakes them (sleep.ts). */
    sleep_enabled: boolean;
    /** How long a chat sits unused before its agent goes to sleep. */
    sleep_minutes: number;
    /** Chats Alma opened for a task quit their agent sooner, once the task is over (sleep.ts sleepLimit). */
    reap_enabled: boolean;
    /** How long such a chat sits unused before its agent quits. */
    reap_minutes: number;
}

export const DEFAULT_ARCHIVE_SETTINGS: ArchiveSettings = { enabled: true, max_tabs: 6, idle_hours: 3, sleep_enabled: true, sleep_minutes: 30, reap_enabled: true, reap_minutes: 10 };

/** The most chats the list keeps; the oldest go first. */
export const ARCHIVE_KEEP = 300;

interface ArchiveFile {
    settings?: Partial<ArchiveSettings>;
    chats?: unknown[];
}

export class HerdrArchive {
    private chats: ArchivedChat[];
    private prefs: ArchiveSettings;

    constructor(private readonly file: string) {
        const f = HerdrArchive.read(file);
        this.prefs = HerdrArchive.cleanSettings(f.settings);
        this.chats = (f.chats ?? []).map(HerdrArchive.cleanChat).filter((c): c is ArchivedChat => !!c);
    }

    list(): ArchivedChat[] {
        return this.chats.map(c => ({ ...c, args: [...c.args] }));
    }

    count(): number {
        return this.chats.length;
    }

    get(id: string): ArchivedChat | undefined {
        return this.chats.find(c => c.id === id);
    }

    settings(): ArchiveSettings {
        return { ...this.prefs };
    }

    setSettings(change: Partial<ArchiveSettings>): ArchiveSettings {
        this.prefs = HerdrArchive.cleanSettings({ ...this.prefs, ...change });
        this.save();
        return this.settings();
    }

    /** Puts a chat first; one already archived for the same session is replaced. */
    add(chat: Omit<ArchivedChat, 'id'> & { id?: string }): ArchivedChat {
        const entry: ArchivedChat = { ...chat, id: chat.id || `${chat.archived_at.toString(36)}-${Math.random().toString(36).slice(2, 8)}` };
        this.chats = [entry, ...this.chats.filter(c => !(c.agent === entry.agent && c.session === entry.session))].slice(0, ARCHIVE_KEEP);
        this.save();
        return entry;
    }

    remove(id: string): boolean {
        const before = this.chats.length;
        this.chats = this.chats.filter(c => c.id !== id);
        if (this.chats.length === before) return false;
        this.save();
        return true;
    }

    /** A session that is open again (reopened by hand, resumed in a terminal) leaves the list. */
    forgetSessions(open: { agent: string; session: string }[]): boolean {
        if (!open.length || !this.chats.length) return false;
        const keys = new Set(open.map(o => `${o.agent}\n${o.session}`));
        const left = this.chats.filter(c => !keys.has(`${c.agent}\n${c.session}`));
        if (left.length === this.chats.length) return false;
        this.chats = left;
        this.save();
        return true;
    }

    private save(): void {
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            fs.writeFileSync(this.file, JSON.stringify({ settings: this.prefs, chats: this.chats }));
        } catch {
            /* the list only lasts this run */
        }
    }

    static cleanSettings(v: Partial<ArchiveSettings> | undefined): ArchiveSettings {
        const d = DEFAULT_ARCHIVE_SETTINGS;
        const num = (x: unknown, min: number, max: number, def: number) =>
            typeof x === 'number' && Number.isFinite(x) ? Math.min(max, Math.max(min, x)) : def;
        return {
            enabled: typeof v?.enabled === 'boolean' ? v.enabled : d.enabled,
            max_tabs: Math.round(num(v?.max_tabs, 1, 100, d.max_tabs)),
            idle_hours: num(v?.idle_hours, 0.25, 24 * 30, d.idle_hours),
            sleep_enabled: typeof v?.sleep_enabled === 'boolean' ? v.sleep_enabled : d.sleep_enabled,
            sleep_minutes: Math.round(num(v?.sleep_minutes, 5, 24 * 60, d.sleep_minutes)),
            reap_enabled: typeof v?.reap_enabled === 'boolean' ? v.reap_enabled : d.reap_enabled,
            reap_minutes: Math.round(num(v?.reap_minutes, 1, 24 * 60, d.reap_minutes)),
        };
    }

    private static cleanChat(v: unknown): ArchivedChat | null {
        if (!v || typeof v !== 'object') return null;
        const o = v as Record<string, unknown>;
        const str = (x: unknown) => (typeof x === 'string' ? x : '');
        if (!str(o.id) || !str(o.agent) || !str(o.session)) return null;
        return {
            id: str(o.id),
            archived_at: typeof o.archived_at === 'number' ? o.archived_at : 0,
            reason: o.reason === 'manual' ? 'manual' : 'auto',
            workspace_id: str(o.workspace_id),
            workspace: str(o.workspace),
            folder: typeof o.folder === 'string' ? o.folder : null,
            tab: str(o.tab),
            title: str(o.title),
            agent: str(o.agent),
            session: str(o.session),
            cwd: typeof o.cwd === 'string' ? o.cwd : null,
            args: Array.isArray(o.args) ? o.args.filter((a): a is string => typeof a === 'string') : [],
            last_active_at: typeof o.last_active_at === 'number' ? o.last_active_at : null,
        };
    }

    private static read(file: string): ArchiveFile {
        try {
            const v: unknown = JSON.parse(fs.readFileSync(file, 'utf8'));
            return v && typeof v === 'object' && !Array.isArray(v) ? (v as ArchiveFile) : {};
        } catch {
            return {};
        }
    }
}

export interface ArchivePane {
    pane_id: string;
    workspace_id: string;
    tab_id: string;
    agent?: string | null;
    agent_status?: string | null;
    agent_session?: { agent?: string; kind?: string; value?: string } | null;
    focused?: boolean;
}

interface ArchiveSnapshot {
    tabs?: { tab_id: string; workspace_id: string; focused?: boolean }[];
    panes?: ArchivePane[];
}

export interface ArchivePolicy {
    maxTabs: number;
    idleMs: number;
    now: number;
    /** The most tabs one sweep closes. */
    perSweep: number;
    /** When the chat in a pane was last used; null when nobody knows. */
    lastActive(pane: ArchivePane): number | null;
    /** Chats that stay whatever happens: pinned, followed, on another computer. */
    keep(pane: ArchivePane): boolean;
}

export interface ArchiveCandidate {
    pane: ArchivePane;
    lastActive: number;
}

/** The agent a pane's session opens with (omp's session goes out as pi's). */
export function resumableAgentOf(p: ArchivePane): string | null {
    const agent = p.agent === 'omp' ? 'omp' : (p.agent_session?.agent ?? p.agent ?? null);
    return isResumable(agent) ? agent : null;
}

/**
 * The tabs to archive now: in every workspace over the limit, the chats
 * idle the longest, until it is back at the limit. A tab qualifies only
 * when it holds one pane, with an agent that can open its session again,
 * that isn't working or waiting on the person, isn't in view, and hasn't
 * been used for `idleMs`. A tab with a split, a plain shell or a chat we
 * can't bring back is never closed: it still counts toward the limit.
 */
export function pickArchivable(snapshot: unknown, policy: ArchivePolicy): ArchiveCandidate[] {
    const s = (snapshot as ArchiveSnapshot | null) ?? {};
    const panes = s.panes ?? [];
    const byTab = new Map<string, ArchivePane[]>();
    for (const p of panes) byTab.set(p.tab_id, [...(byTab.get(p.tab_id) ?? []), p]);
    const byWorkspace = new Map<string, { tab_id: string; focused?: boolean }[]>();
    for (const t of s.tabs ?? []) {
        if (!byTab.has(t.tab_id)) continue;
        byWorkspace.set(t.workspace_id, [...(byWorkspace.get(t.workspace_id) ?? []), t]);
    }
    const out: ArchiveCandidate[] = [];
    for (const tabs of byWorkspace.values()) {
        const over = tabs.length - policy.maxTabs;
        if (over <= 0) continue;
        const idle: ArchiveCandidate[] = [];
        for (const t of tabs) {
            const ps = byTab.get(t.tab_id) ?? [];
            if (ps.length !== 1 || t.focused) continue;
            const p = ps[0];
            if (p.focused || !resumableAgentOf(p) || !p.agent_session?.value) continue;
            if (p.agent_status === 'working' || p.agent_status === 'blocked') continue;
            if (policy.keep(p)) continue;
            const last = policy.lastActive(p);
            if (last === null || policy.now - last < policy.idleMs) continue;
            idle.push({ pane: p, lastActive: last });
        }
        idle.sort((a, b) => a.lastActive - b.lastActive);
        out.push(...idle.slice(0, over));
    }
    return out.sort((a, b) => a.lastActive - b.lastActive).slice(0, policy.perSweep);
}

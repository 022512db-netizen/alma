// Tells the user, on this Mac, when an agent on any of the computers asks
// something or finishes: a toast that opens it, and the Dock icon's count.
// The phone gets its own pushes; these are for the user at the desk.

import i18n from '@/lib/i18n';
import { activityFor, attentionCount } from './activity';
import type { AgentsStore } from './agentsStore';
import type { HerdrBackend } from './backend';
import { paneRoute } from './hooks';
import { herdrHosts } from './hosts';
import { findTab, findWorkspace, parseChatPage, type AgentStatus, type HerdrChatItem, type HerdrPane, type HerdrSnapshot } from './models';

/** The panes whose agent went to asking, or from working to done, between two snapshots. */
export function needsYouBetween(before: ReadonlyMap<string, AgentStatus>, s: HerdrSnapshot): HerdrPane[] {
    return s.panes.filter(p => {
        const was = before.get(p.id);
        if (!p.agent || was === undefined || was === p.agentStatus) return false;
        return p.agentStatus === 'blocked' || (p.agentStatus === 'done' && was === 'working');
    });
}

export interface AlertWords {
    title: string;
    /** The tab (when the latest task named the toast), the space (unless the tab is the title) and the computer. */
    subtitle: string;
    /** What happened: finished, or waiting on the user. */
    status: string;
}

/** The words of a toast: the latest task (else the tab), where it is, and what happened. */
export function alertWords(s: HerdrSnapshot, p: HerdrPane, hostLabel: string): AlertWords {
    const tab = findTab(s, p.tabID);
    const workspace = findWorkspace(s, p.workspaceID)?.label ?? '';
    const tabName = tab ? tab.label || i18n.t('herdr.notify.tab', { n: tab.number }) : '';
    const status = i18n.t(p.agentStatus === 'blocked' ? 'herdr.notify.needsYou' : 'herdr.notify.finished');
    const task = p.turnTitle?.trim();
    if (task) return { title: task, subtitle: [tabName, workspace, hostLabel].filter(Boolean).join(' · '), status };
    return {
        title: tabName || workspace || p.agent || 'herdr',
        subtitle: [tabName ? workspace : '', hostLabel].filter(Boolean).join(' · '),
        status,
    };
}

/**
 * What the agent last said, as up to five lines of plain text: the reply it
 * finished on, or what it wants to run when it is waiting on a permission.
 * Markdown is flattened, so the toast reads as words, not syntax.
 */
export function lastWords(items: HerdrChatItem[]): string | null {
    for (let i = items.length - 1; i >= 0; i--) {
        const it = items[i];
        // A teammate's message starts a lead turn just as the user's does.
        if (it.kind === 'user' || it.kind === 'teammate') return null;
        if (it.kind === 'tool' && it.tool && !it.tool.done) {
            const what = it.tool.summary?.trim();
            return what ? `${it.tool.name}: ${what}` : it.tool.name;
        }
        if (it.kind !== 'assistant' || !it.text?.trim()) continue;
        const text = it.text
            .replace(/```[\s\S]*?(```|$)/g, ' ')
            .replace(/`([^`]*)`/g, '$1')
            .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
            .replace(/^\s{0,3}(#{1,6}|>|[-*+]|\d+[.)])\s+/gm, '')
            .replace(/(\*\*|__|~~)(.+?)\1/g, '$2')
            .replace(/\|/g, ' ')
            .replace(/\s+/g, ' ')
            .trim();
        if (!text) continue;
        return text.length > 400 ? `${text.slice(0, 399).trimEnd()}…` : text;
    }
    return null;
}

/** The pane's last words, if its transcript answers in time; the toast doesn't wait long. */
async function fetchLastWords(backend: HerdrBackend, paneID: string): Promise<string | null> {
    // The transcript lands a moment after the status turns.
    await new Promise(r => setTimeout(r, 700));
    try {
        const r = await backend.get(`/api/herdr/chat?${new URLSearchParams({ pane: paneID, limit: '12' })}`, AbortSignal.timeout(2_500));
        const page = parseChatPage(r.json?.page);
        return page ? lastWords(page.items) : null;
    } catch {
        return null;
    }
}

let started = false;

/** Watches every computer's agents for the life of the window. */
export function startHerdrNotifier(): void {
    const api = window.almaHerdrRemote;
    if (started || !api?.alert) return;
    started = true;
    const watched = new Map<string, { store: AgentsStore; stop: () => void }>();
    let badge = -1;

    const countBadge = () => {
        let n = 0;
        for (const { store } of watched.values()) n += attentionCount(store.getState().snapshot, activityFor(store).getState());
        if (n !== badge) api.badge?.((badge = n));
    };

    const watch = (hostId: string, store: AgentsStore) => {
        let statuses: Map<string, AgentStatus> | null = null;
        let last: HerdrSnapshot | null = null;
        const check = () => {
            const s = store.getState();
            // Back from a dropped link: what changed meanwhile is old news.
            if (!s.connected) statuses = null;
            if (!s.live || s.snapshot === last) return;
            last = s.snapshot;
            if (statuses) {
                for (const p of needsYouBetween(statuses, s.snapshot)) {
                    if (s.muted?.has(p.workspaceID) || s.mutedTabs?.has(p.tabID)) continue;
                    const host = herdrHosts.getState().hosts.find(h => h.id === hostId);
                    const words = alertWords(s.snapshot, p, host?.remote ? host.label : '');
                    const tone = p.agentStatus === 'blocked' ? ('attention' as const) : ('done' as const);
                    void fetchLastWords(store.backend, p.id).then(said =>
                        api.alert({
                            key: `${hostId}:${p.id}:${p.agentStatus}`,
                            title: words.title,
                            subtitle: words.subtitle,
                            body: said ?? words.status,
                            status: said ? { label: words.status, tone } : undefined,
                            cta: i18n.t('herdr.notify.open'),
                            path: paneRoute(hostId, p.id),
                        })
                    );
                }
            }
            statuses = new Map(s.snapshot.panes.map(p => [p.id, p.agentStatus]));
            countBadge();
        };
        const offStore = store.subscribe(check);
        const offActivity = activityFor(store).subscribe(countBadge);
        check();
        return () => (offStore(), offActivity());
    };

    const sync = () => {
        const { ready, hosts } = herdrHosts.getState();
        if (!ready) return;
        for (const h of hosts) {
            if (watched.has(h.id)) continue;
            const store = herdrHosts.store(h.id);
            if (store) watched.set(h.id, { store, stop: watch(h.id, store) });
        }
        for (const [id, w] of watched) {
            if (hosts.some(h => h.id === id)) continue;
            w.stop();
            watched.delete(id);
        }
        countBadge();
    };
    herdrHosts.subscribe(sync);
    sync();
}

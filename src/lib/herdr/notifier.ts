// Tells the user, on this Mac, when an agent on any of the computers asks
// something or finishes: a toast that opens it, and the Dock icon's count.
// The phone gets its own pushes; these are for the user at the desk.

import i18n from '@/lib/i18n';
import { activityFor, attentionCount } from './activity';
import type { AgentsStore } from './agentsStore';
import { paneRoute } from './hooks';
import { herdrHosts } from './hosts';
import { findTab, findWorkspace, type AgentStatus, type HerdrPane, type HerdrSnapshot } from './models';

/** The panes whose agent went to asking, or from working to done, between two snapshots. */
export function needsYouBetween(before: ReadonlyMap<string, AgentStatus>, s: HerdrSnapshot): HerdrPane[] {
    return s.panes.filter(p => {
        const was = before.get(p.id);
        if (!p.agent || was === undefined || was === p.agentStatus) return false;
        return p.agentStatus === 'blocked' || (p.agentStatus === 'done' && was === 'working');
    });
}

/** The words of a toast: the tab, then what happened and where. */
export function alertWords(s: HerdrSnapshot, p: HerdrPane, hostLabel: string): { title: string; body: string } {
    const tab = findTab(s, p.tabID);
    const workspace = findWorkspace(s, p.workspaceID)?.label ?? '';
    const tabName = tab ? tab.label || i18n.t('herdr.notify.tab', { n: tab.number }) : '';
    const what = i18n.t(p.agentStatus === 'blocked' ? 'herdr.notify.needsYou' : 'herdr.notify.finished');
    return {
        title: tabName || workspace || p.agent || 'herdr',
        body: [what, tabName ? workspace : '', hostLabel].filter(Boolean).join(' · '),
    };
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
                    api.alert({
                        key: `${hostId}:${p.id}:${p.agentStatus}`,
                        ...words,
                        cta: i18n.t('herdr.notify.open'),
                        path: paneRoute(hostId, p.id),
                    });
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

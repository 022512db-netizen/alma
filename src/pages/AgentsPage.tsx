// The Herdr side of the window: one conversation on a computer. With none
// chosen it opens the newest, as a chat app opens on its latest thread.

import { useEffect, useRef, useState } from 'react';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { useNavigate, useParams } from 'react-router-dom';
import { Loader2, MonitorX, PanelLeft, SquareSlash } from 'lucide-react';
import { toast } from 'sonner';
import { useI18n } from '@/hooks/useI18n';
import { herdrHosts } from '@/lib/herdr/hosts';
import { conversations, useActivity } from '@/lib/herdr/activity';
import { paneRoute, useAgents, useHerdrHosts, useSelectedHost } from '@/lib/herdr/hooks';
import { findPane, type HerdrPane } from '@/lib/herdr/models';
import { PaneView } from '@/components/herdr/PaneView';
import { RemoteScreen } from '@/components/herdr/RemoteScreen';
import { useHostName } from '@/components/herdr/HostRouteLine';

function readProject(host: string): string | null {
    try {
        return localStorage.getItem(`alma.herdr.project.${host}`);
    } catch {
        return null;
    }
}

function Empty({ icon, title, detail, children }: { icon: React.ReactNode; title: string; detail?: string; children?: React.ReactNode }) {
    return (
        // Centred by margins, not justify-center, so a long list scrolls instead of losing its top.
        <div className="flex h-full flex-col overflow-y-auto px-6">
            <div className="m-auto flex w-full flex-col items-center gap-2 py-10 text-center">
                {icon}
                <div className="text-[14px] font-medium">{title}</div>
                {detail && <div className="max-w-[360px] text-[12.5px] text-muted-foreground">{detail}</div>}
                {children}
            </div>
        </div>
    );
}

/** "On your local Wi-Fi" when the link to a computer moves off the relay, as on the phone. */
function useDirectRouteToast() {
    const { t } = useI18n();
    const { host } = useSelectedHost();
    const last = useRef<{ id: string; route: string | null } | null>(null);
    const route = host?.status?.state === 'ready' ? host.status.route : null;
    useEffect(() => {
        if (!host?.remote) return;
        const prev = last.current;
        last.current = { id: host.id, route };
        if (prev?.id === host.id && prev.route === 'relay' && route === 'direct') {
            toast(t('herdr.route.directToast'), { description: t('herdr.route.directToastDetail') });
        }
    }, [host?.id, host?.remote, route, t]);
}

/** `screen`: the computer's whole screen instead of a conversation. */
// The Agents page is not a chat: there is no built-in browser dock on screen
// here. Without this, a link in an agent's reply opened in the dock of the
// last Alma chat, out of sight, and the click seemed to do nothing (Discord:
// Been). With no dock in context, links go to the system browser.
export function AgentsPage(props: { screen?: boolean }) {
    return (
        <ArtifactWorkspaceContext.Provider value={null}>
            <AgentsPageBody {...props} />
        </ArtifactWorkspaceContext.Provider>
    );
}

function AgentsPageBody({ screen = false }: { screen?: boolean }) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const params = useParams<{ host?: string; pane?: string }>();
    const hosts = useHerdrHosts();
    const { host, store } = useSelectedHost();
    const agents = useAgents(store);
    const hostName = useHostName();
    const activity = useActivity(store);
    useDirectRouteToast();

    // The route names the computer: follow it when the route changes. Not
    // when the selection does: picking another computer in the sidebar
    // selects it before the navigation away from this one's pane lands, and
    // following the old route then switched straight back.
    const followed = useRef<string | null>(null);
    useEffect(() => {
        if (!params.host) followed.current = null;
        if (!params.host || !hosts.ready || followed.current === params.host) return;
        if (!hosts.hosts.some(h => h.id === params.host)) return;
        followed.current = params.host;
        herdrHosts.select(params.host);
    }, [params.host, hosts.ready, hosts.hosts]);

    // The pane as last seen: while the link is down, or herdr restarts, the
    // page keeps showing it instead of going blank.
    const [lastPane, setLastPane] = useState<HerdrPane | null>(null);
    const live = agents && params.pane ? findPane(agents.snapshot, params.pane) : null;
    useEffect(() => {
        if (live) setLastPane(live);
    }, [live]);
    const held = agents && !(agents.connected && agents.herdrOnline) && lastPane?.id === params.pane ? lastPane : null;
    const pane = live ?? held;

    // No conversation chosen: open the one on top of the list, in the project
    // the sidebar shows.
    const ready = !screen && !params.pane && host && agents?.live && agents.herdrOnline;
    const top = ready ? (conversations(agents.snapshot, activity, readProject(host.id))[0] ?? conversations(agents.snapshot, activity, null)[0]) : null;
    const topPane = top?.pane.id;
    const hostID = host?.id;
    useEffect(() => {
        if (hostID && topPane) navigate(paneRoute(hostID, topPane), { replace: true });
    }, [hostID, topPane, navigate]);

    if (!hosts.ready || (params.host && host?.id !== params.host && hosts.hosts.some(h => h.id === params.host))) {
        return <Empty icon={<Loader2 className="size-5 animate-spin text-muted-foreground" />} title={t('herdr.empty.connecting')} />;
    }

    if (screen) {
        if (host?.remote && store) return <RemoteScreen key={host.id} host={host} store={store} />;
        return <Empty icon={<MonitorX className="size-6 text-muted-foreground/70" strokeWidth={1.5} />} title={t('herdr.remoteScreen.thisComputer')} />;
    }

    if (params.pane) {
        if (store && agents && pane) return <PaneView store={store} agents={agents} pane={pane} />;
        if (!agents || !agents.connected || !agents.live) {
            return <Empty icon={<Loader2 className="size-5 animate-spin text-muted-foreground" />} title={t('herdr.empty.connecting')} />;
        }
        return (
            <Empty
                icon={<SquareSlash className="size-6 text-muted-foreground/70" strokeWidth={1.5} />}
                title={t('herdr.page.paneClosed')}
                detail={t('herdr.page.paneClosedDetail')}
            />
        );
    }

    if (!host || !agents || !agents.live || !agents.herdrOnline) {
        return (
            <Empty
                icon={<PanelLeft className="size-6 text-muted-foreground/70" strokeWidth={1.5} />}
                title={t('herdr.page.pick', { name: hostName(host) })}
                detail={t('herdr.page.pickDetail')}
            />
        );
    }
    if (top) return <Empty icon={<Loader2 className="size-5 animate-spin text-muted-foreground" />} title={t('herdr.empty.connecting')} />;
    return (
        <Empty
            icon={<PanelLeft className="size-6 text-muted-foreground/70" strokeWidth={1.5} />}
            title={t('herdr.page.noAgents')}
            detail={t('herdr.page.noAgentsDetail')}
        />
    );
}

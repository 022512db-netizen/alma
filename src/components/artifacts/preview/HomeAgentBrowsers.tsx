import { useEffect } from 'react';
import { useSetAtom } from 'jotai';
import { agentBrowsingWorkspacesAtom, browserTabsAtom, openUrlForBackgroundAgent, withAgentBrowsingWorkspace } from '@/atoms/browserTabs';
import { BackgroundAgentBrowsers } from './BackgroundAgentBrowsers';

/**
 * The home page has no artifact sidebar, so nothing there would answer an
 * `iab:open-tab` push — an agent (or the phone's live Browser tab) asking
 * for a sidebar browser while the Mac sits on the home page got "no in-app
 * browser bound" after a 15s wait. Every workspace is off-screen here, so
 * each request parks an agent tab exactly as a background thread's would;
 * entering the thread later hands the tab to the sidebar's PreviewContainer.
 */
export function HomeAgentBrowsers() {
    const setBrowserTabs = useSetAtom(browserTabsAtom);
    const setAgentBrowsingWorkspaces = useSetAtom(agentBrowsingWorkspacesAtom);

    useEffect(() => {
        const iab = (
            window as unknown as {
                almaIab?: { onOpenTab?: (cb: (p: { workspaceId: string | null; url: string; envId?: string | null }) => void) => () => void };
            }
        ).almaIab;
        if (!iab?.onOpenTab) return;
        return iab.onOpenTab(({ workspaceId, url, envId }) => {
            // A request without a workspace has nowhere to park: it belongs to
            // a workspace-less thread, which only the sidebar can host.
            if (!workspaceId) return;
            setBrowserTabs(prev => ({ ...prev, [workspaceId]: openUrlForBackgroundAgent(prev[workspaceId], url, envId ?? undefined) }));
            setAgentBrowsingWorkspaces(list => withAgentBrowsingWorkspace(list, workspaceId));
        });
    }, [setBrowserTabs, setAgentBrowsingWorkspaces]);

    return <BackgroundAgentBrowsers currentWorkspaceId={null} width={1024} height={768} />;
}

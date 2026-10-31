// A simulator popped out of the agent chat (electron/simulator-window.ts):
// its own OS window, transparent around the device's rounded screen.

import { useEffect, useMemo } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { Loader2 } from 'lucide-react';
import { SimulatorWindow as SimulatorWindowView } from '@/components/herdr/RemoteSimulator';
import { useHostName } from '@/components/herdr/HostRouteLine';
import { herdrHosts } from '@/lib/herdr/hosts';
import { useHerdrHosts } from '@/lib/herdr/hooks';

export function SimulatorWindow() {
    const params = useParams();
    const [search] = useSearchParams();
    const hosts = useHerdrHosts();
    const hostName = useHostName();
    const hostId = params.host ?? '';
    const udid = params.udid ?? '';
    const host = hosts.hosts.find(h => h.id === hostId) ?? null;
    const store = useMemo(() => (hosts.ready && host ? herdrHosts.store(host.id) : null), [hosts.ready, host]);

    // Nothing but the device shows: the window itself is clear.
    useEffect(() => {
        const html = document.documentElement.style.background;
        const body = document.body.style.background;
        document.documentElement.style.background = 'transparent';
        document.body.style.background = 'transparent';
        return () => {
            document.documentElement.style.background = html;
            document.body.style.background = body;
        };
    }, []);

    if (!store) {
        return (
            <div className="flex h-screen items-center justify-center rounded-[28px] bg-black [-webkit-app-region:drag]">
                <Loader2 className="size-5 animate-spin text-white/60" />
            </div>
        );
    }
    return <SimulatorWindowView backend={store.backend} target={{ host: hostId, udid, name: search.get('name') ?? undefined }} hostName={hostName(host)} />;
}

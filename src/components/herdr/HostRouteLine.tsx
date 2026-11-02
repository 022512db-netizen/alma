import { Cloud, KeyRound, Loader2, Wifi, WifiOff } from 'lucide-react';
import { useI18n } from '@/hooks/useI18n';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { cn } from '@/lib/utils';
import type { HerdrHost } from '@/lib/herdr/hosts';
import type { AgentStatus } from '@/lib/herdr/models';

/** Status in greys only: the glyph's shape says which, the ink says how loudly. */
const STATUS_COLOR: Record<AgentStatus, string> = {
    blocked: 'var(--foreground)',
    working: 'var(--foreground)',
    done: 'color-mix(in srgb, var(--muted-foreground) 70%, transparent)',
    idle: 'color-mix(in srgb, var(--muted-foreground) 55%, transparent)',
    unknown: 'color-mix(in srgb, var(--muted-foreground) 55%, transparent)',
};

/**
 * A status as a 14px glyph, quiet unless it asks for something: nothing when
 * idle, a small dot when done, a ring only while working or waiting.
 */
export function StatusIcon({ status, className }: { status: AgentStatus; className?: string }) {
    const c = STATUS_COLOR[status];
    return (
        <svg aria-hidden viewBox="0 0 14 14" className={cn('size-3.5 shrink-0', className)} fill="none">
            {status === 'done' ? (
                <circle cx="7" cy="7" r="2.5" fill={c} />
            ) : status === 'working' || status === 'blocked' ? (
                <>
                    <circle cx="7" cy="7" r="5.5" stroke={c} strokeWidth="1.5" />
                    <path d={status === 'working' ? 'M7 4a3 3 0 0 1 0 6z' : 'M7 7V4a3 3 0 1 1-3 3z'} fill={c} />
                </>
            ) : null}
        </svg>
    );
}

/** The computer's name: its remembered label, or "This Mac" for this one. */
export function useHostName(): (host: HerdrHost | null) => string {
    const { t } = useI18n();
    const { isMac } = usePlatformContext();
    return host => (!host || !host.remote ? t(isMac ? 'herdr.host.thisMac' : 'herdr.host.thisComputer') : host.label);
}

type RouteLook = { icon: typeof Wifi; text: string; spin?: boolean; tone?: 'warn' | 'error' };

export function useRouteLook(): (host: HerdrHost) => RouteLook | null {
    const { t } = useI18n();
    return host => {
        if (!host.remote) return null;
        const s = host.status;
        if (!s || s.state === 'idle') return { icon: WifiOff, text: t('herdr.route.notConnected') };
        if (s.state === 'ready') return s.route === 'direct' ? { icon: Wifi, text: t('herdr.route.direct') } : { icon: Cloud, text: t('herdr.route.relay') };
        if (s.state === 'connecting')
            return { icon: Loader2, spin: true, tone: 'warn', text: s.route === 'relay' ? t('herdr.route.relayReconnecting') : t('herdr.route.connecting') };
        if (s.repair) return { icon: KeyRound, tone: 'error', text: t('herdr.route.pairAgain') };
        return { icon: WifiOff, tone: 'error', text: t('herdr.route.offline') };
    };
}

/** "Local network", "Via relay", "Reconnecting · via relay"… under a computer's name. */
export function HostRouteLine({ host, className }: { host: HerdrHost; className?: string }) {
    const look = useRouteLook()(host);
    if (!look) return null;
    const Icon = look.icon;
    return (
        <span
            className={cn(
                'flex min-w-0 items-center gap-1 text-[11px] leading-[14px] text-muted-foreground',
                look.tone === 'warn' && 'text-foreground',
                look.tone === 'error' && 'text-destructive/80',
                className
            )}
            title={host.status?.error}
        >
            <Icon className={cn('size-[11px] shrink-0', look.spin && 'animate-spin')} strokeWidth={2.2} />
            <span className="truncate text-left">{look.text}</span>
        </span>
    );
}

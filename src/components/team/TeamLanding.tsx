import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { parseInviteLink } from '@/lib/teamInvite';
import { teamApiClient } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';

/**
 * The Team page before this Alma belongs to a team: host one, or join one
 * with the link an organizer handed out. Both paths finish on this page —
 * nobody has to find the setting first.
 */
export function TeamLanding({
    defaultName,
    defaultEmail,
    defaultLink = '',
    onDone,
}: {
    defaultName: string;
    defaultEmail: string;
    /** An invite that arrived by deep link — filled in, so only the name is left to type. */
    defaultLink?: string;
    onDone: () => void;
}) {
    const { t } = useI18n();
    const [path, setPath] = useState<'host' | 'join'>('join');
    const [name, setName] = useState(defaultName);
    const [email, setEmail] = useState(defaultEmail);
    const [link, setLink] = useState(defaultLink);
    useEffect(() => {
        if (!defaultLink) return;
        setLink(defaultLink);
        setPath('join');
    }, [defaultLink]);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const run = async (fn: () => Promise<unknown>) => {
        setBusy(true);
        setError(null);
        try {
            await fn();
            onDone();
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    };
    const join = () => run(() => teamApiClient.joinWithLink(link.trim(), name.trim(), email.trim()));
    const host = () => run(() => teamApiClient.enableHost({ name: name.trim() || undefined, email: email.trim() }));
    const canJoin = parseInviteLink(link) !== null && !busy;

    return (
        <div className="flex h-full items-center justify-center px-8">
            <div className="w-full max-w-sm">
                <h1 className="text-base font-medium">{t('team.landing.title')}</h1>
                <p className="mt-1.5 text-sm text-muted-foreground">{t('team.landing.intro')}</p>

                <div className="mt-6 flex items-baseline gap-4 text-sm">
                    {(['join', 'host'] as const).map(p => (
                        <button
                            key={p}
                            type="button"
                            aria-pressed={path === p}
                            className={cn('transition-colors hover:text-foreground', path === p ? 'text-foreground' : 'text-muted-foreground')}
                            onClick={() => setPath(p)}
                        >
                            {p === 'join' ? t('team.landing.joinWithLink') : t('team.landing.hostTeam')}
                        </button>
                    ))}
                </div>

                <form
                    className="mt-3 space-y-2"
                    onSubmit={e => {
                        e.preventDefault();
                        if (path === 'join' ? canJoin : !busy) void (path === 'join' ? join() : host());
                    }}
                >
                    {path === 'join' && (
                        <Input
                            value={link}
                            onChange={e => setLink(e.target.value)}
                            placeholder="https://relay.alma.now/c/…#code"
                            autoFocus={!defaultLink}
                            spellCheck={false}
                        />
                    )}
                    <Input
                        value={name}
                        onChange={e => setName(e.target.value)}
                        placeholder={path === 'join' ? t('team.landing.yourName') : t('team.landing.yourNameOrganizer')}
                        autoFocus={path === 'join' && !!defaultLink}
                    />
                    <Input
                        type="email"
                        value={email}
                        onChange={e => setEmail(e.target.value)}
                        placeholder={t('team.landing.emailPlaceholder')}
                        autoComplete="email"
                        spellCheck={false}
                    />
                    <div className="flex items-center gap-3 pt-1">
                        <Button type="submit" size="sm" variant="outline" disabled={path === 'join' ? !canJoin : busy}>
                            {busy && <Loader2 size={14} className="animate-spin" />}
                            {path === 'join' ? t('team.common.join') : t('team.common.startHosting')}
                        </Button>
                        {error ? (
                            <span className="text-xs text-destructive">{error}</span>
                        ) : (
                            <span className="text-xs text-muted-foreground">
                                {path === 'join' ? t('team.landing.askOrganizer') : t('team.landing.inviteAfter')}
                            </span>
                        )}
                    </div>
                </form>
            </div>
        </div>
    );
}

import { useState } from 'react';
import { Check, Loader2, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { teamApiClient, type TeamInvite, type TeamMembers, type TeamStatus } from '@/services/teamApiClient';
import { PersonAvatar, PresenceDot } from './TeamAvatar';
import { SavePersonButton } from './SavePersonButton';

/**
 * 成员面板 — the right column: who is in this team, who is here now, and for
 * the organizer the one way to bring someone else in. The invite link only
 * ever goes through the relay: a LAN address would open for nobody outside
 * the room, so instead of falling back to it the panel says what is missing
 * and offers the one step that fixes it.
 */
export function TeamMembersPanel({ status, members, onClose }: { status: TeamStatus; members: TeamMembers | undefined; onClose: () => void }) {
    const isHost = status.mode === 'host';
    const rows = [
        {
            id: 'organizer',
            name: members?.organizer.name ?? (isHost ? status.host.name : (status.client.teamName ?? 'organizer')),
            avatar: members?.organizer.avatar ?? (isHost ? status.host.avatar : null),
            online: true,
            me: isHost,
            organizer: true,
        },
        ...(members?.members ?? [])
            .filter(m => m.status === 'active')
            .map(m => ({ id: m.id, name: m.name, avatar: m.avatar, online: m.online, me: !isHost && m.id === status.client.memberId, organizer: false })),
    ];
    const online = rows.filter(r => r.online).length;
    return (
        <aside aria-label="Members" className="flex w-64 shrink-0 flex-col border-l border-border/60">
            <div className="flex h-11 shrink-0 items-center gap-2 px-4 text-sm">
                <span className="font-medium">Members</span>
                <span className="text-muted-foreground">
                    {rows.length} · {online} online
                </span>
                <span className="flex-1" />
                <Button variant="ghost" size="icon-xs" aria-label="Hide members" onClick={onClose} className="text-muted-foreground">
                    <X size={14} />
                </Button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
                {rows.map(r => (
                    <div key={r.id} className="group flex h-9 items-center gap-2.5 rounded-md px-2 text-sm hover:bg-muted/40">
                        <PersonAvatar name={r.name} avatar={r.avatar} size={24} />
                        <span className="min-w-0 truncate text-left">{r.name}</span>
                        <PresenceDot online={r.online} />
                        <span className="truncate text-xs text-muted-foreground">
                            {r.organizer ? (r.me ? 'organizer · you' : 'organizer') : r.me ? 'you' : r.online ? '' : 'away'}
                        </span>
                        <span className="flex-1" />
                        {!r.me && <SavePersonButton memberId={r.id} name={r.name} />}
                    </div>
                ))}
                {!members && !isHost && (
                    <div className="flex items-center gap-1.5 px-2 py-2 text-xs text-muted-foreground">
                        <Loader2 size={11} className="animate-spin" />
                        loading
                    </div>
                )}
            </div>
            {isHost && <InviteBlock status={status} />}
        </aside>
    );
}

function InviteBlock({ status }: { status: TeamStatus }) {
    const [invite, setInvite] = useState<TeamInvite | null>(null);
    const [copied, setCopied] = useState(false);
    const [busy, setBusy] = useState<'invite' | 'relay' | 'sign-in' | null>(null);
    const [error, setError] = useState<string | null>(null);

    const run = async (kind: NonNullable<typeof busy>, fn: () => Promise<unknown>) => {
        if (busy) return;
        setBusy(kind);
        setError(null);
        try {
            await fn();
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(null);
        }
    };
    const createInvite = () =>
        run('invite', async () => {
            const inv = await teamApiClient.createInvite();
            setInvite(inv);
            setCopied(false);
            if (inv.link) {
                try {
                    await navigator.clipboard.writeText(inv.link);
                    setCopied(true);
                } catch {
                    /* clipboard unavailable — the link is shown instead */
                }
            }
        });
    const turnOnRelay = () =>
        run('relay', async () => {
            await teamApiClient.setRelay(true);
            setInvite(null);
        });
    const signIn = () =>
        run('sign-in', async () => {
            const { url } = await teamApiClient.beginRelaySignIn();
            if (window.systemFile?.openExternal) await window.systemFile.openExternal(url);
            else window.open(url, '_blank', 'noopener');
            setInvite(null);
        });

    // The status line already knows the relay state — say what is missing
    // before the person even asks for a link.
    const relay = status.host.relay;
    const blocker: { text: string; action?: { label: string; run: () => void; kind: NonNullable<typeof busy> } } | null = relay.url
        ? null
        : !relay.enabled
          ? {
                text: 'Invite links go through the Alma relay so they open from anywhere.',
                action: { label: 'Turn on the relay', run: turnOnRelay, kind: 'relay' },
            }
          : !relay.signedIn
            ? { text: 'Sign in once to publish this host through the relay.', action: { label: 'Sign in with Google', run: signIn, kind: 'sign-in' } }
            : relay.state === 'error'
              ? { text: relay.lastError ? `Relay: ${relay.lastError}` : 'The relay is not reachable right now.' }
              : { text: 'Connecting to the relay…' };

    return (
        <div className="shrink-0 border-t border-border/60 px-4 pb-4 pt-3 text-xs">
            {invite?.link ? (
                <div className="space-y-1">
                    <div className="flex items-center gap-1.5 text-foreground">
                        <Check size={12} />
                        {copied ? 'Invite link copied' : 'Invite link'}
                    </div>
                    <div className="truncate font-mono text-[11px] text-muted-foreground" title={invite.link}>
                        {invite.link}
                    </div>
                    <div className="text-muted-foreground">
                        {invite.viaRelay ? '' : 'Works on this network only · '}Single use · valid for 7 days ·{' '}
                        <button type="button" onClick={createInvite} className="transition-colors hover:text-foreground">
                            another
                        </button>
                    </div>
                </div>
            ) : blocker ? (
                <div className="space-y-1.5 text-muted-foreground">
                    <div>{blocker.text}</div>
                    {blocker.action ? (
                        <button
                            type="button"
                            disabled={busy !== null}
                            onClick={blocker.action.run}
                            className="inline-flex items-center gap-1.5 text-foreground transition-colors hover:text-foreground/70 disabled:opacity-60"
                        >
                            {busy === blocker.action.kind && <Loader2 size={11} className="animate-spin" />}
                            {blocker.action.label}
                        </button>
                    ) : (
                        <div className="flex items-center gap-1.5">
                            <Loader2 size={11} className="animate-spin" />
                            waiting
                        </div>
                    )}
                    {/* Two machines on one network need no relay at all. */}
                    {status.host.lanAddresses.length > 0 && (
                        <div>
                            Same network?{' '}
                            <button
                                type="button"
                                disabled={busy !== null}
                                onClick={createInvite}
                                className="inline-flex items-center gap-1.5 text-foreground transition-colors hover:text-foreground/70 disabled:opacity-60"
                            >
                                {busy === 'invite' && <Loader2 size={11} className="animate-spin" />}
                                Copy a local link
                            </button>
                        </div>
                    )}
                    {error && <div className="text-destructive">{error}</div>}
                </div>
            ) : (
                <div className="space-y-1">
                    <button
                        type="button"
                        disabled={busy !== null}
                        onClick={createInvite}
                        className="inline-flex items-center gap-1.5 text-foreground transition-colors hover:text-foreground/70 disabled:opacity-60"
                    >
                        {busy === 'invite' && <Loader2 size={11} className="animate-spin" />}
                        Copy an invite link
                    </button>
                    <div className="text-muted-foreground">Opens from anywhere through the relay.</div>
                    {error && <div className="text-destructive">{error}</div>}
                </div>
            )}
        </div>
    );
}

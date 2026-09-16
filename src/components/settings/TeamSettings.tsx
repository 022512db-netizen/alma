import { useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Users, Loader2, Copy, Check } from 'lucide-react';
import type { AppSettings } from '@/types';
import { teamApiClient, type TeamInvite, type TeamMemberInfo, type TeamStatus } from '@/services/teamApiClient';

interface TeamSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

/**
 * 团队主机 (team host) settings — docs/team-workspace-design.md P0.
 *
 * Two roles, one panel: host a team from this Alma, or join someone else's
 * with an invite code. Both states are read live from /api/team/status; the
 * settings row only stores the host's enabled/port/name.
 */
export function TeamSettings(_props: TeamSettingsProps) {
    const { data: status, mutate } = useSWR<TeamStatus>('team-status', () => teamApiClient.getStatus(), {
        revalidateOnFocus: false,
        refreshInterval: 5000,
        dedupingInterval: 2000,
    });
    const isHost = status?.mode === 'host';
    const isMember = status?.mode === 'member';
    const { data: memberList, mutate: mutateMembers } = useSWR(isHost ? 'team-members' : null, () => teamApiClient.getMembers(), {
        revalidateOnFocus: false,
        refreshInterval: 5000,
    });

    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const run = async (fn: () => Promise<unknown>) => {
        setBusy(true);
        setError(null);
        try {
            await fn();
            await mutate();
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    };

    // host form
    const [port, setPort] = useState<string>('');
    const [hostName, setHostName] = useState<string>('');
    const [invite, setInvite] = useState<TeamInvite | null>(null);
    const [inviteName, setInviteName] = useState('');
    const [copied, setCopied] = useState<string | null>(null);
    const [channelName, setChannelName] = useState('');

    // member form
    const [hostUrl, setHostUrl] = useState('');
    const [code, setCode] = useState('');
    const [myName, setMyName] = useState('');

    const copy = async (text: string) => {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(text);
            setTimeout(() => setCopied(c => (c === text ? null : c)), 1500);
        } catch {
            /* clipboard unavailable */
        }
    };

    const effectivePort = port || String(status?.host.port ?? 23111);
    const effectiveName = hostName || status?.host.name || '';

    return (
        <div className="space-y-6">
            <Card className="p-5">
                <div className="mb-1 flex items-center gap-2">
                    <Users size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Team</h3>
                </div>
                <p className="mb-4 text-sm text-muted-foreground">
                    Host channels that other Almas on your network can join, or join a teammate's. Only channel messages are shared — private chats never leave
                    the machine they were typed on.
                </p>

                {error && <div className="mb-3 text-xs text-destructive">{error}</div>}

                {/* ---------------------------------------------------------------- host */}
                {!isMember && (
                    <div className="space-y-4">
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <div className="text-left text-sm font-medium">Host a team from this Alma</div>
                                <p className="mt-1 text-left text-xs text-muted-foreground">
                                    {isHost
                                        ? `Listening on port ${status.host.port}${status.host.lanAddresses.length ? ` · ${status.host.lanAddresses.join(', ')}` : ''}`
                                        : 'Opens a listener on your LAN; members need an invite code.'}
                                </p>
                            </div>
                            {isHost ? (
                                <Button
                                    variant="outline"
                                    disabled={busy}
                                    className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    onClick={() => run(() => teamApiClient.disableHost())}
                                >
                                    Stop hosting
                                </Button>
                            ) : (
                                <Button
                                    disabled={busy}
                                    onClick={() =>
                                        run(() => teamApiClient.enableHost({ port: Number(effectivePort) || undefined, name: effectiveName || undefined }))
                                    }
                                >
                                    {busy && <Loader2 size={14} className="mr-1.5 animate-spin" />}
                                    Start hosting
                                </Button>
                            )}
                        </div>

                        {!isHost && (
                            <div className="grid grid-cols-2 gap-3">
                                <label className="space-y-1">
                                    <div className="text-xs text-muted-foreground">Your name</div>
                                    <Input value={effectiveName} onChange={e => setHostName(e.target.value)} placeholder="shown as the organizer" />
                                </label>
                                <label className="space-y-1">
                                    <div className="text-xs text-muted-foreground">Port</div>
                                    <Input value={effectivePort} onChange={e => setPort(e.target.value.replace(/\D/g, ''))} inputMode="numeric" />
                                </label>
                            </div>
                        )}

                        {isHost && (
                            <>
                                <div className="space-y-2 rounded-md border border-border p-3">
                                    <div className="text-left text-sm font-medium">Invite</div>
                                    <div className="flex gap-2">
                                        <Input value={inviteName} onChange={e => setInviteName(e.target.value)} placeholder="name for the invitee (optional)" />
                                        <Button
                                            variant="outline"
                                            disabled={busy}
                                            onClick={() =>
                                                run(async () => {
                                                    setInvite(await teamApiClient.createInvite(inviteName.trim() || undefined));
                                                    setInviteName('');
                                                })
                                            }
                                        >
                                            New code
                                        </Button>
                                    </div>
                                    {invite && (
                                        <div className="space-y-1 text-xs">
                                            <div className="flex items-center gap-2">
                                                <span className="text-muted-foreground">code</span>
                                                <code className="font-mono text-sm">{invite.code}</code>
                                                <Button size="icon-xs" variant="ghost" onClick={() => copy(invite.code)} aria-label="Copy code">
                                                    {copied === invite.code ? <Check size={12} /> : <Copy size={12} />}
                                                </Button>
                                            </div>
                                            {invite.hostUrls.map(u => (
                                                <div key={u} className="flex items-center gap-2">
                                                    <span className="text-muted-foreground">host</span>
                                                    <code className="font-mono">{u}</code>
                                                    <Button size="icon-xs" variant="ghost" onClick={() => copy(u)} aria-label="Copy host URL">
                                                        {copied === u ? <Check size={12} /> : <Copy size={12} />}
                                                    </Button>
                                                </div>
                                            ))}
                                            <div className="text-muted-foreground">Single use · expires {new Date(invite.expiresAt).toLocaleString()}</div>
                                        </div>
                                    )}
                                </div>

                                <div className="space-y-2 rounded-md border border-border p-3">
                                    <div className="text-left text-sm font-medium">Members</div>
                                    <div className="text-xs text-muted-foreground">{memberList?.organizer.name ?? status.host.name} · organizer (you)</div>
                                    {(memberList?.members ?? []).map((m: TeamMemberInfo) => (
                                        <div key={m.id} className="group flex items-center gap-2 text-xs">
                                            <span className={m.status === 'revoked' ? 'text-muted-foreground line-through' : ''}>{m.name}</span>
                                            <span className="text-muted-foreground">
                                                {m.status === 'revoked' ? 'revoked' : m.online ? 'online' : 'offline'}
                                            </span>
                                            {m.status === 'active' && (
                                                <button
                                                    type="button"
                                                    disabled={busy}
                                                    className="text-destructive opacity-0 transition-opacity group-hover:opacity-100"
                                                    onClick={() =>
                                                        run(async () => {
                                                            await teamApiClient.revokeMember(m.id);
                                                            await mutateMembers();
                                                        })
                                                    }
                                                >
                                                    revoke
                                                </button>
                                            )}
                                        </div>
                                    ))}
                                    {memberList && memberList.members.length === 0 && (
                                        <div className="text-xs text-muted-foreground">No one has joined yet.</div>
                                    )}
                                </div>

                                <div className="space-y-2 rounded-md border border-border p-3">
                                    <div className="text-left text-sm font-medium">Channels</div>
                                    <div className="text-xs text-muted-foreground">
                                        {status.host.channels} channel{status.host.channels === 1 ? '' : 's'}
                                    </div>
                                    <div className="flex gap-2">
                                        <Input value={channelName} onChange={e => setChannelName(e.target.value)} placeholder="new channel name" />
                                        <Button
                                            variant="outline"
                                            disabled={busy || !channelName.trim()}
                                            onClick={() =>
                                                run(async () => {
                                                    await teamApiClient.createChannel(channelName.trim());
                                                    setChannelName('');
                                                })
                                            }
                                        >
                                            Create
                                        </Button>
                                    </div>
                                </div>
                            </>
                        )}
                    </div>
                )}

                {/* ---------------------------------------------------------------- member */}
                {!isHost && (
                    <div className={isMember ? 'space-y-4' : 'mt-6 space-y-4 border-t border-border pt-4'}>
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <div className="text-left text-sm font-medium">
                                    {isMember ? `Member of ${status.client.teamName || 'a team'}` : 'Join a team'}
                                </div>
                                <p className="mt-1 text-left text-xs text-muted-foreground">
                                    {isMember
                                        ? `${status.client.hostUrl} · ${status.client.state}${status.client.lastError ? ` · ${status.client.lastError}` : ''}`
                                        : 'Paste the host URL and the invite code the organizer gave you.'}
                                </p>
                            </div>
                            {isMember && (
                                <Button
                                    variant="outline"
                                    disabled={busy}
                                    className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    onClick={() => run(() => teamApiClient.leave())}
                                >
                                    Leave
                                </Button>
                            )}
                        </div>
                        {!isMember && (
                            <div className="space-y-2">
                                <Input value={hostUrl} onChange={e => setHostUrl(e.target.value)} placeholder="http://192.168.1.10:23111" />
                                <div className="grid grid-cols-2 gap-2">
                                    <Input value={code} onChange={e => setCode(e.target.value)} placeholder="invite code" />
                                    <Input value={myName} onChange={e => setMyName(e.target.value)} placeholder="your name" />
                                </div>
                                <Button
                                    disabled={busy || !hostUrl.trim() || !code.trim()}
                                    onClick={() => run(() => teamApiClient.join(hostUrl.trim(), code.trim(), myName.trim()))}
                                >
                                    {busy && <Loader2 size={14} className="mr-1.5 animate-spin" />}
                                    Join
                                </Button>
                            </div>
                        )}
                    </div>
                )}
            </Card>
        </div>
    );
}

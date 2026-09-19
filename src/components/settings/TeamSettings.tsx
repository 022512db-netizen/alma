import { useEffect, useState, type ReactNode } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Users, Loader2, Copy, Check, ChevronDown, ChevronRight } from 'lucide-react';
import type { AppSettings } from '@/types';
import {
    teamApiClient,
    type TeamAlmaMode,
    type TeamChannel,
    type TeamInvite,
    type TeamMemberInfo,
    type TeamPolicy,
    type TeamStatus,
} from '@/services/teamApiClient';
import { PersonAvatar, PresenceDot } from '@/components/team/TeamAvatar';
import { SavePersonButton } from '@/components/team/SavePersonButton';
import { cn } from '@/lib/utils';

interface TeamSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

/**
 * 团队主机 (team host) settings — docs/team-workspace-design.md P0.
 *
 * Two roles, one panel: host a team from this Alma, or join someone else's
 * with an invite link. Both states are read live from /api/team/status; the
 * settings row only stores the host's enabled/port/name. Day-to-day use
 * happens on the Team page — this is where the organizer manages the team.
 */
export function TeamSettings(_props: TeamSettingsProps) {
    const { data: status, mutate } = useSWR<TeamStatus>('team-status', () => teamApiClient.getStatus(), {
        revalidateOnFocus: false,
        refreshInterval: 5000,
        dedupingInterval: 2000,
    });
    const isHost = status?.mode === 'host';
    const isMember = status?.mode === 'member';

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
    const [hostEmail, setHostEmail] = useState<string | null>(null);

    // member form — one pasted invite link
    const [link, setLink] = useState('');
    const [myName, setMyName] = useState('');
    const [myEmail, setMyEmail] = useState('');
    const pastedLink = /^https?:\/\/\S+#\S+$/.test(link.trim());

    const signInForRelay = () =>
        run(async () => {
            const { url } = await teamApiClient.beginRelaySignIn();
            if (window.systemFile?.openExternal) void window.systemFile.openExternal(url);
            else window.open(url, '_blank');
        });

    const effectivePort = port || String(status?.host.port ?? 23111);
    const effectiveName = hostName || status?.host.name || '';
    const effectiveEmail = hostEmail ?? status?.host.email ?? '';

    if (!status) return null;

    return (
        <div className="space-y-6">
            <Card className="p-5">
                <div className="mb-1 flex items-center gap-2">
                    <Users size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Team</h3>
                </div>
                <p className="mb-5 text-sm text-muted-foreground">
                    Host channels that other Almas can join, or join a teammate's. Only what is posted in a channel is shared — private chats never leave the
                    machine they were typed on.
                </p>

                {error && <div className="mb-3 text-xs text-destructive">{error}</div>}

                {/* ---------------------------------------------------------------- host */}
                {!isMember && (
                    <Section
                        title={isHost ? `Hosting as ${status.host.name}` : 'Host a team'}
                        hint={
                            isHost
                                ? `Port ${status.host.port}${status.host.lanAddresses.length ? ` · LAN ${status.host.lanAddresses.join(', ')}` : ''}`
                                : 'Members join with an invite link — through the Alma relay from anywhere, or over your LAN.'
                        }
                        action={
                            isHost ? (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={busy}
                                    className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    onClick={() => run(() => teamApiClient.disableHost())}
                                >
                                    Stop hosting
                                </Button>
                            ) : (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={busy}
                                    onClick={() =>
                                        run(() =>
                                            teamApiClient.enableHost({
                                                port: Number(effectivePort) || undefined,
                                                name: effectiveName || undefined,
                                                email: effectiveEmail,
                                            })
                                        )
                                    }
                                >
                                    {busy && <Loader2 size={14} className="animate-spin" />}
                                    Start hosting
                                </Button>
                            )
                        }
                    >
                        {!isHost && (
                            <div className="grid grid-cols-[1fr_1fr_7rem] gap-3">
                                <Field label="Your name">
                                    <Input value={effectiveName} onChange={e => setHostName(e.target.value)} placeholder="shown as the organizer" />
                                </Field>
                                <Field label="Email, for your Gravatar">
                                    <Input
                                        type="email"
                                        value={effectiveEmail}
                                        onChange={e => setHostEmail(e.target.value)}
                                        placeholder="stays on this machine"
                                        spellCheck={false}
                                    />
                                </Field>
                                <Field label="Port">
                                    <Input value={effectivePort} onChange={e => setPort(e.target.value.replace(/\D/g, ''))} inputMode="numeric" />
                                </Field>
                            </div>
                        )}
                    </Section>
                )}

                {(isHost || isMember) && <ProfileSection status={status} busy={busy} run={run} />}

                {isHost && (
                    <>
                        <RelaySection
                            relay={status.host.relay}
                            busy={busy}
                            onSignIn={signInForRelay}
                            onToggle={enabled => run(() => teamApiClient.setRelay(enabled))}
                        />
                        <InviteSection busy={busy} run={run} />
                        <MembersSection status={status} busy={busy} run={run} organizer />
                        <PolicySection onError={setError} />
                        <ChannelsSection busy={busy} run={run} />
                    </>
                )}

                {/* ---------------------------------------------------------------- member */}
                {!isHost && (
                    <Section
                        title={isMember ? `Member of ${status.client.teamName || 'a team'}` : 'Join a team'}
                        hint={
                            isMember
                                ? `${status.client.name ? `as ${status.client.name} · ` : ''}${status.client.hostUrl} · ${
                                      status.client.state === 'connecting' && status.client.lastError ? 'reconnecting' : status.client.state
                                  }${status.client.lastError ? ` · ${status.client.lastError}` : ''}`
                                : 'Paste the invite link the organizer gave you.'
                        }
                        action={
                            isMember ? (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={busy}
                                    className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    onClick={() => run(() => teamApiClient.leave())}
                                >
                                    Leave
                                </Button>
                            ) : (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={busy || !pastedLink}
                                    onClick={() => run(() => teamApiClient.joinWithLink(link.trim(), myName.trim(), myEmail.trim()))}
                                >
                                    {busy && <Loader2 size={14} className="animate-spin" />}
                                    Join
                                </Button>
                            )
                        }
                    >
                        {!isMember && (
                            <div className="grid grid-cols-[1fr_12rem] gap-3">
                                <Field label="Invite link">
                                    <Input
                                        value={link}
                                        onChange={e => setLink(e.target.value)}
                                        placeholder="https://relay.alma.now/c/…#code"
                                        spellCheck={false}
                                    />
                                </Field>
                                <Field label="Your name">
                                    <Input value={myName} onChange={e => setMyName(e.target.value)} placeholder="how the team sees you" />
                                </Field>
                                <Field label="Email, for your Gravatar" className="col-span-2">
                                    <Input
                                        type="email"
                                        value={myEmail}
                                        onChange={e => setMyEmail(e.target.value)}
                                        placeholder="stays on this machine — the team only sees the picture"
                                        spellCheck={false}
                                    />
                                </Field>
                            </div>
                        )}
                    </Section>
                )}
                {isMember && <MembersSection status={status} busy={busy} run={run} organizer={false} />}
            </Card>
        </div>
    );
}

/** How I appear to the team: name and Gravatar. The email is hashed here and never sent. */
function ProfileSection({ status, busy, run }: { status: TeamStatus; busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const me = status.me;
    const [name, setName] = useState<string | null>(null);
    const [email, setEmail] = useState<string | null>(null);
    const curName = name ?? me?.name ?? '';
    const curEmail = email ?? me?.email ?? '';
    const dirty = (name !== null && name.trim() !== (me?.name ?? '')) || (email !== null && email.trim() !== (me?.email ?? ''));
    if (!me) return null;
    return (
        <Section
            title="You"
            hint="Your name and Gravatar, as the team sees them."
            action={
                <Button
                    variant="outline"
                    size="sm"
                    disabled={busy || !dirty || !curName.trim()}
                    onClick={() =>
                        run(async () => {
                            await teamApiClient.updateMe({ name: curName.trim(), email: curEmail.trim() });
                            setName(null);
                            setEmail(null);
                        })
                    }
                >
                    Save
                </Button>
            }
        >
            <div className="flex items-start gap-3">
                <PersonAvatar name={curName || '?'} avatar={me.avatar} size={36} className="mt-5" />
                <div className="grid flex-1 grid-cols-2 gap-3">
                    <Field label="Name">
                        <Input value={curName} onChange={e => setName(e.target.value)} />
                    </Field>
                    <Field label="Email, for your Gravatar">
                        <Input type="email" value={curEmail} onChange={e => setEmail(e.target.value)} placeholder="stays on this machine" spellCheck={false} />
                    </Field>
                </div>
            </div>
        </Section>
    );
}

// ---------------------------------------------------------------- layout bits

/** One flat section: title + hint on the left, at most one action on the right, body below. */
function Section({ title, hint, action, children }: { title: ReactNode; hint?: ReactNode; action?: ReactNode; children?: ReactNode }) {
    return (
        <div className="border-t border-border/60 py-4 first:border-t-0 first:pt-0 last:pb-0">
            <div className="flex items-start justify-between gap-4">
                <div className="min-w-0">
                    <div className="text-left text-sm font-medium">{title}</div>
                    {hint && <div className="mt-0.5 truncate text-left text-xs text-muted-foreground">{hint}</div>}
                </div>
                {action && <div className="shrink-0">{action}</div>}
            </div>
            {children && <div className="mt-3">{children}</div>}
        </div>
    );
}

function Field({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
    return (
        <label className={cn('block space-y-1', className)}>
            <div className="text-left text-xs text-muted-foreground">{label}</div>
            {children}
        </label>
    );
}

function useCopy() {
    const [copied, setCopied] = useState<string | null>(null);
    const copy = async (text: string) => {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(text);
            setTimeout(() => setCopied(c => (c === text ? null : c)), 1500);
        } catch {
            /* clipboard unavailable */
        }
    };
    return { copied, copy };
}

/** A read-only value with its copy button right after it. */
function CopyLine({ value, copied, onCopy, label, className }: { value: string; copied: boolean; onCopy: () => void; label: string; className?: string }) {
    return (
        <div className={cn('flex min-w-0 items-center gap-1.5', className)}>
            <code className="min-w-0 truncate font-mono text-xs" title={value}>
                {value}
            </code>
            <Button size="icon-xs" variant="ghost" onClick={onCopy} aria-label={label} className="shrink-0 text-muted-foreground">
                {copied ? <Check size={12} /> : <Copy size={12} />}
            </Button>
        </div>
    );
}

// ---------------------------------------------------------------- sections

/**
 * Whether people outside the LAN can reach this host. Same community sign-in
 * as Remote Access; the tunnel is separate and only ever fronts the team
 * listener.
 */
function RelaySection({
    relay,
    busy,
    onSignIn,
    onToggle,
}: {
    relay: TeamStatus['host']['relay'];
    busy: boolean;
    onSignIn: () => void;
    onToggle: (enabled: boolean) => void;
}) {
    const { copied, copy } = useCopy();
    const hint = !relay.enabled
        ? 'Off — only people on your LAN can join.'
        : !relay.signedIn
          ? 'Sign in once so people outside your LAN can join. No port forwarding needed.'
          : relay.state === 'error'
            ? `Relay error${relay.lastError ? ` · ${relay.lastError}` : ''}`
            : relay.url
              ? (relay.accountEmail ?? 'connected')
              : 'Connecting to the relay…';
    return (
        <Section
            title="Reach from anywhere"
            hint={hint}
            action={<Switch checked={relay.enabled} disabled={busy} onCheckedChange={onToggle} aria-label="Reach from anywhere" />}
        >
            {relay.enabled && !relay.signedIn && (
                <Button variant="outline" size="sm" disabled={busy} onClick={onSignIn}>
                    Sign in with Google
                </Button>
            )}
            {relay.enabled && relay.signedIn && relay.url && (
                <CopyLine value={relay.url} copied={copied === relay.url} onCopy={() => void copy(relay.url!)} label="Copy relay URL" />
            )}
        </Section>
    );
}

/** One link to hand out. The code and raw host addresses stay behind a disclosure for the LAN-only case. */
function InviteSection({ busy, run }: { busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const [invite, setInvite] = useState<TeamInvite | null>(null);
    const [inviteName, setInviteName] = useState('');
    const [details, setDetails] = useState(false);
    const { copied, copy } = useCopy();
    const expires = invite ? new Date(invite.expiresAt).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) : '';
    return (
        <Section title="Invite" hint="Each link admits one person and expires after a week.">
            <form
                className="flex gap-2"
                onSubmit={e => {
                    e.preventDefault();
                    void run(async () => {
                        setInvite(await teamApiClient.createInvite(inviteName.trim() || undefined));
                        setInviteName('');
                        setDetails(false);
                    });
                }}
            >
                <Input value={inviteName} onChange={e => setInviteName(e.target.value)} placeholder="who it is for (optional)" className="max-w-xs" />
                <Button type="submit" variant="outline" size="sm" disabled={busy} className="h-9">
                    New invite
                </Button>
            </form>
            {invite && (
                <div className="mt-3 space-y-1.5">
                    {invite.link && (
                        <CopyLine value={invite.link} copied={copied === invite.link} onCopy={() => void copy(invite.link!)} label="Copy invite link" />
                    )}
                    {!invite.viaRelay && (
                        <div className="text-xs text-muted-foreground">
                            {invite.link ? 'This link only works on your network. ' : 'No address to reach this machine at. '}
                            {invite.reason === 'relay_off'
                                ? 'For one that opens from anywhere, turn on Reach from anywhere above.'
                                : invite.reason === 'sign_in'
                                  ? 'For one that opens from anywhere, sign in above.'
                                  : invite.reason === 'error'
                                    ? `The relay is not up${invite.relayError ? ` — ${invite.relayError}` : ''}.`
                                    : 'Connecting to the relay — make another in a moment for one that opens from anywhere.'}
                        </div>
                    )}
                    <div className="flex items-center gap-1 text-xs text-muted-foreground">
                        <span>Single use · expires {expires}</span>
                        <span>·</span>
                        <button
                            type="button"
                            onClick={() => setDetails(d => !d)}
                            className="inline-flex items-center gap-0.5 transition-colors hover:text-foreground"
                        >
                            code and addresses
                            {details ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                        </button>
                    </div>
                    {details && (
                        <div className="space-y-1 pt-1">
                            <div className="grid grid-cols-[4rem_1fr] items-center gap-x-2 text-xs">
                                <span className="text-muted-foreground">code</span>
                                <CopyLine value={invite.code} copied={copied === invite.code} onCopy={() => void copy(invite.code)} label="Copy code" />
                                {invite.hostUrls.map((u, i) => (
                                    <span key={u} className="contents">
                                        <span className="text-muted-foreground">{i === 0 ? 'address' : ''}</span>
                                        <CopyLine value={u} copied={copied === u} onCopy={() => void copy(u)} label="Copy host address" />
                                    </span>
                                ))}
                            </div>
                        </div>
                    )}
                </div>
            )}
        </Section>
    );
}

function MembersSection({
    status,
    busy,
    run,
    organizer,
}: {
    status: TeamStatus;
    busy: boolean;
    run: (fn: () => Promise<unknown>) => Promise<void>;
    /** The organizer can revoke; a member only sees who is here. */
    organizer: boolean;
}) {
    const { data, mutate } = useSWR('team-members', () => teamApiClient.getMembers(), { revalidateOnFocus: false, refreshInterval: 5000 });
    const members = (data?.members ?? []) as TeamMemberInfo[];
    const active = members.filter(m => m.status === 'active');
    const online = active.filter(m => m.online).length;
    return (
        <Section
            title="Members"
            hint={active.length === 0 ? 'No one has joined yet.' : `${active.length} member${active.length === 1 ? '' : 's'} · ${online} online`}
        >
            <div className="space-y-0.5">
                <MemberRow
                    name={data?.organizer.name ?? (organizer ? status.host.name : status.client.teamName || 'organizer')}
                    avatar={data?.organizer.avatar ?? (organizer ? status.host.avatar : null)}
                    online
                    note={organizer ? 'organizer · you' : 'organizer'}
                    action={!organizer && data ? <SavePersonButton memberId={data.organizer.id} name={data.organizer.name} /> : null}
                />
                {members.map(m => (
                    <MemberRow
                        key={m.id}
                        name={m.name}
                        avatar={m.avatar}
                        online={m.online}
                        revoked={m.status === 'revoked'}
                        note={m.status === 'revoked' ? 'revoked' : !organizer && m.id === status.client.memberId ? 'you' : m.online ? 'online' : 'away'}
                        action={
                            <>
                                {!(!organizer && m.id === status.client.memberId) && <SavePersonButton memberId={m.id} name={m.name} />}
                                {organizer && m.status === 'active' ? (
                                    <button
                                        type="button"
                                        disabled={busy}
                                        className="text-xs text-destructive opacity-0 transition-opacity hover:underline focus-visible:opacity-100 group-hover:opacity-100"
                                        onClick={() =>
                                            run(async () => {
                                                await teamApiClient.revokeMember(m.id);
                                                await mutate();
                                            })
                                        }
                                    >
                                        revoke
                                    </button>
                                ) : null}
                            </>
                        }
                    />
                ))}
            </div>
        </Section>
    );
}

function MemberRow({
    name,
    avatar,
    online,
    revoked,
    note,
    action,
}: {
    name: string;
    avatar: string | null;
    online: boolean;
    revoked?: boolean;
    note: string;
    action?: ReactNode;
}) {
    return (
        <div className="group -mx-2 flex items-center gap-2.5 rounded-md px-2 py-1.5 text-sm hover:bg-muted/40">
            <PersonAvatar name={name} avatar={avatar} size={22} className={cn(revoked && 'opacity-40')} />
            <span className={cn('min-w-0 truncate text-left', revoked && 'text-muted-foreground line-through')}>{name}</span>
            <PresenceDot online={online && !revoked} />
            <span className="text-xs text-muted-foreground">{note}</span>
            <span className="flex-1" />
            <span className="flex items-center gap-2">{action}</span>
        </div>
    );
}

const MODES: Array<{ mode: TeamAlmaMode; label: string; help: string }> = [
    { mode: 'silent', label: 'Silent', help: 'Never answers members, not even @alma. You can still ask it from here.' },
    { mode: 'on_mention', label: 'On mention', help: 'Answers a post that says @alma, or one the member asked it to answer.' },
    { mode: 'topics', label: 'Topics', help: 'As on mention, and any post that names one of the topics below.' },
];

/**
 * 团队 Alma 参与策略 — the organizer decides when the shared model speaks and
 * how much of it members may use. Members see the result live in their composer.
 */
function PolicySection({ onError }: { onError: (msg: string | null) => void }) {
    const { data: policy, mutate } = useSWR<TeamPolicy>('team-policy', () => teamApiClient.getPolicy(), { revalidateOnFocus: false });
    const [topicsText, setTopicsText] = useState('');
    const [perMember, setPerMember] = useState('');
    const [perChannel, setPerChannel] = useState('');
    useEffect(() => {
        if (!policy) return;
        setTopicsText(policy.topics.join('\n'));
        setPerMember(policy.rate.perMember === null ? '' : String(policy.rate.perMember));
        setPerChannel(policy.rate.perChannel === null ? '' : String(policy.rate.perChannel));
    }, [policy]);

    const save = async (patch: Partial<Pick<TeamPolicy, 'mode' | 'topics' | 'rate'>>) => {
        onError(null);
        try {
            const next = await teamApiClient.setPolicy(patch);
            await mutate(next, { revalidate: false });
        } catch (err) {
            onError(err instanceof Error ? err.message : String(err));
        }
    };
    const rateOf = (v: string) => (v.trim() === '' ? null : Number(v));
    const topicsOf = (v: string) =>
        v
            .split('\n')
            .map(t => t.trim())
            .filter(Boolean);

    if (!policy) return null;
    return (
        <Section title="Team Alma" hint="When the team's Alma answers members. You are never limited on your own machine.">
            <RadioGroup value={policy.mode} onValueChange={v => void save({ mode: v as TeamAlmaMode })} className="gap-2">
                {MODES.map(m => (
                    <label key={m.mode} className="flex cursor-pointer items-start gap-2.5">
                        <RadioGroupItem value={m.mode} className="mt-0.5" />
                        <span className="min-w-0">
                            <span className={cn('block text-left text-sm', policy.mode === m.mode ? 'text-foreground' : 'text-foreground/80')}>{m.label}</span>
                            <span className="block text-left text-xs text-muted-foreground">{m.help}</span>
                        </span>
                    </label>
                ))}
            </RadioGroup>
            <div className="mt-4 space-y-3">
                <Field label="Topics — one per line; members get them as @ suggestions">
                    <textarea
                        value={topicsText}
                        onChange={e => setTopicsText(e.target.value)}
                        onBlur={() => {
                            const next = topicsOf(topicsText);
                            if (next.join('\n') !== policy.topics.join('\n')) void save({ topics: next });
                        }}
                        rows={2}
                        spellCheck={false}
                        placeholder={'onboarding\nalma://project/…'}
                        className="block w-full resize-y rounded-md border border-input bg-transparent px-3 py-2 text-sm outline-none placeholder:text-muted-foreground/60 dark:bg-input/30"
                    />
                </Field>
                <div className="space-y-1">
                    <div className="text-left text-xs text-muted-foreground">Answers per hour — blank means unlimited</div>
                    <div className="flex items-center gap-2 text-sm">
                        <Input
                            value={perMember}
                            inputMode="numeric"
                            placeholder="∞"
                            aria-label="Answers per member per hour"
                            className="w-20"
                            onChange={e => setPerMember(e.target.value.replace(/\D/g, ''))}
                            onBlur={() => rateOf(perMember) !== policy.rate.perMember && save({ rate: { ...policy.rate, perMember: rateOf(perMember) } })}
                        />
                        <span className="text-muted-foreground">per member</span>
                        <Input
                            value={perChannel}
                            inputMode="numeric"
                            placeholder="∞"
                            aria-label="Answers per channel per hour"
                            className="ml-3 w-20"
                            onChange={e => setPerChannel(e.target.value.replace(/\D/g, ''))}
                            onBlur={() => rateOf(perChannel) !== policy.rate.perChannel && save({ rate: { ...policy.rate, perChannel: rateOf(perChannel) } })}
                        />
                        <span className="text-muted-foreground">per channel</span>
                    </div>
                </div>
            </div>
        </Section>
    );
}

function ChannelsSection({ busy, run }: { busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const { data: channels, mutate } = useSWR<TeamChannel[]>('team-channels', () => teamApiClient.getChannels(), { revalidateOnFocus: false });
    const [name, setName] = useState('');
    return (
        <Section title="Channels" hint="Every member sees every channel.">
            <div className="space-y-0.5">
                {(channels ?? []).map(c => (
                    <div key={c.threadId} className="-mx-2 flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                        <span className="min-w-0 truncate text-left">#{c.name}</span>
                        <span className="text-xs text-muted-foreground">
                            {c.messageCount} post{c.messageCount === 1 ? '' : 's'}
                        </span>
                    </div>
                ))}
            </div>
            <form
                className="mt-2 flex gap-2"
                onSubmit={e => {
                    e.preventDefault();
                    if (!name.trim()) return;
                    void run(async () => {
                        await teamApiClient.createChannel(name.trim());
                        setName('');
                        await mutate();
                    });
                }}
            >
                <Input value={name} onChange={e => setName(e.target.value)} placeholder="new channel" className="max-w-xs" spellCheck={false} />
                <Button type="submit" variant="outline" size="sm" disabled={busy || !name.trim()} className="h-9">
                    Create
                </Button>
            </form>
        </Section>
    );
}

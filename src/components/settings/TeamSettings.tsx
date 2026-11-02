import { useEffect, useState, type ReactNode } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Users, Loader2, Copy, Check, ChevronDown, ChevronRight } from 'lucide-react';
import type { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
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
import { AgentModelSelector } from '@/components/settings/AgentModelSelector';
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
export function TeamSettings({ settings, onUpdate }: TeamSettingsProps) {
    const { t } = useI18n();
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
                    <h3 className="text-lg font-medium">{t('team.settings.title')}</h3>
                </div>
                <p className="mb-5 text-sm text-muted-foreground">{t('team.settings.intro')}</p>

                {error && <div className="mb-3 text-xs text-destructive">{error}</div>}

                {/* ---------------------------------------------------------------- host */}
                {!isMember && (
                    <Section
                        title={isHost ? t('team.settings.hostingAs', { name: status.host.name }) : t('team.landing.hostTeam')}
                        hint={
                            isHost
                                ? `${t('team.settings.portValue', { port: status.host.port })}${status.host.lanAddresses.length ? ` · ${t('team.settings.lanValue', { addresses: status.host.lanAddresses.join(', ') })}` : ''}`
                                : t('team.settings.hostHint')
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
                                    {t('team.settings.stopHosting')}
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
                                    {t('team.common.startHosting')}
                                </Button>
                            )
                        }
                    >
                        {!isHost && (
                            <div className="grid grid-cols-[1fr_1fr_7rem] gap-3">
                                <Field label={t('team.landing.yourName')}>
                                    <Input
                                        value={effectiveName}
                                        onChange={e => setHostName(e.target.value)}
                                        placeholder={t('team.settings.shownAsOrganizer')}
                                    />
                                </Field>
                                <Field label={t('team.settings.emailLabel')}>
                                    <Input
                                        type="email"
                                        value={effectiveEmail}
                                        onChange={e => setHostEmail(e.target.value)}
                                        placeholder={t('team.settings.staysOnMachine')}
                                        spellCheck={false}
                                    />
                                </Field>
                                <Field label={t('team.settings.port')}>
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
                        title={
                            isMember ? t('team.settings.memberOf', { team: status.client.teamName || t('team.settings.aTeam') }) : t('team.settings.joinTeam')
                        }
                        hint={
                            isMember
                                ? `${status.client.name ? `${t('team.settings.asName', { name: status.client.name })} · ` : ''}${status.client.hostUrl} · ${
                                      status.client.state === 'connecting' && status.client.lastError
                                          ? t('team.settings.clientState.reconnecting')
                                          : t(`team.settings.clientState.${status.client.state}`)
                                  }${status.client.lastError ? ` · ${status.client.lastError}` : ''}`
                                : t('team.settings.joinHint')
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
                                    {t('team.settings.leave')}
                                </Button>
                            ) : (
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={busy || !pastedLink}
                                    onClick={() => run(() => teamApiClient.joinWithLink(link.trim(), myName.trim(), myEmail.trim()))}
                                >
                                    {busy && <Loader2 size={14} className="animate-spin" />}
                                    {t('team.common.join')}
                                </Button>
                            )
                        }
                    >
                        {!isMember && (
                            <div className="grid grid-cols-[1fr_12rem] gap-3">
                                <Field label={t('team.invite.link')}>
                                    <Input
                                        value={link}
                                        onChange={e => setLink(e.target.value)}
                                        placeholder="https://relay.alma.now/c/…#code"
                                        spellCheck={false}
                                    />
                                </Field>
                                <Field label={t('team.landing.yourName')}>
                                    <Input value={myName} onChange={e => setMyName(e.target.value)} placeholder={t('team.settings.howTeamSeesYou')} />
                                </Field>
                                <Field label={t('team.settings.emailLabel')} className="col-span-2">
                                    <Input
                                        type="email"
                                        value={myEmail}
                                        onChange={e => setMyEmail(e.target.value)}
                                        placeholder={t('team.settings.staysOnMachineLong')}
                                        spellCheck={false}
                                    />
                                </Field>
                            </div>
                        )}
                    </Section>
                )}
                {isMember && <MembersSection status={status} busy={busy} run={run} organizer={false} />}

                <DefaultModelSection settings={settings} onUpdate={onUpdate} />
            </Card>
        </div>
    );
}

/** How I appear to the team: name and Gravatar. The email is hashed here and never sent. */
function ProfileSection({ status, busy, run }: { status: TeamStatus; busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const { t } = useI18n();
    const me = status.me;
    const [name, setName] = useState<string | null>(null);
    const [email, setEmail] = useState<string | null>(null);
    const curName = name ?? me?.name ?? '';
    const curEmail = email ?? me?.email ?? '';
    const dirty = (name !== null && name.trim() !== (me?.name ?? '')) || (email !== null && email.trim() !== (me?.email ?? ''));
    if (!me) return null;
    return (
        <Section
            title={t('team.settings.profileTitle')}
            hint={t('team.settings.profileHint')}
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
                    {t('common.save')}
                </Button>
            }
        >
            <div className="flex items-start gap-3">
                <PersonAvatar name={curName || '?'} avatar={me.avatar} size={36} className="mt-5" />
                <div className="grid flex-1 grid-cols-2 gap-3">
                    <Field label={t('team.settings.name')}>
                        <Input value={curName} onChange={e => setName(e.target.value)} />
                    </Field>
                    <Field label={t('team.settings.emailLabel')}>
                        <Input
                            type="email"
                            value={curEmail}
                            onChange={e => setEmail(e.target.value)}
                            placeholder={t('team.settings.staysOnMachine')}
                            spellCheck={false}
                        />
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
 * `chat.defaultModel` — the model a team-channel @alma answer and a background
 * resume use when the thread has none (electron/automated-turn-model.ts).
 * Automatic clears it, leaving the recent-models fallback.
 */
function DefaultModelSection({ settings, onUpdate }: TeamSettingsProps) {
    const { t } = useI18n();
    return (
        <Section title={t('team.settings.defaultModel')}>
            <div className="max-w-md">
                <AgentModelSelector
                    value={settings.chat?.defaultModel || undefined}
                    placeholder={t('team.settings.defaultModelAutomatic')}
                    onChange={value => onUpdate({ chat: { ...settings.chat, defaultModel: value ?? '' } })}
                />
            </div>
            <p className="mt-2 text-left text-xs text-muted-foreground">{t('team.settings.defaultModelHint')}</p>
        </Section>
    );
}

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
    const { t } = useI18n();
    const { copied, copy } = useCopy();
    const hint = !relay.enabled
        ? t('team.settings.relayOff')
        : !relay.signedIn
          ? t('team.settings.relaySignInHint')
          : relay.state === 'error'
            ? `${t('team.settings.relayError')}${relay.lastError ? ` · ${relay.lastError}` : ''}`
            : relay.url
              ? (relay.accountEmail ?? t('team.settings.clientState.connected'))
              : t('team.common.connectingRelay');
    return (
        <Section
            title={t('team.settings.reachAnywhere')}
            hint={hint}
            action={<Switch checked={relay.enabled} disabled={busy} onCheckedChange={onToggle} aria-label={t('team.settings.reachAnywhere')} />}
        >
            {relay.enabled && !relay.signedIn && (
                <Button variant="outline" size="sm" disabled={busy} onClick={onSignIn}>
                    {t('settings.mobileRelay.signInGoogle')}
                </Button>
            )}
            {relay.enabled && relay.signedIn && relay.url && (
                <CopyLine value={relay.url} copied={copied === relay.url} onCopy={() => void copy(relay.url!)} label={t('team.settings.copyRelayUrl')} />
            )}
        </Section>
    );
}

/** One link to hand out. The code and raw host addresses stay behind a disclosure for the LAN-only case. */
function InviteSection({ busy, run }: { busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const { t } = useI18n();
    const [invite, setInvite] = useState<TeamInvite | null>(null);
    const [inviteName, setInviteName] = useState('');
    const [details, setDetails] = useState(false);
    const { copied, copy } = useCopy();
    const expires = invite ? new Date(invite.expiresAt).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) : '';
    return (
        <Section title={t('team.settings.inviteTitle')} hint={t('team.settings.inviteHint')}>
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
                <Input
                    value={inviteName}
                    onChange={e => setInviteName(e.target.value)}
                    placeholder={t('team.settings.inviteForPlaceholder')}
                    className="max-w-xs"
                />
                <Button type="submit" variant="outline" size="sm" disabled={busy} className="h-9">
                    {t('team.settings.newInvite')}
                </Button>
            </form>
            {invite && (
                <div className="mt-3 space-y-1.5">
                    {invite.link && (
                        <CopyLine
                            value={invite.link}
                            copied={copied === invite.link}
                            onCopy={() => void copy(invite.link!)}
                            label={t('team.settings.copyInviteLink')}
                        />
                    )}
                    {!invite.viaRelay && (
                        <div className="text-xs text-muted-foreground">
                            {invite.link ? t('team.settings.linkNetworkOnly') : t('team.settings.noAddress')}{' '}
                            {invite.reason === 'relay_off'
                                ? t('team.settings.reasonRelayOff')
                                : invite.reason === 'sign_in'
                                  ? t('team.settings.reasonSignIn')
                                  : invite.reason === 'error'
                                    ? invite.relayError
                                        ? t('team.settings.reasonErrorDetail', { error: invite.relayError })
                                        : t('team.settings.reasonError')
                                    : t('team.settings.reasonConnecting')}
                        </div>
                    )}
                    <div className="flex items-center gap-1 text-xs text-muted-foreground">
                        <span>{t('team.settings.singleUseExpires', { date: expires })}</span>
                        <span>·</span>
                        <button
                            type="button"
                            onClick={() => setDetails(d => !d)}
                            className="inline-flex items-center gap-0.5 transition-colors hover:text-foreground"
                        >
                            {t('team.settings.codeAndAddresses')}
                            {details ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                        </button>
                    </div>
                    {details && (
                        <div className="space-y-1 pt-1">
                            <div className="grid grid-cols-[4rem_1fr] items-center gap-x-2 text-xs">
                                <span className="text-muted-foreground">{t('team.settings.code')}</span>
                                <CopyLine
                                    value={invite.code}
                                    copied={copied === invite.code}
                                    onCopy={() => void copy(invite.code)}
                                    label={t('team.settings.copyCode')}
                                />
                                {invite.hostUrls.map((u, i) => (
                                    <span key={u} className="contents">
                                        <span className="text-muted-foreground">{i === 0 ? t('team.settings.address') : ''}</span>
                                        <CopyLine value={u} copied={copied === u} onCopy={() => void copy(u)} label={t('team.settings.copyHostAddress')} />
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
    const { t } = useI18n();
    const { data, mutate } = useSWR('team-members', () => teamApiClient.getMembers(), { revalidateOnFocus: false, refreshInterval: 5000 });
    const members = (data?.members ?? []) as TeamMemberInfo[];
    const active = members.filter(m => m.status === 'active');
    const online = active.filter(m => m.online).length;
    return (
        <Section
            title={t('team.members.title')}
            hint={active.length === 0 ? t('team.settings.noMembers') : t('team.settings.membersOnline', { count: active.length, online })}
        >
            <div className="space-y-0.5">
                <MemberRow
                    name={data?.organizer.name ?? (organizer ? status.host.name : status.client.teamName || t('team.members.organizer'))}
                    avatar={data?.organizer.avatar ?? (organizer ? status.host.avatar : null)}
                    online
                    note={organizer ? t('team.members.organizerYou') : t('team.members.organizer')}
                    action={!organizer && data ? <SavePersonButton memberId={data.organizer.id} name={data.organizer.name} /> : null}
                />
                {members.map(m => (
                    <MemberRow
                        key={m.id}
                        name={m.name}
                        avatar={m.avatar}
                        online={m.online}
                        revoked={m.status === 'revoked'}
                        note={
                            m.status === 'revoked'
                                ? t('team.settings.revoked')
                                : !organizer && m.id === status.client.memberId
                                  ? t('team.members.you')
                                  : m.online
                                    ? t('team.members.online')
                                    : t('team.members.away')
                        }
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
                                        {t('team.settings.revoke')}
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

const MODES: Array<{ mode: TeamAlmaMode; labelKey: string; helpKey: string }> = [
    { mode: 'silent', labelKey: 'team.settings.modes.silent.label', helpKey: 'team.settings.modes.silent.help' },
    { mode: 'on_mention', labelKey: 'team.settings.modes.onMention.label', helpKey: 'team.settings.modes.onMention.help' },
    { mode: 'topics', labelKey: 'team.settings.modes.topics.label', helpKey: 'team.settings.modes.topics.help' },
];

/**
 * 团队 Alma 参与策略 — the organizer decides when the shared model speaks and
 * how much of it members may use. Members see the result live in their composer.
 */
function PolicySection({ onError }: { onError: (msg: string | null) => void }) {
    const { t } = useI18n();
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
            .map(topic => topic.trim())
            .filter(Boolean);

    if (!policy) return null;
    return (
        <Section title={t('team.settings.teamAlma')} hint={t('team.settings.teamAlmaHint')}>
            <RadioGroup value={policy.mode} onValueChange={v => void save({ mode: v as TeamAlmaMode })} className="gap-2">
                {MODES.map(m => (
                    <label key={m.mode} className="flex cursor-pointer items-start gap-2.5">
                        <RadioGroupItem value={m.mode} className="mt-0.5" />
                        <span className="min-w-0">
                            <span className={cn('block text-left text-sm', policy.mode === m.mode ? 'text-foreground' : 'text-foreground/80')}>
                                {t(m.labelKey)}
                            </span>
                            <span className="block text-left text-xs text-muted-foreground">{t(m.helpKey)}</span>
                        </span>
                    </label>
                ))}
            </RadioGroup>
            <div className="mt-4 space-y-3">
                <Field label={t('team.settings.topicsLabel')}>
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
                    <div className="text-left text-xs text-muted-foreground">{t('team.settings.answersPerHour')}</div>
                    <div className="flex items-center gap-2 text-sm">
                        <Input
                            value={perMember}
                            inputMode="numeric"
                            placeholder="∞"
                            aria-label={t('team.settings.answersPerMemberAria')}
                            className="w-20"
                            onChange={e => setPerMember(e.target.value.replace(/\D/g, ''))}
                            onBlur={() => rateOf(perMember) !== policy.rate.perMember && save({ rate: { ...policy.rate, perMember: rateOf(perMember) } })}
                        />
                        <span className="text-muted-foreground">{t('team.settings.perMember')}</span>
                        <Input
                            value={perChannel}
                            inputMode="numeric"
                            placeholder="∞"
                            aria-label={t('team.settings.answersPerChannelAria')}
                            className="ml-3 w-20"
                            onChange={e => setPerChannel(e.target.value.replace(/\D/g, ''))}
                            onBlur={() => rateOf(perChannel) !== policy.rate.perChannel && save({ rate: { ...policy.rate, perChannel: rateOf(perChannel) } })}
                        />
                        <span className="text-muted-foreground">{t('team.settings.perChannel')}</span>
                    </div>
                </div>
            </div>
        </Section>
    );
}

function ChannelsSection({ busy, run }: { busy: boolean; run: (fn: () => Promise<unknown>) => Promise<void> }) {
    const { t } = useI18n();
    const { data: channels, mutate } = useSWR<TeamChannel[]>('team-channels', () => teamApiClient.getChannels(), { revalidateOnFocus: false });
    const [name, setName] = useState('');
    return (
        <Section title={t('team.rail.channels')} hint={t('team.settings.channelsHint')}>
            <div className="space-y-0.5">
                {(channels ?? []).map(c => (
                    <div key={c.threadId} className="-mx-2 flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                        <span className="min-w-0 truncate text-left">#{c.name}</span>
                        <span className="text-xs text-muted-foreground">{t('team.settings.posts', { count: c.messageCount })}</span>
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
                <Input
                    value={name}
                    onChange={e => setName(e.target.value)}
                    placeholder={t('team.settings.newChannelPlaceholder')}
                    className="max-w-xs"
                    spellCheck={false}
                />
                <Button type="submit" variant="outline" size="sm" disabled={busy || !name.trim()} className="h-9">
                    {t('common.create')}
                </Button>
            </form>
        </Section>
    );
}

import { useState, useEffect, useCallback } from 'react';
import { CopyableCode } from '@/components/settings/CopyableCode';
import useSWR from 'swr';
import QRCode from 'qrcode';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { parseRemoteHandoffPairing } from '@/lib/remoteHandoff';
import { Switch } from '@/components/ui/switch';
import { Checkbox } from '@/components/ui/checkbox';
import { AppSettings, APIServerInfo } from '@/types';
import { Copy, RefreshCw, Check, Loader2, Smartphone, QrCode, Power, ShieldCheck, KeyRound, ExternalLink, Monitor, X, Trash2 } from 'lucide-react';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { mobileRelayApiClient } from '@/services';
import { useI18n, useSettings } from '@/hooks';

// The official relay + the community web app that mints access tokens for it.
const DEFAULT_RELAY_URL = 'https://relay.alma.now';
// Open-source relay anyone can deploy (Docker or Cloudflare Workers).
const SELF_HOSTED_RELAY_GUIDE_URL = 'https://github.com/yetone/alma-relay';
function relayHost(url: string): string {
    try {
        return new URL(url).host;
    } catch {
        // A malformed stored URL: show it as typed.
        return url;
    }
}

const COMMUNITY_CONNECT_URL = 'https://community.alma.now/connect-desktop';

interface MobileRelaySettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface RelayStatus {
    enabled: boolean;
    serverUrl: string;
    e2eEncryption: boolean;
    connectUrl: string | null;
    pairingLink: string | null;
    hasToken: boolean;
    accountEmail: string | null;
    state: 'stopped' | 'connecting' | 'connected' | 'error' | 'replaced';
    lastError: string | null;
    connectedAt: number | null;
    phones?: PairedPhonesStatus;
    /** Linux only: a firewall that likely keeps the phone off the LAN-direct port. */
    lanFirewall?: { name: 'ufw' | 'firewalld' | 'windows'; port: number } | null;
    /** The machine's own name, shown when no Device name is set. */
    autoDeviceName?: string;
}

type LaunchOpen = NonNullable<AppSettings['remoteLaunch']>['openOnLaunch'];

/**
 * What opens on launch / Dock click, and client-only mode (electron/remoteLaunch.ts).
 * Saved on change; client-only takes effect after a restart, since it decides
 * whether this computer's backend starts at all.
 */
function RemoteLaunchFields({ hostCount }: { hostCount: number }) {
    const { t } = useI18n();
    const { settings, updateSettings } = useSettings();
    const current = settings?.remoteLaunch;
    const openOnLaunch: LaunchOpen = current?.openOnLaunch ?? 'lastRemote';
    const clientOnly = current?.clientOnly === true;
    // The mode this process started in; a different saved value needs a restart.
    const [startedClientOnly] = useState(clientOnly);
    const [error, setError] = useState<string | null>(null);
    const save = async (patch: Partial<NonNullable<AppSettings['remoteLaunch']>>) => {
        setError(null);
        try {
            await updateSettings({ remoteLaunch: { openOnLaunch, clientOnly, ...patch } });
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        }
    };
    return (
        <div className="space-y-3">
            <div className="flex items-center justify-between gap-4">
                <span className="text-left text-sm">{t('remoteHandoff.launch')}</span>
                <Select value={openOnLaunch} onValueChange={value => void save({ openOnLaunch: value as LaunchOpen })} disabled={clientOnly}>
                    <SelectTrigger className="w-48" size="sm">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem value="lastRemote">{t('remoteHandoff.launchLastRemote')}</SelectItem>
                        <SelectItem value="local">{t('remoteHandoff.launchLocal')}</SelectItem>
                        <SelectItem value="ask">{t('remoteHandoff.launchAsk')}</SelectItem>
                    </SelectContent>
                </Select>
            </div>
            <div className="flex items-center justify-between gap-4">
                <div className="min-w-0">
                    <div className="text-left text-sm">{t('remoteHandoff.clientOnly')}</div>
                    <p className="mt-0.5 text-left text-xs text-muted-foreground">
                        {hostCount === 0 && !clientOnly ? t('remoteHandoff.clientOnlyNeedsHost') : t('remoteHandoff.clientOnlyHint')}
                    </p>
                </div>
                <Switch
                    checked={clientOnly}
                    disabled={hostCount === 0 && !clientOnly}
                    onCheckedChange={checked => void save({ clientOnly: checked })}
                    aria-label={t('remoteHandoff.clientOnly')}
                />
            </div>
            {clientOnly !== startedClientOnly && window.almaRemoteLaunch && (
                <div className="flex items-center justify-between gap-4 rounded-md bg-muted px-3 py-2">
                    <span className="text-left text-xs text-muted-foreground">{t('remoteHandoff.restartToApply')}</span>
                    <Button size="sm" variant="outline" onClick={() => void window.almaRemoteLaunch?.relaunch()}>
                        {t('remoteHandoff.restart')}
                    </Button>
                </div>
            )}
            {error && <p className="text-left text-xs text-destructive">{error}</p>}
        </div>
    );
}

/** Must match MAX_DEVICE_NAME_LENGTH in electron/mobile-identity.ts. */
const MAX_DEVICE_NAME_LENGTH = 60;

/**
 * The name phones and other devices see for this computer. Saved on its own
 * (not through the window's Save button) so the relay re-registers under it
 * at once; empty falls back to the machine's own name.
 */
function DeviceNameField({ autoName }: { autoName: string | undefined }) {
    const { t } = useI18n();
    const { settings, updateSettings } = useSettings();
    const stored = settings?.deviceName ?? '';
    const [value, setValue] = useState(stored);
    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        setValue(stored);
    }, [stored]);

    const dirty = value.trim() !== stored.trim();

    const save = async () => {
        if (!dirty || saving) return;
        setSaving(true);
        setError(null);
        try {
            await updateSettings({ deviceName: value.trim() });
            setSaved(true);
            setTimeout(() => setSaved(false), 2000);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="space-y-2">
            <label htmlFor="remote-device-name" className="block text-left text-sm font-medium">
                {t('settings.mobileRelay.deviceName', 'Device name')}
            </label>
            <div className="flex items-center gap-2">
                <Input
                    id="remote-device-name"
                    value={value}
                    maxLength={MAX_DEVICE_NAME_LENGTH}
                    onChange={e => {
                        setValue(e.target.value);
                        setSaved(false);
                    }}
                    onKeyDown={e => {
                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) void save();
                    }}
                    placeholder={autoName}
                    className="flex-1"
                    spellCheck={false}
                />
                <Button size="sm" variant="outline" onClick={() => void save()} disabled={!dirty || saving}>
                    {saving ? <Loader2 size={14} className="mr-1.5 animate-spin" /> : saved ? <Check size={14} className="mr-1.5" /> : null}
                    {saved ? t('settings.mobileRelay.deviceNameSaved', 'Saved') : t('settings.mobileRelay.deviceNameSave', 'Save')}
                </Button>
            </div>
            <p className="text-left text-xs text-muted-foreground">
                {t('settings.mobileRelay.deviceNameHint', 'How your phone and other devices list this computer. Leave empty to use the name from the system.')}
            </p>
            {error && <p className="text-left text-xs text-destructive">{error}</p>}
        </div>
    );
}

interface PairedPhonesStatus {
    connectedNow: boolean;
    lastSeenAt: number | null;
    /** One row per phone, newest first (the server merges duplicates). */
    devices: Array<{ id: string; name: string | null; appVersion: string | null; platform: string; lastSeenAt: number | null; revocable: boolean }>;
}

/** "just now" / "5 minutes ago" / "yesterday" in the UI language. */
function formatLastSeen(lastSeenAt: number, language: string, justNow: string): string {
    const elapsedMs = Date.now() - lastSeenAt;
    if (elapsedMs < 60_000) return justNow;
    let rtf: Intl.RelativeTimeFormat;
    try {
        rtf = new Intl.RelativeTimeFormat(language, { numeric: 'auto' });
    } catch {
        rtf = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });
    }
    const minutes = Math.round(elapsedMs / 60_000);
    if (minutes < 60) return rtf.format(-minutes, 'minute');
    const hours = Math.round(minutes / 60);
    if (hours < 24) return rtf.format(-hours, 'hour');
    return rtf.format(-Math.round(hours / 24), 'day');
}

/** Windows Defender Firewall blocks the phone's LAN probe; one click adds the rule (UAC). */
function WindowsFirewallHint({ port, onChanged }: { port: number; onChanged: () => void }) {
    const { t } = useI18n();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const allow = async () => {
        setBusy(true);
        setError(null);
        try {
            const { blocked } = await mobileRelayApiClient.allowLanThroughFirewall();
            if (blocked)
                setError(
                    t(
                        'settings.mobileRelay.windowsFirewallStillBlocked',
                        'The rule was added, but Windows still blocks the port. Check other firewall software.'
                    )
                );
            onChanged();
        } catch (err) {
            const message = err instanceof Error ? err.message : String(err);
            if (message !== 'cancelled') setError(message);
        } finally {
            setBusy(false);
        }
    };

    return (
        <div className="rounded-md border border-border bg-muted/50 px-3 py-2 text-left text-xs text-muted-foreground space-y-2">
            <p>
                {t(
                    'settings.mobileRelay.windowsFirewallHint',
                    'Windows Firewall blocks TCP {{port}} on this network, so a phone on the same Wi-Fi goes through the relay. Allow it to connect directly (needs administrator approval):',
                    { port }
                )}
            </p>
            <Button size="sm" variant="outline" onClick={() => void allow()} disabled={busy}>
                {busy && <Loader2 size={14} className="mr-1.5 animate-spin" />}
                {t('settings.mobileRelay.windowsFirewallAllow', 'Allow in Windows Firewall')}
            </Button>
            {error && <p className="text-destructive">{error}</p>}
        </div>
    );
}

function PairedPhones({ phones, onChanged }: { phones: PairedPhonesStatus | undefined; onChanged: () => void }) {
    const { t, getCurrentLanguage } = useI18n();
    const [removing, setRemoving] = useState<{ id: string; name: string; revocable: boolean } | null>(null);
    const [removeBusy, setRemoveBusy] = useState(false);
    const [removeError, setRemoveError] = useState<string | null>(null);

    const confirmRemove = async () => {
        if (!removing) return;
        setRemoveBusy(true);
        setRemoveError(null);
        try {
            await mobileRelayApiClient.removePairedPhone(removing.id);
            setRemoving(null);
            onChanged();
        } catch (err) {
            setRemoveError(err instanceof Error ? err.message : String(err));
        } finally {
            setRemoveBusy(false);
        }
    };
    const language = getCurrentLanguage();
    const justNow = t('settings.mobileRelay.phones.justNow', 'just now');
    const lastSeenLabel = (lastSeenAt: number | null) =>
        lastSeenAt ? t('settings.mobileRelay.phones.lastSeen', 'Last seen {{when}}', { when: formatLastSeen(lastSeenAt, language, justNow) }) : null;

    if (!phones || (!phones.connectedNow && phones.lastSeenAt === null && phones.devices.length === 0)) {
        return (
            <div className="flex items-center gap-3 rounded-md border border-dashed border-border px-3 py-2.5">
                <Smartphone size={16} className="shrink-0 text-muted-foreground/70" />
                <span className="flex-1 text-left text-xs text-muted-foreground">
                    {t('settings.mobileRelay.phones.none', 'No phone has connected yet — scan the code below with your phone.')}
                </span>
            </div>
        );
    }

    // Phones that granted notifications register themselves by name; one that
    // didn't still shows up as a single anonymous row while it is talking to us.
    const rows =
        phones.devices.length > 0
            ? phones.devices.map((device, index) => ({
                  key: device.id,
                  id: device.id as string | null,
                  revocable: device.revocable,
                  name: device.name || t('settings.mobileRelay.phones.unnamed', 'Your phone'),
                  detail: device.appVersion ? `Alma ${device.appVersion}` : null,
                  // Only one phone can hold the tunnel at a time; attribute
                  // "connected now" to the one that registered most recently.
                  connected: phones.connectedNow && index === mostRecentIndex(phones.devices),
                  lastSeenAt: device.lastSeenAt ?? phones.lastSeenAt,
              }))
            : [
                  {
                      key: 'phone',
                      id: null as string | null,
                      revocable: false,
                      name: t('settings.mobileRelay.phones.unnamed', 'Your phone'),
                      detail: null,
                      connected: phones.connectedNow,
                      lastSeenAt: phones.lastSeenAt,
                  },
              ];

    return (
        <div className="divide-y divide-border rounded-md border border-border">
            {rows.map(row => (
                <div key={row.key} className="flex items-center gap-3 px-3 py-2.5">
                    <Smartphone size={16} className="shrink-0 text-muted-foreground" />
                    <div className="flex min-w-0 flex-1 items-baseline gap-2 text-left">
                        <span className="truncate text-sm font-medium">{row.name}</span>
                        {row.detail && <span className="shrink-0 text-xs text-muted-foreground">{row.detail}</span>}
                    </div>
                    <div className="flex shrink-0 items-center gap-2 text-xs">
                        {row.connected ? (
                            <>
                                <span className="inline-block h-2 w-2 rounded-full bg-green-500" />
                                <span className="font-medium">{t('settings.mobileRelay.phones.connectedNow', 'Connected now')}</span>
                            </>
                        ) : (
                            <span className="text-muted-foreground">{lastSeenLabel(row.lastSeenAt)}</span>
                        )}
                    </div>
                    {row.id && (
                        <Button
                            size="icon-xs"
                            variant="ghost"
                            className="shrink-0 text-muted-foreground hover:text-destructive"
                            title={t('settings.mobileRelay.phones.remove', 'Remove phone')}
                            aria-label={t('settings.mobileRelay.phones.remove', 'Remove phone')}
                            onClick={() => {
                                setRemoveError(null);
                                setRemoving({ id: row.id!, name: row.name, revocable: row.revocable });
                            }}
                        >
                            <Trash2 size={14} />
                        </Button>
                    )}
                </div>
            ))}
            <AlertDialog open={removing !== null} onOpenChange={open => !open && !removeBusy && setRemoving(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>
                            {t('settings.mobileRelay.phones.removeTitle', 'Remove “{{name}}”?', { name: removing?.name ?? '' })}
                        </AlertDialogTitle>
                        <AlertDialogDescription>
                            {removing?.revocable
                                ? t(
                                      'settings.mobileRelay.phones.removeDescription',
                                      'This phone loses access to this computer and stops getting notifications from it. To use it again, scan the pairing code on this page.'
                                  )
                                : t(
                                      'settings.mobileRelay.phones.removeDescriptionLegacy',
                                      'This phone stops getting notifications from this computer. It runs an older Alma that cannot be signed out one by one: update Alma on it, or regenerate the connect code to cut off every paired phone.'
                                  )}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    {removeError && <p className="text-left text-xs text-destructive">{removeError}</p>}
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={removeBusy}>{t('common.cancel', 'Cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            disabled={removeBusy}
                            onClick={e => {
                                e.preventDefault();
                                void confirmRemove();
                            }}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {removeBusy && <Loader2 size={14} className="mr-1.5 animate-spin" />}
                            {t('settings.mobileRelay.phones.removeConfirm', 'Remove')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

function mostRecentIndex(devices: PairedPhonesStatus['devices']): number {
    let best = 0;
    for (let i = 1; i < devices.length; i++) {
        if ((devices[i].lastSeenAt ?? 0) > (devices[best].lastSeenAt ?? 0)) best = i;
    }
    return best;
}

export function MobileRelaySettings(_props: MobileRelaySettingsProps) {
    const { t } = useI18n();
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [tokenInput, setTokenInput] = useState('');
    const [showManualToken, setShowManualToken] = useState(false);
    const [showCustomRelay, setShowCustomRelay] = useState(false);
    const [customRelayInput, setCustomRelayInput] = useState('');
    const [busy, setBusy] = useState(false);
    const [copied, setCopied] = useState(false);
    const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [handoffLink, setHandoffLink] = useState('');
    const [handoffBusy, setHandoffBusy] = useState(false);
    const [rememberHost, setRememberHost] = useState(false);
    const [hostLabel, setHostLabel] = useState('');
    const [openingHostId, setOpeningHostId] = useState<string | null>(null);
    const { data: savedHosts, mutate: refreshSavedHosts } = useSWR(window.almaRemoteHandoff ? 'remote-handoff-saved-hosts' : null, () =>
        window.almaRemoteHandoff.listSaved()
    );
    const { data: canRememberHost } = useSWR(window.almaRemoteHandoff ? 'remote-handoff-can-remember' : null, () => window.almaRemoteHandoff.canRemember());

    useEffect(() => {
        window.apiServer?.getInfo().then((info: APIServerInfo) => {
            setBaseURL(info.baseURL);
        });
    }, []);

    const fetcher = useCallback(
        async (url: string) => {
            if (!baseURL) throw new Error('No base URL');
            const res = await fetch(`${baseURL}${url}`);
            if (!res.ok) throw new Error('Failed to fetch');
            return res.json();
        },
        [baseURL]
    );

    const { data: status, mutate: mutateStatus } = useSWR<RelayStatus>(baseURL ? '/api/mobile-relay/status' : null, fetcher, {
        refreshInterval: 3000,
        revalidateOnFocus: false,
        dedupingInterval: 1000,
    });

    // The relay requires a community account token.
    const looksUnauthorized = status?.state === 'error' && /token|sign in|account/i.test(status.lastError || '');

    // Render the pairing QR from the server-provided deep link. Scanning it
    // with the system camera opens Alma and connects. In E2E mode the link
    // carries the connect code out-of-band (never in a URL the relay sees).
    useEffect(() => {
        if (!status?.pairingLink || !status.enabled) {
            setQrDataUrl(null);
            return;
        }
        QRCode.toDataURL(status.pairingLink, { width: 480, margin: 2, errorCorrectionLevel: 'M' })
            .then(setQrDataUrl)
            .catch(() => setQrDataUrl(null));
    }, [status?.pairingLink, status?.enabled]);

    const post = async (path: string, body?: unknown): Promise<boolean> => {
        if (!baseURL) return false;
        setBusy(true);
        setError(null);
        try {
            const res = await fetch(`${baseURL}${path}`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: body ? JSON.stringify(body) : undefined,
            });
            const data = await res.json().catch(() => null);
            if (!res.ok) {
                setError((data as { error?: string })?.error || `Request failed (${res.status})`);
                return false;
            }
            await mutateStatus();
            return true;
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
            return false;
        } finally {
            setBusy(false);
        }
    };

    // A self-hosted relay (relay-server/) is kept across disable/enable; phones
    // follow whichever relay this desktop uses, since the pairing link carries it.
    const relayUrl = (status?.serverUrl || DEFAULT_RELAY_URL).replace(/\/+$/, '');
    const usingCustomRelay = relayUrl !== DEFAULT_RELAY_URL;
    const customRelayUrl = customRelayInput.trim().replace(/\/+$/, '');
    const customRelayValid = /^https?:\/\/[^\s/]+/.test(customRelayUrl) && customRelayUrl !== relayUrl;
    const handleEnable = () =>
        post('/api/mobile-relay/enable', {
            serverUrl: relayUrl,
            ...(tokenInput.trim() ? { relayToken: tokenInput.trim() } : {}),
        });
    const handleUseCustomRelay = async () => {
        if (!customRelayValid) return;
        if (!(await post('/api/mobile-relay/enable', { serverUrl: customRelayUrl }))) return;
        setCustomRelayInput('');
        setShowCustomRelay(false);
    };
    const handleUseOfficialRelay = () => post('/api/mobile-relay/enable', { serverUrl: DEFAULT_RELAY_URL });
    const handleDisable = () => post('/api/mobile-relay/disable');
    const handleReconnect = () => post('/api/mobile-relay/reconnect');
    const handleToggleE2E = (enabled: boolean) => post('/api/mobile-relay/e2e', { enabled });
    const handleSaveToken = async () => {
        await post('/api/mobile-relay/token', { relayToken: tokenInput.trim() });
        setTokenInput('');
    };
    const handleSignIn = async () => {
        // Ask the server to start a sign-in flow (it registers the anti-forgery
        // state and returns the community URL carrying our loopback port),
        // then hand off to the system browser. The relay token comes back via
        // /api/mobile-relay/oauth-callback and the status poll picks it up.
        if (!baseURL) return;
        setBusy(true);
        setError(null);
        try {
            const res = await fetch(`${baseURL}/api/mobile-relay/connect-account`, { method: 'POST' });
            const data = (await res.json()) as { url?: string };
            if (!res.ok || !data.url) throw new Error('Failed to start sign-in');
            if (window.systemFile?.openExternal) void window.systemFile.openExternal(data.url);
            else window.open(data.url, '_blank');
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setBusy(false);
        }
    };
    const handleGetToken = () => {
        // Manual path: open the community page without a loopback handoff.
        if (window.systemFile?.openExternal) void window.systemFile.openExternal(COMMUNITY_CONNECT_URL);
        else window.open(COMMUNITY_CONNECT_URL, '_blank');
    };
    const handleRegenerate = () => {
        if (!confirm(t('settings.mobileRelay.regenerateConfirm', 'Regenerate the connect code? Paired phones will lose access until they re-pair.'))) return;
        void post('/api/mobile-relay/regenerate');
    };

    // In E2E mode the connect code only lives in the deep link; copy that.
    // In plaintext mode the https URL is directly usable, so copy it.
    const copyTarget = status?.connectUrl || status?.pairingLink || null;
    const handleCopyUrl = async () => {
        if (!copyTarget) return;
        try {
            await navigator.clipboard.writeText(copyTarget);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch {
            // ignore
        }
    };

    const stateLabel: Record<RelayStatus['state'], string> = {
        stopped: t('settings.mobileRelay.state.stopped', 'Off'),
        connecting: t('settings.mobileRelay.state.connecting', 'Connecting…'),
        connected: t('settings.mobileRelay.state.connected', 'Connected'),
        error: t('settings.mobileRelay.state.error', 'Error'),
        replaced: t('settings.mobileRelay.state.replaced', 'Taken over'),
    };
    const stateDot: Record<RelayStatus['state'], string> = {
        stopped: 'bg-muted-foreground/40',
        connecting: 'bg-muted-foreground',
        connected: 'bg-green-500',
        error: 'bg-destructive',
        replaced: 'bg-amber-500',
    };

    return (
        <div className="space-y-6">
            {/* Relay connection */}
            <Card className="p-5">
                <div className="flex items-center gap-2 mb-1">
                    <Smartphone size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">{t('settings.mobileRelay.title', 'Remote Access')}</h3>
                </div>
                <p className="text-sm text-muted-foreground mb-1">
                    {t(
                        'settings.mobileRelay.description',
                        'Control this Alma from your phone. The desktop keeps an outbound connection to a relay server, so no port forwarding is needed.'
                    )}
                </p>
                <p className="text-xs text-muted-foreground mb-4">
                    {t('settings.mobileRelay.betaNotice', 'The mobile app and pairing flow are still being built; expect breaking changes.')}
                </p>

                <div className="space-y-4">
                    <DeviceNameField autoName={status?.autoDeviceName} />
                    {window.almaRemoteHandoff && (
                        <div className="space-y-3 rounded-md border border-border p-3">
                            <div className="text-sm font-medium">{t('remoteHandoff.title')}</div>
                            <p className="text-xs text-muted-foreground">{t('remoteHandoff.description')}</p>
                            {savedHosts && savedHosts.length > 0 && (
                                <div className="divide-y divide-border overflow-hidden rounded-md border border-border">
                                    {savedHosts.map(host => (
                                        <div key={host.id} className="flex items-center gap-3 py-2 pr-2 pl-3">
                                            <Monitor size={15} className="shrink-0 text-muted-foreground" />
                                            <div className="min-w-0 flex-1">
                                                <div className="truncate text-left text-sm">{host.label}</div>
                                                <div className="truncate text-left text-xs text-muted-foreground">{host.relayHost}</div>
                                            </div>
                                            <Button
                                                size="sm"
                                                variant="outline"
                                                disabled={openingHostId !== null}
                                                onClick={async () => {
                                                    setOpeningHostId(host.id);
                                                    setError(null);
                                                    try {
                                                        await window.almaRemoteHandoff.openSaved(host.id);
                                                    } catch (err) {
                                                        setError(err instanceof Error ? err.message : String(err));
                                                    } finally {
                                                        setOpeningHostId(null);
                                                        void refreshSavedHosts();
                                                    }
                                                }}
                                            >
                                                {openingHostId === host.id ? <Loader2 size={14} className="mr-1.5 animate-spin" /> : null}
                                                {t('remoteHandoff.open')}
                                            </Button>
                                            <Button
                                                size="icon-xs"
                                                variant="ghost"
                                                className="text-muted-foreground"
                                                aria-label={t('remoteHandoff.forget')}
                                                title={t('remoteHandoff.forget')}
                                                onClick={async () => {
                                                    await window.almaRemoteHandoff.forget(host.id);
                                                    void refreshSavedHosts();
                                                }}
                                            >
                                                <X size={14} />
                                            </Button>
                                        </div>
                                    ))}
                                </div>
                            )}
                            <RemoteLaunchFields hostCount={savedHosts?.length ?? 0} />
                            <Input
                                type="password"
                                autoComplete="off"
                                value={handoffLink}
                                onChange={event => setHandoffLink(event.target.value)}
                                placeholder={t('remoteHandoff.placeholder')}
                                aria-label={t('remoteHandoff.placeholder')}
                            />
                            {canRememberHost && (
                                <div className="space-y-2">
                                    <label className="flex w-fit items-center gap-2">
                                        <Checkbox checked={rememberHost} onCheckedChange={checked => setRememberHost(checked === true)} />
                                        <span className="text-left text-sm">{t('remoteHandoff.remember')}</span>
                                    </label>
                                    {rememberHost && (
                                        <Input
                                            value={hostLabel}
                                            maxLength={60}
                                            onChange={event => setHostLabel(event.target.value)}
                                            placeholder={t('remoteHandoff.labelPlaceholder')}
                                            aria-label={t('remoteHandoff.labelPlaceholder')}
                                        />
                                    )}
                                </div>
                            )}
                            <Button
                                size="sm"
                                disabled={handoffBusy || !parseRemoteHandoffPairing(handoffLink)}
                                onClick={async () => {
                                    setHandoffBusy(true);
                                    setError(null);
                                    try {
                                        await window.almaRemoteHandoff.open(handoffLink, { remember: rememberHost, label: hostLabel });
                                        setHandoffLink('');
                                        setHostLabel('');
                                        setRememberHost(false);
                                        if (rememberHost) void refreshSavedHosts();
                                    } catch (err) {
                                        setError(err instanceof Error ? err.message : String(err));
                                    } finally {
                                        setHandoffBusy(false);
                                    }
                                }}
                            >
                                {handoffBusy ? <Loader2 size={14} className="mr-1.5 animate-spin" /> : null}
                                {t('remoteHandoff.connect')}
                            </Button>
                            <p className="text-xs text-muted-foreground">{t('remoteHandoff.security')}</p>
                        </div>
                    )}
                    <div className="flex items-center justify-between gap-4">
                        <div>
                            <div className="text-left text-sm font-medium">{t('settings.mobileRelay.relayConnection', 'Relay connection')}</div>
                            <p className="mt-1 text-left text-xs text-muted-foreground">
                                {usingCustomRelay
                                    ? t('settings.mobileRelay.customRelayHint', 'Uses your self-hosted relay ({{host}}).', { host: relayHost(relayUrl) })
                                    : t('settings.mobileRelay.officialRelayHint', 'Uses the Alma relay ({{host}}).', {
                                          host: new URL(DEFAULT_RELAY_URL).host,
                                      })}
                            </p>
                            <div className="mt-1.5 flex items-center gap-3">
                                <button
                                    type="button"
                                    onClick={() => setShowCustomRelay(v => !v)}
                                    className="text-xs text-muted-foreground underline-offset-2 hover:underline"
                                >
                                    {t('settings.mobileRelay.selfHostedToggle', 'Use a self-hosted relay')}
                                </button>
                                {usingCustomRelay && (
                                    <button
                                        type="button"
                                        onClick={handleUseOfficialRelay}
                                        disabled={busy}
                                        className="text-xs text-muted-foreground underline-offset-2 hover:underline"
                                    >
                                        {t('settings.mobileRelay.useOfficialRelay', 'Switch back to the Alma relay')}
                                    </button>
                                )}
                            </div>
                        </div>
                        {status?.enabled ? (
                            <Button
                                variant="outline"
                                onClick={handleDisable}
                                disabled={busy}
                                className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            >
                                {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <Power size={14} className="mr-1.5" />}
                                {t('settings.mobileRelay.disable', 'Disable')}
                            </Button>
                        ) : (
                            <Button onClick={handleEnable} disabled={busy}>
                                {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <Power size={14} className="mr-1.5" />}
                                {t('settings.mobileRelay.enable', 'Enable')}
                            </Button>
                        )}
                    </div>

                    {showCustomRelay && (
                        <div className="space-y-2 rounded-md border border-border p-3">
                            <div className="flex items-center gap-2">
                                <Input
                                    value={customRelayInput}
                                    onChange={e => setCustomRelayInput(e.target.value)}
                                    onKeyDown={e => {
                                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) void handleUseCustomRelay();
                                    }}
                                    placeholder={usingCustomRelay ? relayUrl : 'https://relay.example.com'}
                                    aria-label={t('settings.mobileRelay.selfHostedToggle', 'Use a self-hosted relay')}
                                    className="flex-1 font-mono text-xs"
                                    spellCheck={false}
                                />
                                <Button size="sm" onClick={() => void handleUseCustomRelay()} disabled={busy || !customRelayValid}>
                                    {t('settings.mobileRelay.useThisRelay', 'Use this relay')}
                                </Button>
                            </div>
                            <p className="text-left text-xs text-muted-foreground">
                                {t(
                                    'settings.mobileRelay.selfHostedHint',
                                    "Deploy your own relay (Docker or Cloudflare Workers) behind HTTPS, then enter its address. Paired phones follow this desktop's relay; re-pair after switching. If your relay sets a registration key, paste it as the token below."
                                )}{' '}
                                <button
                                    type="button"
                                    onClick={() => {
                                        if (window.systemFile?.openExternal) void window.systemFile.openExternal(SELF_HOSTED_RELAY_GUIDE_URL);
                                        else window.open(SELF_HOSTED_RELAY_GUIDE_URL, '_blank');
                                    }}
                                    className="inline-flex items-center gap-0.5 text-foreground underline-offset-2 hover:underline"
                                >
                                    {t('settings.mobileRelay.selfHostedGuide', 'Deployment guide')}
                                    <ExternalLink size={11} />
                                </button>
                            </p>
                        </div>
                    )}

                    {/* Alma account — required by the relay */}
                    <div className="space-y-3 rounded-md border border-border p-3">
                        <div className="flex items-center gap-2">
                            <KeyRound size={15} className="text-muted-foreground" />
                            <span className="flex-1 text-left text-sm font-medium">{t('settings.mobileRelay.account', 'Alma account')}</span>
                            {status?.hasToken && (
                                <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                                    <Check size={12} />
                                    {status.accountEmail
                                        ? t('settings.mobileRelay.signedInAs', 'Signed in as {{email}}', { email: status.accountEmail })
                                        : t('settings.mobileRelay.tokenSaved', 'Saved')}
                                </span>
                            )}
                        </div>
                        {!status?.hasToken && (
                            <p className="text-left text-xs text-muted-foreground">
                                {t(
                                    'settings.mobileRelay.accountHint',
                                    'Sign in once to authorize this desktop. The relay is free for Alma users and requires an account token before your phone can connect.'
                                )}
                            </p>
                        )}
                        <div className="flex items-center gap-2">
                            <Button onClick={handleSignIn} disabled={busy} size="sm">
                                {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <ExternalLink size={14} className="mr-1.5" />}
                                {status?.hasToken
                                    ? t('settings.mobileRelay.reSignIn', 'Sign in again')
                                    : t('settings.mobileRelay.signInGoogle', 'Sign in with Google')}
                            </Button>
                            <button
                                type="button"
                                onClick={() => setShowManualToken(v => !v)}
                                className="text-xs text-muted-foreground underline-offset-2 hover:underline"
                            >
                                {t('settings.mobileRelay.manualToken', 'Paste a token manually')}
                            </button>
                        </div>
                        {showManualToken && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Input
                                        id="relay-token"
                                        type="password"
                                        placeholder={
                                            status?.hasToken ? '••••••••••••••••' : t('settings.mobileRelay.tokenPlaceholder', 'Paste your relay token')
                                        }
                                        value={tokenInput}
                                        onChange={e => setTokenInput(e.target.value)}
                                        disabled={busy}
                                        spellCheck={false}
                                        autoComplete="off"
                                        className="flex-1 font-mono text-xs"
                                    />
                                    <Button size="sm" variant="outline" onClick={handleSaveToken} disabled={busy || !tokenInput.trim()}>
                                        {t('settings.mobileRelay.saveToken', 'Save')}
                                    </Button>
                                </div>
                                <Button variant="link" size="sm" onClick={handleGetToken} className="h-auto px-0 text-xs">
                                    <ExternalLink size={12} className="mr-1" />
                                    {t('settings.mobileRelay.getToken', 'Get a token from your Alma account')}
                                </Button>
                            </div>
                        )}
                        {looksUnauthorized && (
                            <p className="text-left text-xs text-destructive">
                                {t('settings.mobileRelay.tokenRequired', 'The relay needs a valid account token. Sign in to reconnect.')}
                            </p>
                        )}
                    </div>

                    <div className="flex items-center justify-between">
                        <span className="text-sm text-muted-foreground">{t('settings.mobileRelay.status', 'Status')}</span>
                        <div className="flex items-center gap-2">
                            <span className={`inline-block h-2 w-2 rounded-full ${stateDot[status?.state ?? 'stopped']}`} />
                            <span className="text-sm font-medium">{stateLabel[status?.state ?? 'stopped']}</span>
                        </div>
                    </div>
                    {status?.state === 'error' && status.lastError && !looksUnauthorized && (
                        <p className="text-left text-xs text-destructive break-all">{status.lastError}</p>
                    )}
                    {status?.state === 'replaced' && (
                        <div className="flex items-start justify-between gap-4">
                            <p className="text-left text-xs text-muted-foreground">
                                {t(
                                    'settings.mobileRelay.replaced',
                                    'Another Alma desktop signed in with this pairing and is now serving your phone. This one stays disconnected so the two don’t keep replacing each other.'
                                )}
                            </p>
                            <Button variant="outline" size="sm" onClick={handleReconnect} disabled={busy} className="shrink-0">
                                {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <RefreshCw size={14} className="mr-1.5" />}
                                {t('settings.mobileRelay.reconnect', 'Use this Mac')}
                            </Button>
                        </div>
                    )}
                    {error && <p className="text-left text-xs text-destructive break-all">{error}</p>}

                    <div className="flex items-start justify-between gap-4 border-t border-border pt-4">
                        <div className="flex items-start gap-3">
                            <ShieldCheck size={18} className="mt-0.5 shrink-0 text-muted-foreground" />
                            <div>
                                <div className="text-sm font-medium">{t('settings.mobileRelay.e2eTitle', 'End-to-end encryption')}</div>
                                <p className="mt-1 text-xs text-muted-foreground">
                                    {t(
                                        'settings.mobileRelay.e2eDescription',
                                        'Encrypt all traffic between your phone and this Mac so the relay server only ever sees ciphertext. Changing this re-pairs your phone.'
                                    )}
                                </p>
                            </div>
                        </div>
                        <Switch checked={status?.e2eEncryption ?? true} onCheckedChange={handleToggleE2E} disabled={busy} />
                    </div>
                </div>
            </Card>

            {/* Pairing */}
            {status?.enabled && status.pairingLink && (
                <Card className="p-5">
                    <div className="flex items-center gap-3 mb-1">
                        <QrCode size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">{t('settings.mobileRelay.pairTitle', 'Pair your phone')}</h3>
                    </div>
                    <p className="text-xs text-muted-foreground mb-4">
                        {status.e2eEncryption
                            ? t(
                                  'settings.mobileRelay.pairDescriptionE2E',
                                  'Scan with your phone camera to open Alma and connect over an encrypted channel. The QR code carries the secret key, so show it only to your own phone.'
                              )
                            : t(
                                  'settings.mobileRelay.pairDescription',
                                  'Scan with your phone camera to open Alma and connect, or paste the URL into Alma → Settings → Connection.'
                              )}
                    </p>
                    <div className="space-y-4">
                        <PairedPhones phones={status.phones} onChanged={() => void mutateStatus()} />
                        {status.lanFirewall?.name === 'windows' && <WindowsFirewallHint port={status.lanFirewall.port} onChanged={() => void mutateStatus()} />}
                        {status.lanFirewall && status.lanFirewall.name !== 'windows' && (
                            <div className="rounded-md border border-border bg-muted/50 px-3 py-2 text-left text-xs text-muted-foreground space-y-1.5">
                                <p>
                                    {t(
                                        'settings.mobileRelay.firewallHint',
                                        '{{name}} is on, so a phone on the same Wi-Fi goes through the relay. Allow TCP {{port}} to connect directly:',
                                        status.lanFirewall
                                    )}
                                </p>
                                <CopyableCode
                                    block
                                    text={
                                        status.lanFirewall.name === 'ufw'
                                            ? `sudo ufw allow ${status.lanFirewall.port}/tcp`
                                            : `sudo firewall-cmd --permanent --add-port=${status.lanFirewall.port}/tcp && sudo firewall-cmd --reload`
                                    }
                                />
                            </div>
                        )}
                        {qrDataUrl && (
                            <div className="flex justify-center">
                                <div className="rounded-md bg-white p-3 border border-border">
                                    <img src={qrDataUrl} alt="Pairing QR code" className="h-52 w-52" />
                                </div>
                            </div>
                        )}
                        <div className="flex items-center gap-3">
                            <code
                                title={status.connectUrl ?? status.pairingLink}
                                className="min-w-0 flex-1 truncate text-left rounded-md bg-muted px-3 py-2 text-xs font-mono select-all"
                            >
                                {status.connectUrl ?? status.pairingLink}
                            </code>
                            <Button variant="outline" size="sm" onClick={handleCopyUrl}>
                                {copied ? <Check size={14} className="mr-1.5" /> : <Copy size={14} className="mr-1.5" />}
                                {copied ? t('common.copied', 'Copied') : t('common.copy', 'Copy')}
                            </Button>
                            <Button
                                variant="outline"
                                size="sm"
                                onClick={handleRegenerate}
                                disabled={busy}
                                className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            >
                                {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <RefreshCw size={14} className="mr-1.5" />}
                                {t('settings.mobileRelay.regenerate', 'Regenerate')}
                            </Button>
                        </div>
                        <p className="text-xs text-muted-foreground">
                            {t(
                                'settings.mobileRelay.secretHint',
                                'This link grants full access to this Alma. Share it only with your own devices; regenerate it to revoke access.'
                            )}
                        </p>
                    </div>
                </Card>
            )}
        </div>
    );
}

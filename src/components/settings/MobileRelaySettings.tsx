import { useState, useEffect, useCallback } from 'react';
import useSWR from 'swr';
import QRCode from 'qrcode';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import { AppSettings, APIServerInfo } from '@/types';
import {
    Copy,
    RefreshCw,
    Check,
    Loader2,
    Smartphone,
    QrCode,
    Server,
    ChevronDown,
    ChevronUp,
    Power,
    ShieldCheck,
    KeyRound,
    ExternalLink,
    AlertTriangle,
} from 'lucide-react';
import { useI18n } from '@/hooks';

// The official shared relay + the community web app that mints access tokens
// for it. Self-hosters can point at their own relay (which needs no token).
const DEFAULT_RELAY_URL = 'https://relay.alma.now';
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
    state: 'stopped' | 'connecting' | 'connected' | 'error';
    lastError: string | null;
    connectedAt: number | null;
}

export function MobileRelaySettings(_props: MobileRelaySettingsProps) {
    const { t } = useI18n();
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [serverUrlInput, setServerUrlInput] = useState('');
    const [serverUrlTouched, setServerUrlTouched] = useState(false);
    const [tokenInput, setTokenInput] = useState('');
    const [showManualToken, setShowManualToken] = useState(false);
    const [busy, setBusy] = useState(false);
    const [copied, setCopied] = useState(false);
    const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
    const [showSelfHost, setShowSelfHost] = useState(false);
    const [error, setError] = useState<string | null>(null);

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

    // Seed the input from persisted settings once, defaulting to the official
    // relay so users don't need to know the URL.
    useEffect(() => {
        if (!serverUrlTouched && status) {
            setServerUrlInput(status.serverUrl || DEFAULT_RELAY_URL);
        }
    }, [status, serverUrlTouched]);

    // The official relay requires a community account token; self-hosted relays
    // (any other URL) don't.
    const usingOfficialRelay = (serverUrlInput.trim() || DEFAULT_RELAY_URL).startsWith(DEFAULT_RELAY_URL);
    const needsToken = usingOfficialRelay && !status?.hasToken;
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

    const post = async (path: string, body?: unknown) => {
        if (!baseURL) return;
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
            } else {
                await mutateStatus();
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setBusy(false);
        }
    };

    const handleEnable = () =>
        post('/api/mobile-relay/enable', {
            serverUrl: serverUrlInput.trim() || DEFAULT_RELAY_URL,
            ...(tokenInput.trim() ? { relayToken: tokenInput.trim() } : {}),
        });
    const handleDisable = () => post('/api/mobile-relay/disable');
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
    };
    const stateDot: Record<RelayStatus['state'], string> = {
        stopped: 'bg-muted-foreground/40',
        connecting: 'bg-yellow-500 animate-pulse',
        connected: 'bg-green-500',
        error: 'bg-red-500',
    };

    return (
        <div className="space-y-6">
            {/* Beta notice */}
            <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3">
                <AlertTriangle size={16} className="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
                <p className="text-xs text-amber-700 dark:text-amber-300">
                    {t(
                        'settings.mobileRelay.betaNotice',
                        'Remote Access is a Beta and still under active development — the mobile app and pairing flow are not finished, so expect rough edges and breaking changes.'
                    )}
                </p>
            </div>

            {/* Relay connection */}
            <Card className="p-5">
                <div className="flex items-center gap-2 mb-1">
                    <Smartphone size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">{t('settings.mobileRelay.title', 'Remote Access')}</h3>
                    <span className="rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-amber-600 dark:text-amber-400">
                        Beta
                    </span>
                </div>
                <p className="text-sm text-muted-foreground mb-4">
                    {t(
                        'settings.mobileRelay.description',
                        'Control this Alma from your phone, anywhere. The desktop keeps an outbound connection to a relay server — no port forwarding needed.'
                    )}
                </p>

                <div className="space-y-4">
                    <div className="space-y-2">
                        <Label htmlFor="relay-server-url">{t('settings.mobileRelay.serverUrl', 'Relay server URL')}</Label>
                        <div className="flex items-center gap-2">
                            <Input
                                id="relay-server-url"
                                placeholder="https://relay.example.com"
                                value={serverUrlInput}
                                onChange={e => {
                                    setServerUrlTouched(true);
                                    setServerUrlInput(e.target.value);
                                }}
                                disabled={busy}
                                className="flex-1"
                            />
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
                                <Button onClick={handleEnable} disabled={busy || !/^https?:\/\/.+/.test(serverUrlInput.trim())}>
                                    {busy ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <Power size={14} className="mr-1.5" />}
                                    {t('settings.mobileRelay.enable', 'Enable')}
                                </Button>
                            )}
                        </div>
                        {status?.enabled && serverUrlTouched && serverUrlInput.trim() !== status.serverUrl && (
                            <div className="flex items-center gap-2">
                                <p className="flex-1 text-left text-xs text-muted-foreground">
                                    {t('settings.mobileRelay.urlChanged', 'URL changed — apply to reconnect.')}
                                </p>
                                <Button size="sm" variant="outline" onClick={handleEnable} disabled={busy}>
                                    {t('settings.mobileRelay.apply', 'Apply')}
                                </Button>
                            </div>
                        )}
                    </div>

                    {/* Alma account — required by the official shared relay */}
                    {usingOfficialRelay && (
                        <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3">
                            <div className="flex items-center gap-2">
                                <KeyRound size={15} className={cn(status?.hasToken ? 'text-green-500' : 'text-muted-foreground')} />
                                <span className="flex-1 text-left text-sm font-medium">{t('settings.mobileRelay.account', 'Alma account')}</span>
                                {status?.hasToken && (
                                    <span className="inline-flex items-center gap-1 text-xs text-green-600 dark:text-green-400">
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
                                        'The shared relay is free for all Alma users — sign in once and this desktop is authorized automatically.'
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
                            {(needsToken || looksUnauthorized) && (
                                <div className="rounded-md bg-yellow-500/10 border border-yellow-500/30 px-3 py-2">
                                    <p className="text-xs text-yellow-600 dark:text-yellow-400">
                                        {t('settings.mobileRelay.tokenRequired', 'This relay needs a valid account token before your phone can connect.')}
                                    </p>
                                </div>
                            )}
                        </div>
                    )}

                    <div className="flex items-center justify-between">
                        <span className="text-sm text-muted-foreground">{t('settings.mobileRelay.status', 'Status')}</span>
                        <div className="flex items-center gap-2">
                            <span className={`inline-block h-2 w-2 rounded-full ${stateDot[status?.state ?? 'stopped']}`} />
                            <span className="text-sm font-medium">{stateLabel[status?.state ?? 'stopped']}</span>
                        </div>
                    </div>
                    {status?.state === 'error' && status.lastError && (
                        <div className="rounded-md bg-red-500/10 border border-red-500/30 px-3 py-2">
                            <p className="text-xs text-red-600 dark:text-red-400 break-all">{status.lastError}</p>
                        </div>
                    )}
                    {error && (
                        <div className="rounded-md bg-red-500/10 border border-red-500/30 px-3 py-2">
                            <p className="text-xs text-red-600 dark:text-red-400 break-all">{error}</p>
                        </div>
                    )}

                    <div className="flex items-start justify-between gap-4 border-t border-border pt-4">
                        <div className="flex items-start gap-3">
                            <ShieldCheck size={18} className={cn('mt-0.5 shrink-0', status?.e2eEncryption ? 'text-green-500' : 'text-muted-foreground')} />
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
                    <p className="text-sm text-muted-foreground mb-4">
                        {status.e2eEncryption
                            ? t(
                                  'settings.mobileRelay.pairDescriptionE2E',
                                  'Scan with your phone camera to open Alma and connect over an encrypted channel. The QR carries the secret key — show it only to your own phone.'
                              )
                            : t(
                                  'settings.mobileRelay.pairDescription',
                                  'Scan with your phone camera to open Alma and connect, or paste the URL into Alma → Settings → Connection.'
                              )}
                    </p>
                    <div className="space-y-4">
                        {qrDataUrl && (
                            <div className="flex justify-center">
                                <div className="rounded-xl bg-white p-3 border border-border">
                                    <img src={qrDataUrl} alt="Pairing QR code" className="h-52 w-52" />
                                </div>
                            </div>
                        )}
                        <div className="flex items-center gap-3">
                            <code className="flex-1 text-left rounded-md bg-muted px-3 py-2 text-xs font-mono break-all select-all">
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
                                'This grants full access to this Alma — share it only with your own devices. Regenerate it to revoke access.'
                            )}
                        </p>
                    </div>
                </Card>
            )}

            {/* Self-hosting guide */}
            <Card className="p-5">
                <button className="flex w-full items-center justify-between text-left" onClick={() => setShowSelfHost(!showSelfHost)}>
                    <div className="flex items-center gap-3">
                        <Server size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">{t('settings.mobileRelay.selfHostTitle', 'Self-host the relay')}</h3>
                    </div>
                    {showSelfHost ? <ChevronUp size={18} className="text-muted-foreground" /> : <ChevronDown size={18} className="text-muted-foreground" />}
                </button>
                {showSelfHost && (
                    <div className="mt-4 space-y-3">
                        <p className="text-sm text-muted-foreground">
                            {t(
                                'settings.mobileRelay.selfHostDescription',
                                'The relay is a single small Node service (relay-server/ in the Alma repo). Run it on any box with a public address, put TLS in front, and point the URL above at it.'
                            )}
                        </p>
                        <pre className="rounded-md bg-muted px-3 py-2 text-xs font-mono overflow-x-auto">
                            {'cd relay-server && npm install && node index.mjs\n# or: docker build -t alma-relay . && docker run -p 8787:8787 alma-relay'}
                        </pre>
                        <p className="text-xs text-muted-foreground">
                            {t(
                                'settings.mobileRelay.selfHostTls',
                                'Always front it with HTTPS (Caddy/nginx/Cloudflare). The connect code travels inside the URL path.'
                            )}
                        </p>
                    </div>
                )}
            </Card>
        </div>
    );
}

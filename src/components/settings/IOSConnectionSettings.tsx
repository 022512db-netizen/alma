import { useEffect, useState } from 'react';
import { Loader2, Plug2, CheckCircle2, AlertTriangle, Smartphone, Laptop, QrCode, Wifi } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';

type TestStatus = 'idle' | 'testing' | 'ok' | 'error';
type Mode = 'local' | 'remote';

interface IOSConnectionSettingsProps {
    settings?: unknown;
    onUpdate?: (updates: unknown) => void;
}

/**
 * iOS-only Settings tab. Lets the user pick a backend mode:
 *
 *   - **Local** (default): Alma stores threads/providers/settings in the
 *     device's IndexedDB + Capacitor Preferences and calls AI provider APIs
 *     directly. No backend needed. Works offline.
 *   - **Connected**: Alma points at a running desktop alma backend, which
 *     unlocks server-only features (Terminal, Computer Use, MCP stdio,
 *     git, etc.). Requires the user to set a base URL.
 */
export function IOSConnectionSettings(_props: IOSConnectionSettingsProps) {
    const [mode, setModeState] = useState<Mode>('local');
    const [url, setUrl] = useState('');
    const [savedUrl, setSavedUrl] = useState('');
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [savingMode, setSavingMode] = useState(false);
    const [modeError, setModeError] = useState<string | null>(null);
    const [status, setStatus] = useState<TestStatus>('idle');
    const [statusMessage, setStatusMessage] = useState<string | null>(null);

    useEffect(() => {
        let cancelled = false;
        (async () => {
            const cfg = window.almaIOSConfig;
            if (!cfg) {
                setLoading(false);
                return;
            }
            const [savedMode, savedURL] = await Promise.all([cfg.getBackendMode(), cfg.getApiBaseURL()]);
            if (cancelled) return;
            setModeState(savedMode);
            setUrl(savedURL ?? '');
            setSavedUrl(savedURL ?? '');
            setLoading(false);
        })();
        return () => {
            cancelled = true;
        };
    }, []);

    const dirty = url.trim() !== savedUrl;

    const handleModeChange = async (next: Mode) => {
        if (next === mode) return;
        setSavingMode(true);
        setModeError(null);
        try {
            const cfg = window.almaIOSConfig;
            if (!cfg) throw new Error('Native config bridge unavailable — is this the iOS app?');
            await cfg.setBackendMode(next);
            setModeState(next);
        } catch (err) {
            // Never let a failed native call become a silent dead tap — surface it.
            setModeError(err instanceof Error ? err.message : String(err));
        } finally {
            setSavingMode(false);
        }
    };

    const handleSave = async () => {
        const next = url.trim();
        if (!next) return;
        setSaving(true);
        try {
            await window.almaIOSConfig?.setApiBaseURL(next);
            setSavedUrl(next);
            window.dispatchEvent(new CustomEvent('alma:ios:api-url-changed', { detail: next }));
        } finally {
            setSaving(false);
        }
    };

    const handleTest = async () => {
        const target = url.trim();
        if (!target) return;
        setStatus('testing');
        setStatusMessage(null);
        try {
            const res = await fetch(`${target.replace(/\/+$/, '')}/api/health`, {
                method: 'GET',
                headers: { Accept: 'application/json' },
            });
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            setStatus('ok');
            setStatusMessage('Backend reachable');
        } catch (err) {
            setStatus('error');
            setStatusMessage(err instanceof Error ? err.message : String(err));
        }
    };

    return (
        <div className="flex flex-col gap-6 py-6">
            <div className="flex items-center gap-3">
                <div className="rounded-md border border-border bg-muted/50 p-2">
                    <Plug2 className="h-5 w-5" />
                </div>
                <div>
                    <h2 className="text-base font-semibold">Backend</h2>
                    <p className="text-sm text-muted-foreground">Pick how Alma stores data and runs models.</p>
                </div>
            </div>

            <fieldset disabled={loading || savingMode} className="flex flex-col gap-2">
                <button
                    type="button"
                    onClick={() => handleModeChange('local')}
                    className={cn(
                        'flex items-start gap-3 rounded-lg border p-4 text-left transition-colors',
                        mode === 'local' ? 'border-primary bg-primary/5' : 'border-border bg-card hover:bg-muted/40'
                    )}
                >
                    <Smartphone className="mt-0.5 h-5 w-5 shrink-0 text-muted-foreground" />
                    <div className="flex-1">
                        <div className="text-sm font-medium">Local (recommended)</div>
                        <div className="mt-1 text-xs text-muted-foreground">
                            Stores chats and providers on this device. Calls AI providers (OpenAI, Anthropic, Google, …) directly from your phone. Works
                            offline; no Mac needed.
                        </div>
                    </div>
                    {mode === 'local' && <CheckCircle2 className="h-5 w-5 shrink-0 text-primary" />}
                </button>
                <button
                    type="button"
                    onClick={() => handleModeChange('remote')}
                    className={cn(
                        'flex items-start gap-3 rounded-lg border p-4 text-left transition-colors',
                        mode === 'remote' ? 'border-primary bg-primary/5' : 'border-border bg-card hover:bg-muted/40'
                    )}
                >
                    <Laptop className="mt-0.5 h-5 w-5 shrink-0 text-muted-foreground" />
                    <div className="flex-1">
                        <div className="text-sm font-medium">Connect to your Mac (relay)</div>
                        <div className="mt-1 text-xs text-muted-foreground">
                            Control a running desktop Alma from your phone — anywhere, over the relay. Unlocks Terminal, Computer Use, local MCP servers, git,
                            and the workspace file watcher.
                        </div>
                    </div>
                    {mode === 'remote' && <CheckCircle2 className="h-5 w-5 shrink-0 text-primary" />}
                </button>
            </fieldset>

            {modeError ? (
                <div className="flex items-start gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
                    <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                    <span>{modeError}</span>
                </div>
            ) : null}

            {mode === 'remote' && (
                <div className="flex flex-col gap-4">
                    {/* Primary path: relay pairing via QR */}
                    <div className="flex flex-col gap-3 rounded-lg border border-primary/30 bg-primary/5 p-4">
                        <div className="flex items-center gap-2">
                            <QrCode className="h-5 w-5 text-primary" />
                            <h3 className="text-sm font-semibold">Pair over the relay</h3>
                        </div>
                        <ol className="ml-1 flex flex-col gap-1.5 text-xs text-muted-foreground">
                            <li>
                                1. On the desktop, open <span className="font-medium text-foreground">Settings → Remote Access</span> and enable the relay.
                            </li>
                            <li>2. Point your phone camera at the QR code shown there — Alma opens and connects automatically. No typing.</li>
                        </ol>
                        <p className="text-xs text-muted-foreground">
                            Or paste the relay link below. It looks like <code className="rounded bg-muted px-1">https://relay…/c/…</code>.
                        </p>
                        <Input
                            id="ios-api-url"
                            placeholder="https://relay.example.com/c/…"
                            value={url}
                            onChange={e => setUrl(e.target.value)}
                            disabled={loading || saving}
                            spellCheck={false}
                            autoComplete="off"
                            autoCapitalize="off"
                            autoCorrect="off"
                            className="font-mono text-xs"
                        />
                        <div className="flex flex-wrap items-center gap-2">
                            <Button onClick={handleTest} disabled={!url.trim() || status === 'testing'} variant="outline" size="sm">
                                {status === 'testing' ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : null}
                                Test connection
                            </Button>
                            <Button onClick={handleSave} disabled={!dirty || saving || !url.trim()} size="sm">
                                {saving ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : null}
                                Save
                            </Button>
                        </div>
                    </div>

                    {/* Secondary path: same-LAN direct URL */}
                    <div className="flex items-start gap-2 rounded-lg border border-border p-3">
                        <Wifi className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
                        <p className="text-xs text-muted-foreground">
                            On the same Wi-Fi? You can also paste your Mac's LAN address above, e.g.{' '}
                            <code className="rounded bg-muted px-1">http://192.168.1.20:23001</code> (port 23001; find the IP in System Settings → Network).
                        </p>
                    </div>

                    {statusMessage ? (
                        <div
                            className={cn(
                                'flex items-start gap-2 rounded-md border p-3 text-sm',
                                status === 'ok' && 'border-green-500/50 bg-green-500/10 text-green-700 dark:text-green-300',
                                status === 'error' && 'border-destructive/50 bg-destructive/10 text-destructive'
                            )}
                        >
                            {status === 'ok' ? <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" /> : <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />}
                            <span>{statusMessage}</span>
                        </div>
                    ) : null}
                </div>
            )}
        </div>
    );
}

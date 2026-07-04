import { useEffect, useState } from 'react';
import { Loader2, Plug2, CheckCircle2, AlertTriangle, Smartphone, Laptop } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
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
        try {
            await window.almaIOSConfig?.setBackendMode(next);
            setModeState(next);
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
                        <div className="text-sm font-medium">Connected (advanced)</div>
                        <div className="mt-1 text-xs text-muted-foreground">
                            Point Alma at a running desktop backend. Unlocks Terminal, Computer Use, local MCP servers, git, workspace file watcher, etc. —
                            features that need a Mac to run on.
                        </div>
                    </div>
                    {mode === 'remote' && <CheckCircle2 className="h-5 w-5 shrink-0 text-primary" />}
                </button>
            </fieldset>

            {mode === 'remote' && (
                <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
                    <div className="flex flex-col gap-2">
                        <Label htmlFor="ios-api-url">API base URL</Label>
                        <Input
                            id="ios-api-url"
                            placeholder="http://192.168.1.20:23001"
                            value={url}
                            onChange={e => setUrl(e.target.value)}
                            disabled={loading || saving}
                            spellCheck={false}
                            autoComplete="off"
                            autoCapitalize="off"
                            autoCorrect="off"
                        />
                        <p className="text-xs text-muted-foreground">
                            On macOS the desktop app exposes the API on port <code className="rounded bg-muted px-1">23001</code>. Find your Mac's LAN IP in
                            System Settings → Network.
                        </p>
                        <p className="text-xs text-muted-foreground">
                            Away from home? On the desktop open <span className="font-medium">Settings → Remote Access</span>, enable the relay, and scan the QR
                            code with your camera — Alma connects automatically. Relay URLs look like{' '}
                            <code className="rounded bg-muted px-1">https://relay.example.com/c/…</code> and also work pasted here.
                        </p>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                        <Button onClick={handleTest} disabled={!url.trim() || status === 'testing'} variant="outline">
                            {status === 'testing' ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : null}
                            Test connection
                        </Button>
                        <Button onClick={handleSave} disabled={!dirty || saving || !url.trim()}>
                            {saving ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : null}
                            Save
                        </Button>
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

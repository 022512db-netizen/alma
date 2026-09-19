// iOS-only Settings tab: where this phone's Alma gets its backend.
//
//   local  — everything lives on the phone (IndexedDB + Preferences); AI
//            providers are called directly. No Mac needed, works offline.
//   remote — the phone drives the Alma running on the user's Mac, over the
//            relay (end-to-end encrypted pairing link) or a LAN address.
//
// Styled as native grouped lists so it reads like the rest of iOS Settings,
// not like a form lifted off the desktop.

import { useEffect, useState } from 'react';
import { Smartphone, Laptop, Check, ClipboardPaste, Loader2, RefreshCw } from 'lucide-react';
import { useI18n } from '@/hooks';
import { usePhoneConnection, requestPhoneReconnect } from '@/lib/phoneConnection';
import { cn } from '@/lib/utils';

type Mode = 'local' | 'remote';
type Translate = (key: string, fallback?: string, opts?: Record<string, unknown>) => string;

interface IOSConnectionSettingsProps {
    settings?: unknown;
    onUpdate?: (updates: unknown) => void;
}

function SectionLabel({ children }: { children: React.ReactNode }) {
    return <div className="mb-2 px-4 text-[13px] font-medium uppercase tracking-wide text-muted-foreground">{children}</div>;
}

function Group({ children, className }: { children: React.ReactNode; className?: string }) {
    return <div className={cn('overflow-hidden rounded-2xl bg-muted/40', className)}>{children}</div>;
}

function hostOf(url: string): string {
    try {
        return new URL(url).host;
    } catch {
        return url;
    }
}

export function IOSConnectionSettings(_props: IOSConnectionSettingsProps) {
    const { t: rawT } = useI18n();
    const t = rawT as unknown as Translate;
    const conn = usePhoneConnection();

    const [mode, setModeState] = useState<Mode>('local');
    const [loading, setLoading] = useState(true);
    const [savingMode, setSavingMode] = useState(false);
    const [link, setLink] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        let cancelled = false;
        (async () => {
            const cfg = window.almaIOSConfig;
            if (!cfg) {
                setLoading(false);
                return;
            }
            const savedMode = await cfg.getBackendMode();
            if (cancelled) return;
            setModeState(savedMode);
            setLoading(false);
        })();
        return () => {
            cancelled = true;
        };
    }, []);

    const handleModeChange = async (next: Mode) => {
        if (next === mode) return;
        setSavingMode(true);
        setError(null);
        try {
            const cfg = window.almaIOSConfig;
            if (!cfg) throw new Error(t('settings.iosConnection.bridgeUnavailable'));
            await cfg.setBackendMode(next);
            setModeState(next);
            window.haptics?.tick?.('weak');
        } catch (err) {
            // Never let a failed native call become a silent dead tap — surface it.
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setSavingMode(false);
        }
    };

    const handlePaste = async () => {
        try {
            const text = await navigator.clipboard.readText();
            if (text) setLink(text.trim());
        } catch {
            /* clipboard denied — the field is still typeable */
        }
    };

    const handleConnect = async () => {
        const raw = link.trim();
        if (!raw || busy) return;
        const cfg = window.almaIOSConfig;
        if (!cfg) {
            setError(t('settings.iosConnection.bridgeUnavailable'));
            return;
        }
        setBusy(true);
        setError(null);
        try {
            if (cfg.isPairingLink?.(raw)) {
                // Persists + reloads on success; nothing to do after.
                const result = await cfg.applyPairingLink(raw);
                if (result === 'invalid') setError(t('settings.iosConnection.invalidLink'));
                return;
            }
            if (!/^https?:\/\//i.test(raw)) {
                setError(t('settings.iosConnection.invalidLink'));
                return;
            }
            // A direct/LAN address: prove it answers before committing to it.
            const ctrl = new AbortController();
            const timer = setTimeout(() => ctrl.abort(), 8000);
            try {
                const res = await fetch(`${raw.replace(/\/+$/, '')}/api/health`, {
                    signal: ctrl.signal,
                    headers: { Accept: 'application/json' },
                });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
            } catch {
                setError(t('settings.iosConnection.unreachable', undefined, { host: hostOf(raw) }));
                return;
            } finally {
                clearTimeout(timer);
            }
            // Same code path as a scanned link so a stale relay pairing is cleared too.
            await cfg.applyPairingLink(`alma://connect?u=${encodeURIComponent(raw)}`);
        } finally {
            setBusy(false);
        }
    };

    const statusLabel =
        conn.status === 'online'
            ? t('phone.drawer.connectedToMac')
            : conn.status === 'connecting'
              ? t('phone.drawer.connecting')
              : conn.status === 'error'
                ? t('phone.drawer.cantReach')
                : t('phone.drawer.offline');
    const dotClass =
        conn.status === 'online'
            ? 'bg-emerald-500'
            : conn.status === 'connecting'
              ? 'bg-amber-400'
              : conn.status === 'error'
                ? 'bg-red-500'
                : 'bg-muted-foreground/40';
    const canReconnect = Boolean(conn.peer) && conn.status !== 'online' && conn.status !== 'connecting';

    return (
        <div className="flex flex-col gap-7 pb-4 pt-1">
            <section>
                <SectionLabel>{t('settings.iosConnection.backendTitle')}</SectionLabel>
                <Group>
                    <fieldset disabled={loading || savingMode} className="contents">
                        {(
                            [
                                { id: 'local', Icon: Smartphone, title: 'localTitle', desc: 'localDesc' },
                                { id: 'remote', Icon: Laptop, title: 'remoteTitle', desc: 'remoteDesc' },
                            ] as const
                        ).map(({ id, Icon, title, desc }, i) => (
                            <button
                                key={id}
                                type="button"
                                onClick={() => handleModeChange(id)}
                                className={cn('flex w-full items-start gap-3 px-4 py-3.5 text-left active:bg-muted', i !== 0 && 'border-t border-border/50')}
                            >
                                <span className="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center text-muted-foreground">
                                    <Icon size={20} />
                                </span>
                                <span className="flex flex-1 flex-col text-left">
                                    <span className="text-[15px] font-medium leading-6">{t(`settings.iosConnection.${title}`)}</span>
                                    <span className="text-[13px] leading-5 text-muted-foreground">{t(`settings.iosConnection.${desc}`)}</span>
                                </span>
                                <span className="mt-1 flex h-5 w-5 shrink-0 items-center justify-center text-primary">
                                    {mode === id ? <Check size={18} strokeWidth={2.5} /> : null}
                                </span>
                            </button>
                        ))}
                    </fieldset>
                </Group>
            </section>

            {mode === 'remote' && (
                <>
                    <section>
                        <SectionLabel>{t('settings.iosConnection.statusTitle')}</SectionLabel>
                        <Group>
                            <button
                                type="button"
                                disabled={!canReconnect}
                                onClick={() => {
                                    window.haptics?.tick?.('weak');
                                    requestPhoneReconnect();
                                }}
                                className="flex w-full items-center gap-3 px-4 py-3.5 text-left active:bg-muted disabled:active:bg-transparent"
                            >
                                <span className="relative flex h-7 w-7 shrink-0 items-center justify-center">
                                    <span className={cn('h-2.5 w-2.5 rounded-full', dotClass)} />
                                    {conn.status === 'connecting' && <span className="absolute h-2.5 w-2.5 animate-ping rounded-full bg-amber-400/60" />}
                                </span>
                                <span className="flex flex-1 flex-col text-left">
                                    <span className="text-[15px] font-medium leading-6">{statusLabel}</span>
                                    <span className="truncate text-[13px] leading-5 text-muted-foreground">
                                        {conn.peer
                                            ? conn.kind === 'relay'
                                                ? `${conn.peer} · ${t('phone.drawer.viaRelay')}`
                                                : conn.peer
                                            : t('phone.drawer.noPeer')}
                                    </span>
                                </span>
                                {canReconnect ? (
                                    <span className="flex items-center gap-1 text-[15px] text-primary">
                                        <RefreshCw size={15} />
                                        {t('settings.iosConnection.reconnect')}
                                    </span>
                                ) : conn.status === 'connecting' ? (
                                    <Loader2 size={16} className="animate-spin text-muted-foreground" />
                                ) : null}
                            </button>
                        </Group>
                        {conn.error && conn.status === 'error' ? <p className="mt-2 px-4 text-[13px] leading-5 text-muted-foreground">{conn.error}</p> : null}
                    </section>

                    <section>
                        <SectionLabel>{t('settings.iosConnection.pairTitle')}</SectionLabel>
                        <Group>
                            <ol className="flex flex-col">
                                {(['step1', 'step2'] as const).map((k, i) => (
                                    <li key={k} className={cn('flex items-start gap-3 px-4 py-3.5', i !== 0 && 'border-t border-border/50')}>
                                        <span className="mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-primary/12 text-[13px] font-semibold text-primary">
                                            {i + 1}
                                        </span>
                                        <span className="text-[15px] leading-6">{t(`settings.iosConnection.${k}`)}</span>
                                    </li>
                                ))}
                            </ol>
                            <div className="flex flex-col gap-3 border-t border-border/50 px-4 py-3.5">
                                <div className="text-[13px] text-muted-foreground">{t('settings.iosConnection.pasteLabel')}</div>
                                <div className="flex items-center gap-2 rounded-xl bg-background px-3 ring-1 ring-border/60 focus-within:ring-primary/60">
                                    <input
                                        id="ios-api-url"
                                        value={link}
                                        onChange={e => {
                                            setLink(e.target.value);
                                            if (error) setError(null);
                                        }}
                                        onKeyDown={e => {
                                            if (e.key === 'Enter') void handleConnect();
                                        }}
                                        placeholder={t('settings.iosConnection.pastePlaceholder')}
                                        disabled={busy}
                                        spellCheck={false}
                                        autoComplete="off"
                                        autoCapitalize="off"
                                        autoCorrect="off"
                                        inputMode="url"
                                        enterKeyHint="go"
                                        className="h-11 min-w-0 flex-1 bg-transparent font-mono text-[15px] outline-none placeholder:text-muted-foreground/60"
                                    />
                                    {!link && (
                                        <button
                                            type="button"
                                            onClick={() => void handlePaste()}
                                            className="flex items-center gap-1 text-[15px] text-primary"
                                            aria-label={t('settings.iosConnection.paste')}
                                        >
                                            <ClipboardPaste size={16} />
                                            {t('settings.iosConnection.paste')}
                                        </button>
                                    )}
                                </div>
                                <button
                                    type="button"
                                    onClick={() => void handleConnect()}
                                    disabled={!link.trim() || busy}
                                    className="flex h-11 items-center justify-center gap-2 rounded-xl bg-primary text-[15px] font-semibold text-primary-foreground disabled:opacity-40"
                                >
                                    {busy ? <Loader2 size={16} className="animate-spin" /> : null}
                                    {busy ? t('settings.iosConnection.connecting') : t('settings.iosConnection.connect')}
                                </button>
                                {error ? <p className="text-[13px] leading-5 text-destructive">{error}</p> : null}
                            </div>
                        </Group>
                        <p className="mt-2 px-4 text-[13px] leading-5 text-muted-foreground">{t('settings.iosConnection.lanHint')}</p>
                    </section>
                </>
            )}

            {mode === 'local' && error ? <p className="px-4 text-[13px] leading-5 text-destructive">{error}</p> : null}
        </div>
    );
}

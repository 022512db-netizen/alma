import { useEffect, useState, useCallback, useRef } from 'react';
import i18n from '@/lib/i18n';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Camera, ShieldAlert, Loader2 } from 'lucide-react';
import type { AppSettings } from '@/types';

type Hotkey = 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift';

interface AppshotState {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: Hotkey | null;
    isActive: boolean;
    error?: { code: string; message: string } | null;
}

const HOTKEY_OPTIONS: Array<{ value: Hotkey; label: string; hintKey: string; together?: boolean }> = [
    {
        value: 'DoubleCommand',
        label: '⌘ + ⌘',
        hintKey: 'settings.appshots.hintDoubleCommand',
    },
    {
        value: 'DoubleOption',
        label: '⌥ + ⌥',
        hintKey: 'settings.appshots.hintDoubleOption',
    },
    {
        value: 'DoubleShift',
        label: '⇧ + ⇧',
        hintKey: 'settings.appshots.hintDoubleShift',
    },
    // Both keys held together only — a quick double tap does nothing.
    {
        value: 'BothCommand',
        label: '⌘ + ⌘',
        together: true,
        hintKey: 'settings.appshots.hintBothCommand',
    },
    {
        value: 'BothOption',
        label: '⌥ + ⌥',
        together: true,
        hintKey: 'settings.appshots.hintBothOption',
    },
    {
        value: 'BothShift',
        label: '⇧ + ⇧',
        together: true,
        hintKey: 'settings.appshots.hintBothShift',
    },
];

function hotkeyLabel(opt: (typeof HOTKEY_OPTIONS)[number]): string {
    return opt.together ? `${opt.label} ${i18n.t('settings.appshots.togetherOnly')}` : opt.label;
}

interface Props {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function AppshotsSettings({ settings, onUpdate }: Props) {
    const [state, setState] = useState<AppshotState | null>(null);
    // Pending value picked in the dropdown — used for optimistic UI so the
    // label flips immediately and the spinner doesn't sit there blocking
    // the whole interaction during the (one-time) Swift daemon cold-start.
    const [pending, setPending] = useState<Hotkey | null | undefined>(undefined);
    const [warmingDaemon, setWarmingDaemon] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const prewarmedRef = useRef(false);

    const refresh = useCallback(async () => {
        if (!window.appshots) return;
        try {
            const s = (await window.appshots.getState()) as AppshotState;
            setState(s);
            if (s.error?.message) {
                setError(s.error.message);
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        }
    }, []);

    // Mount: read current state immediately + prewarm the Swift daemon so
    // the first user-triggered setHotkey doesn't pay the cold-start cost.
    useEffect(() => {
        void refresh();
        if (prewarmedRef.current || !window.appshots?.prewarm) {
            setWarmingDaemon(false);
            return;
        }
        prewarmedRef.current = true;
        let cancelled = false;
        void window.appshots
            .prewarm()
            .then(r => {
                if (cancelled) return;
                if (!r.ok && r.error) {
                    setError(i18n.t('settings.appshots.helperUnreachable', { error: r.error }));
                }
            })
            .finally(() => {
                if (!cancelled) setWarmingDaemon(false);
            });
        return () => {
            cancelled = true;
        };
    }, [refresh]);

    const setHotkey = useCallback(
        async (hk: Hotkey | null) => {
            if (!window.appshots) return;
            // Optimistic: flip the label right away. Reconcile against the
            // real daemon response below.
            setPending(hk);
            setError(null);
            // Persist the user's intent before the daemon round-trip — the
            // UI also self-heals from settings on next mount.
            onUpdate({ appshots: { hotkey: hk, target: settings.appshots?.target ?? 'current' } });
            try {
                const next = (await window.appshots.setHotkey(hk)) as AppshotState;
                setState(next);
                if (next.error?.message) {
                    setError(next.error.message);
                }
            } catch (e) {
                setError(e instanceof Error ? e.message : String(e));
            } finally {
                setPending(undefined);
            }
        },
        [onUpdate, settings.appshots?.target]
    );

    // Defensive: if settings JSON had a stored hotkey but the live state
    // isn't aware (e.g. daemon failed to restore on startup), re-arm once
    // the daemon is warmed.
    useEffect(() => {
        if (warmingDaemon) return;
        const stored = settings.appshots?.hotkey ?? null;
        if (state && stored && state.configuredHotkey !== stored && state.supported && pending === undefined) {
            void window.appshots?.setHotkey(stored).then(s => setState(s as AppshotState));
        }
    }, [settings, state, warmingDaemon, pending]);

    const supported = state?.supported ?? false;
    const current = pending !== undefined ? pending : (state?.configuredHotkey ?? null);
    const currentOption = HOTKEY_OPTIONS.find(o => o.value === current);
    const currentLabel = currentOption ? hotkeyLabel(currentOption) : i18n.t('settings.appshots.none');
    const currentHintKey = HOTKEY_OPTIONS.find(o => o.value === current)?.hintKey ?? null;
    const showSpinner = warmingDaemon || pending !== undefined;

    return (
        <div className="space-y-6">
            {/* Hero */}
            <Card className="p-4 flex items-start gap-3">
                <div className="shrink-0 w-12 h-12 rounded-xl bg-primary/10 text-primary flex items-center justify-center">
                    <Camera size={24} strokeWidth={1.6} />
                </div>
                <div className="min-w-0 flex flex-col gap-1">
                    <div className="text-base leading-tight font-medium text-foreground">{i18n.t('settings.appshots.heroTitle')}</div>
                    <div className="text-sm text-muted-foreground">
                        {i18n.t('settings.appshots.heroDesc1')}
                        <strong>{i18n.t('settings.appshots.heroDescStrong')}</strong>
                        {i18n.t('settings.appshots.heroDesc2')}
                    </div>
                </div>
            </Card>

            {!supported && (
                <Card className="p-4 flex items-start gap-3 border-amber-500/40 bg-amber-500/5">
                    <ShieldAlert size={18} className="shrink-0 mt-0.5 text-amber-600" />
                    <div className="text-sm text-muted-foreground">{i18n.t('settings.appshots.unsupportedNotice')}</div>
                </Card>
            )}

            {/* Hotkey row */}
            <Card className="divide-y divide-border">
                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">{i18n.t('settings.appshots.hotkey')}</div>
                        {currentHintKey != null ? (
                            <div className="text-xs text-muted-foreground">{i18n.t(currentHintKey)}</div>
                        ) : (
                            <div className="text-xs text-muted-foreground">{i18n.t('settings.appshots.noHotkey')}</div>
                        )}
                        {warmingDaemon && <div className="text-xs text-muted-foreground">{i18n.t('settings.appshots.warmingUp')}</div>}
                        {error && (
                            <div className="text-xs text-destructive flex items-center gap-2 flex-wrap">
                                <span>{error}</span>
                                {(state?.error?.code === 'ax_not_granted' || /accessibility/i.test(error)) && (
                                    <Button
                                        variant="link"
                                        size="sm"
                                        className="h-auto p-0 text-xs"
                                        onClick={() => {
                                            void window.accessibility?.openSettings();
                                        }}
                                    >
                                        {i18n.t('settings.appshots.openAccessibilitySettings')}
                                    </Button>
                                )}
                            </div>
                        )}
                    </div>

                    <Select
                        value={current ?? '__none__'}
                        onValueChange={value => {
                            const next = value === '__none__' ? null : (value as Hotkey);
                            if (next !== current) void setHotkey(next);
                        }}
                        disabled={!supported}
                    >
                        <SelectTrigger className="min-w-[120px]">
                            <div className="flex items-center gap-1.5">
                                {showSpinner && <Loader2 size={12} className="animate-spin opacity-60" />}
                                <SelectValue>{currentLabel}</SelectValue>
                            </div>
                        </SelectTrigger>
                        <SelectContent>
                            {HOTKEY_OPTIONS.map(opt => (
                                <SelectItem key={opt.value} value={opt.value} className="focus:bg-muted focus:text-foreground">
                                    {hotkeyLabel(opt)}
                                </SelectItem>
                            ))}
                            <SelectItem value="__none__" className="focus:bg-muted focus:text-foreground">
                                {i18n.t('settings.appshots.none')}
                            </SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">{i18n.t('settings.appshots.whereItLands')}</div>
                        <div className="text-xs text-muted-foreground">
                            <strong>{i18n.t('settings.appshots.currentThread')}</strong>
                            {i18n.t('settings.appshots.whereDesc1')}
                            <strong>{i18n.t('settings.appshots.newThread')}</strong>
                            {i18n.t('settings.appshots.whereDesc2')}
                        </div>
                    </div>
                    <Select
                        value={settings.appshots?.target ?? 'current'}
                        onValueChange={value => {
                            onUpdate({
                                appshots: {
                                    hotkey: settings.appshots?.hotkey ?? null,
                                    target: value as 'new' | 'current',
                                },
                            });
                        }}
                    >
                        <SelectTrigger className="min-w-[160px]">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            <SelectItem value="new" className="focus:bg-muted focus:text-foreground">
                                {i18n.t('settings.appshots.newThread')}
                            </SelectItem>
                            <SelectItem value="current" className="focus:bg-muted focus:text-foreground">
                                {i18n.t('settings.appshots.currentThread')}
                            </SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">{i18n.t('settings.appshots.testIt')}</div>
                        <div className="text-xs text-muted-foreground">{i18n.t('settings.appshots.testItDesc')}</div>
                    </div>
                    <Button
                        variant="outline"
                        disabled={!supported}
                        onClick={async () => {
                            try {
                                await window.appshots?.captureNow();
                            } catch (e) {
                                setError(e instanceof Error ? e.message : String(e));
                            }
                        }}
                    >
                        {i18n.t('settings.appshots.captureNow')}
                    </Button>
                </div>
            </Card>
        </div>
    );
}

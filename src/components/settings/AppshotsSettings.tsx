import { useEffect, useState, useCallback, useRef } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Camera, ShieldAlert, Loader2 } from 'lucide-react';
import type { AppSettings } from '@/types';

type Hotkey = 'DoubleCommand' | 'DoubleOption' | 'DoubleShift';

interface AppshotState {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: Hotkey | null;
    isActive: boolean;
    error?: { code: string; message: string } | null;
}

const HOTKEY_OPTIONS: Array<{ value: Hotkey; label: string; hint: string }> = [
    {
        value: 'DoubleCommand',
        label: '⌘ + ⌘',
        hint: 'Press both ⌘ keys together — or quickly tap ⌘ twice',
    },
    {
        value: 'DoubleOption',
        label: '⌥ + ⌥',
        hint: 'Press both ⌥ keys together — or quickly tap ⌥ twice',
    },
    {
        value: 'DoubleShift',
        label: '⇧ + ⇧',
        hint: 'Press both ⇧ keys together — or quickly tap ⇧ twice',
    },
];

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
                    setError(`Computer Use helper unreachable: ${r.error}`);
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
    const currentLabel = HOTKEY_OPTIONS.find(o => o.value === current)?.label ?? 'None';
    const currentHint = HOTKEY_OPTIONS.find(o => o.value === current)?.hint ?? null;
    const showSpinner = warmingDaemon || pending !== undefined;

    return (
        <div className="space-y-6 max-w-3xl">
            {/* Hero */}
            <Card className="p-4 flex items-start gap-3">
                <div className="shrink-0 w-12 h-12 rounded-xl bg-primary/10 text-primary flex items-center justify-center">
                    <Camera size={24} strokeWidth={1.6} />
                </div>
                <div className="min-w-0 flex flex-col gap-1">
                    <div className="text-base leading-tight font-medium text-foreground">Take an appshot to show Alma your frontmost window</div>
                    <div className="text-sm text-muted-foreground">
                        Appshots capture your frontmost window — both the visible pixels and the accessibility text outline — and attach it to the chat
                        composer. From any app, either <strong>press the two ⌘ keys together</strong> or quickly tap the modifier twice. Alma comes forward with
                        the snapshot already attached; the AX text rides invisibly into the message so the model sees the full window context.
                    </div>
                </div>
            </Card>

            {!supported && (
                <Card className="p-4 flex items-start gap-3 border-amber-500/40 bg-amber-500/5">
                    <ShieldAlert size={18} className="shrink-0 mt-0.5 text-amber-600" />
                    <div className="text-sm text-muted-foreground">
                        Appshots requires macOS and the Alma Computer Use helper with Accessibility + Screen Recording permissions. Grant them in the Computer
                        Use settings, then come back here to arm the hotkey.
                    </div>
                </Card>
            )}

            {/* Hotkey row */}
            <Card className="divide-y divide-border">
                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">Hotkey</div>
                        {currentHint != null ? (
                            <div className="text-xs text-muted-foreground">{currentHint}</div>
                        ) : (
                            <div className="text-xs text-muted-foreground">No hotkey configured — Appshots is off.</div>
                        )}
                        {warmingDaemon && <div className="text-xs text-muted-foreground">Warming up Computer Use helper…</div>}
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
                                        Open Accessibility settings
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
                                    {opt.label}
                                </SelectItem>
                            ))}
                            <SelectItem value="__none__" className="focus:bg-muted focus:text-foreground">
                                None
                            </SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">Where it lands</div>
                        <div className="text-xs text-muted-foreground">
                            <strong>Current thread</strong> (default) drops the appshot into whichever chat is already open, so you can keep the conversation
                            going about the window you're inspecting. <strong>New thread</strong> always opens a fresh chat for the appshot — Codex-style
                            dedicated hotkey-window behaviour.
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
                                New thread
                            </SelectItem>
                            <SelectItem value="current" className="focus:bg-muted focus:text-foreground">
                                Current thread
                            </SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                <div className="flex items-start justify-between gap-4 p-4">
                    <div className="flex flex-col gap-1 min-w-0">
                        <div className="text-sm font-medium">Test it</div>
                        <div className="text-xs text-muted-foreground">
                            Trigger a capture of whatever Alma thinks is the user's frontmost window, ignoring the hotkey. Useful for verifying permissions.
                        </div>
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
                        Capture now
                    </Button>
                </div>
            </Card>
        </div>
    );
}

import { useEffect, useState, useCallback } from 'react';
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
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Initial state + refresh after any change.
    const refresh = useCallback(async () => {
        if (!window.appshots) return;
        try {
            const s = await window.appshots.getState();
            setState(s);
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        }
    }, []);

    useEffect(() => {
        void refresh();
    }, [refresh]);

    const setHotkey = useCallback(
        async (hk: Hotkey | null) => {
            if (!window.appshots) return;
            setBusy(true);
            setError(null);
            try {
                const next = await window.appshots.setHotkey(hk);
                setState(next);
                // Persist into AppSettings JSON so it survives restarts.
                onUpdate({ appshots: { hotkey: hk } });
            } catch (e) {
                setError(e instanceof Error ? e.message : String(e));
            } finally {
                setBusy(false);
            }
        },
        [onUpdate]
    );

    // Defensive: if settings JSON had a stored hotkey but the live state
    // isn't aware (e.g. service failed to restore on startup), re-arm.
    useEffect(() => {
        const stored = settings.appshots?.hotkey ?? null;
        if (state && stored && state.configuredHotkey !== stored && state.supported) {
            void window.appshots?.setHotkey(stored).then(refresh);
        }
    }, [settings, state, refresh]);

    const supported = state?.supported ?? false;
    const current = state?.configuredHotkey ?? null;
    const currentLabel = HOTKEY_OPTIONS.find(o => o.value === current)?.label ?? 'None';
    const currentHint = HOTKEY_OPTIONS.find(o => o.value === current)?.hint ?? null;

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
                        {error && <div className="text-xs text-destructive">{error}</div>}
                    </div>

                    <Select
                        value={current ?? '__none__'}
                        onValueChange={value => {
                            const next = value === '__none__' ? null : (value as Hotkey);
                            if (next !== current) void setHotkey(next);
                        }}
                        disabled={!supported || busy}
                    >
                        <SelectTrigger className="min-w-[120px]">
                            {busy ? <Loader2 size={14} className="animate-spin" /> : <SelectValue>{currentLabel}</SelectValue>}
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
                        <div className="text-sm font-medium">Test it</div>
                        <div className="text-xs text-muted-foreground">
                            Trigger a capture of whatever Alma thinks is the user's frontmost window, ignoring the hotkey. Useful for verifying permissions.
                        </div>
                    </div>
                    <Button
                        variant="outline"
                        disabled={!supported || busy}
                        onClick={async () => {
                            setBusy(true);
                            try {
                                await window.appshots?.captureNow();
                            } finally {
                                setBusy(false);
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

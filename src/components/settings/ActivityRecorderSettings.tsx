import { useState, useEffect, useCallback } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { NumberField as NumberInput } from '@/components/ui/number-field';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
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
import type { AppSettings } from '@/types';
import { activityRecorderApi, type ActivityRecorderStatus, type ActivityPermissions, type ActivitySession } from '@/services/activityRecorderApiClient';
import { Activity, ShieldCheck, ShieldAlert, Zap, Database, Clock, Trash2, ExternalLink, Loader2, RefreshCw, FileText, Focus, Lock } from 'lucide-react';

function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function formatDurationMin(ms: number): string {
    const mins = Math.round(ms / 60_000);
    if (mins < 60) return `${mins}m`;
    const h = Math.floor(mins / 60);
    const m = mins % 60;
    return `${h}h ${m}m`;
}

function formatRelative(ts: number): string {
    const diff = Date.now() - ts;
    if (diff < 60_000) return i18n.t('settings.activityRecorder.justNow');
    if (diff < 3600_000) return i18n.t('settings.activityRecorder.minutesAgo', { n: Math.round(diff / 60_000) });
    if (diff < 86400_000) return i18n.t('settings.activityRecorder.hoursAgo', { n: Math.round(diff / 3_600_000) });
    return i18n.t('settings.activityRecorder.daysAgo', { n: Math.round(diff / 86_400_000) });
}

interface Props {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ActivityRecorderSettings({ settings, onUpdate }: Props) {
    const cfg = settings.activityRecorder;
    const enabled = !!cfg?.enabled;

    const [isToggling, setIsToggling] = useState(false);
    const [toggleError, setToggleError] = useState<string | null>(null);
    const [confirmClear, setConfirmClear] = useState(false);
    const [isClearing, setIsClearing] = useState(false);

    // Status (poll every 5s while tab open so recording indicator stays fresh)
    const { data: status, mutate: refreshStatus } = useSWR<ActivityRecorderStatus>('activity-recorder:status', () => activityRecorderApi.getStatus(), {
        revalidateOnFocus: false,
        refreshInterval: 5000,
    });

    // Permissions (macOS-only meaningful values)
    const { data: perms, mutate: refreshPerms } = useSWR<ActivityPermissions>('activity-recorder:permissions', () => activityRecorderApi.getPermissions(), {
        revalidateOnFocus: false,
    });

    // Recent sessions (for a lightweight preview)
    const { data: sessionsData, mutate: refreshSessions } = useSWR<{ sessions: ActivitySession[] }>(
        enabled ? ['activity-recorder:sessions', 8] : null,
        () => activityRecorderApi.listSessions({ limit: 8 }),
        { revalidateOnFocus: false, refreshInterval: 10_000 }
    );

    const sessions = sessionsData?.sessions ?? [];

    // Helpers
    const updateActivity = useCallback(
        (partial: Partial<NonNullable<AppSettings['activityRecorder']>>) => {
            const merged: NonNullable<AppSettings['activityRecorder']> = {
                ...(cfg ?? defaultActivitySettings()),
                ...partial,
            };
            onUpdate({ activityRecorder: merged });
            // Push config through to the recorder live — no restart required for most fields
            activityRecorderApi
                .updateConfig(partial as Partial<NonNullable<AppSettings['activityRecorder']>>)
                .catch(err => console.error('[ActivityRecorderSettings] updateConfig failed:', err));
        },
        [cfg, onUpdate]
    );

    const handleToggle = useCallback(
        async (next: boolean) => {
            setIsToggling(true);
            setToggleError(null);
            try {
                updateActivity({ enabled: next });
                if (next) {
                    await activityRecorderApi.start();
                } else {
                    await activityRecorderApi.stop();
                }
                await Promise.all([refreshStatus(), refreshPerms()]);
            } catch (err) {
                setToggleError(err instanceof Error ? err.message : String(err));
            } finally {
                setIsToggling(false);
            }
        },
        [updateActivity, refreshStatus, refreshPerms]
    );

    const handleClearAll = useCallback(async () => {
        setIsClearing(true);
        try {
            const list = await activityRecorderApi.listSessions({ limit: 10_000 });
            // Delete sequentially (small batches) — backend cascade-deletes events/snapshots/ocr
            for (const s of list.sessions) {
                try {
                    await activityRecorderApi.deleteSession(s.id);
                } catch {
                    /* continue */
                }
            }
            await Promise.all([refreshStatus(), refreshSessions()]);
        } finally {
            setIsClearing(false);
            setConfirmClear(false);
        }
    }, [refreshStatus, refreshSessions]);

    useEffect(() => {
        // Ensure defaults exist so the UI has something to render / bind to.
        if (!cfg) {
            onUpdate({ activityRecorder: defaultActivitySettings() });
        }
    }, [cfg, onUpdate]);

    const running = !!status?.running;
    const totalBytes = status?.totalBytes ?? 0;
    const maxBytes = cfg?.maxStorageBytes ?? 10 * 1024 * 1024 * 1024;
    const storagePct = Math.min(100, Math.round((totalBytes / maxBytes) * 100));
    const screenLocked = !!status?.screenLocked;

    return (
        <div className="flex flex-col gap-4">
            {/* Hero: enable toggle + status */}
            <Card className="p-4">
                <div className="flex items-start justify-between gap-4">
                    <div className="flex-1">
                        <div className="flex items-center gap-2">
                            <Activity size={18} strokeWidth={1.7} />
                            <h3 className="text-base font-semibold">{i18n.t('settings.activityRecorder.title')}</h3>
                            {running && (
                                <span className="inline-flex items-center gap-1 rounded-full bg-red-500/10 px-2 py-0.5 text-xs text-red-600 dark:text-red-400">
                                    <span className="size-1.5 rounded-full bg-red-500 animate-pulse" />
                                    {i18n.t('settings.activityRecorder.recording')}
                                </span>
                            )}
                            {screenLocked && (
                                <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/10 px-2 py-0.5 text-xs text-amber-600 dark:text-amber-400">
                                    <Lock size={11} />
                                    {i18n.t('settings.activityRecorder.screenLocked')}
                                </span>
                            )}
                        </div>
                        <p className="mt-1 text-sm text-muted-foreground">{i18n.t('settings.activityRecorder.desc')}</p>
                    </div>
                    <div className="flex items-center gap-2">
                        {isToggling && <Loader2 size={16} className="animate-spin text-muted-foreground" />}
                        <Switch checked={enabled} onCheckedChange={handleToggle} disabled={isToggling} />
                    </div>
                </div>
                {toggleError && <p className="mt-2 text-xs text-red-600 dark:text-red-400">{toggleError}</p>}

                {enabled && (
                    <div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
                        <Stat label={i18n.t('settings.activityRecorder.statSessions')} value={String(status?.sessionCount ?? 0)} icon={<Clock size={14} />} />
                        <Stat label={i18n.t('settings.activityRecorder.statSnapshots')} value={formatBytes(totalBytes)} icon={<Database size={14} />} />
                        <Stat
                            label={i18n.t('settings.activityRecorder.statCurrentSession')}
                            value={status?.currentSessionId ? i18n.t('settings.activityRecorder.active') : i18n.t('settings.activityRecorder.idle')}
                            icon={<Zap size={14} />}
                        />
                        <Stat label={i18n.t('settings.activityRecorder.statFrontApp')} value={status?.frontmost?.appName ?? '—'} icon={<Focus size={14} />} />
                    </div>
                )}

                {enabled && (
                    <div className="mt-3">
                        <div className="mb-1 flex items-center justify-between text-xs text-muted-foreground">
                            <span>
                                {i18n.t('settings.activityRecorder.storageUsedLabel')}{' '}
                                <span className="font-medium text-foreground">{formatBytes(totalBytes)}</span>{' '}
                                {i18n.t('settings.activityRecorder.storageUsedOf', { max: formatBytes(maxBytes), pct: storagePct })}
                            </span>
                            <span className="text-[11px]">{i18n.t('settings.activityRecorder.autoDeleteHint')}</span>
                        </div>
                        <div className="h-2 overflow-hidden rounded-full bg-muted">
                            <div className="h-full rounded-full bg-blue-500 transition-all" style={{ width: `${storagePct}%` }} />
                        </div>
                    </div>
                )}
            </Card>

            {/* Permissions (macOS) */}
            {perms?.platform === 'darwin' && (
                <Card className="p-4">
                    <div className="flex items-center justify-between">
                        <h4 className="flex items-center gap-2 text-sm font-semibold">
                            <ShieldCheck size={16} strokeWidth={1.7} />
                            {i18n.t('settings.activityRecorder.macosPermissions')}
                        </h4>
                        <Button size="sm" variant="ghost" onClick={() => refreshPerms()}>
                            <RefreshCw size={14} />
                        </Button>
                    </div>
                    <div className="mt-3 space-y-2">
                        <PermissionRow
                            label={i18n.t('settings.activityRecorder.screenRecording')}
                            granted={perms.screenRecording === 'granted'}
                            detail={perms.screenRecording}
                            onOpen={() => activityRecorderApi.openPermissionPrefs('screen').then(() => refreshPerms())}
                        />
                        <PermissionRow
                            label={i18n.t('settings.activityRecorder.accessibilityLabel')}
                            granted={perms.accessibility}
                            detail={perms.accessibility ? i18n.t('settings.activityRecorder.granted') : i18n.t('settings.activityRecorder.notGranted')}
                            onOpen={() => activityRecorderApi.openPermissionPrefs('accessibility').then(() => refreshPerms())}
                        />
                    </div>
                </Card>
            )}

            {/* Capture config */}
            <Card className="p-4">
                <h4 className="flex items-center gap-2 text-sm font-semibold">
                    <Zap size={16} strokeWidth={1.7} />
                    {i18n.t('settings.activityRecorder.captureSection')}
                </h4>
                <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <NumberField
                        label={i18n.t('settings.activityRecorder.snapshotDebounceLabel')}
                        hint={i18n.t('settings.activityRecorder.snapshotDebounceHint')}
                        value={cfg?.snapshotDebounceMs ?? 4000}
                        onChange={n => updateActivity({ snapshotDebounceMs: n })}
                        min={3000}
                        max={30_000}
                        step={100}
                        disabled={!enabled}
                    />
                    <NumberField
                        label={i18n.t('settings.activityRecorder.heartbeatIntervalLabel')}
                        hint={i18n.t('settings.activityRecorder.heartbeatIntervalHint')}
                        value={cfg?.heartbeatIntervalMs ?? 120_000}
                        onChange={n => updateActivity({ heartbeatIntervalMs: n })}
                        min={60_000}
                        max={300_000}
                        step={1000}
                        disabled={!enabled}
                    />
                    <NumberField
                        label={i18n.t('settings.activityRecorder.idleThresholdLabel')}
                        hint={i18n.t('settings.activityRecorder.idleThresholdHint')}
                        value={cfg?.idleThresholdMs ?? 30_000}
                        onChange={n => updateActivity({ idleThresholdMs: n })}
                        min={10_000}
                        max={600_000}
                        step={5_000}
                        disabled={!enabled}
                    />
                    <NumberField
                        label={i18n.t('settings.activityRecorder.typingPauseLabel')}
                        hint={i18n.t('settings.activityRecorder.typingPauseHint')}
                        value={cfg?.typingPauseMs ?? 1200}
                        onChange={n => updateActivity({ typingPauseMs: n })}
                        min={800}
                        max={5_000}
                        step={100}
                        disabled={!enabled}
                    />
                    <NumberField
                        label={i18n.t('settings.activityRecorder.visualPollLabel')}
                        hint={i18n.t('settings.activityRecorder.visualPollHint')}
                        value={cfg?.visualCheckIntervalMs ?? 12000}
                        onChange={n => updateActivity({ visualCheckIntervalMs: n })}
                        min={0}
                        max={30_000}
                        step={500}
                        disabled={!enabled}
                    />
                    <NumberField
                        label={i18n.t('settings.activityRecorder.jpegQualityLabel')}
                        hint={i18n.t('settings.activityRecorder.jpegQualityHint')}
                        value={cfg?.jpegQuality ?? 55}
                        onChange={n => updateActivity({ jpegQuality: n })}
                        min={30}
                        max={95}
                        step={5}
                        disabled={!enabled}
                    />
                </div>
            </Card>

            {/* OCR + input monitor */}
            <Card className="p-4">
                <h4 className="flex items-center gap-2 text-sm font-semibold">
                    <FileText size={16} strokeWidth={1.7} />
                    {i18n.t('settings.activityRecorder.ocrInputSection')}
                </h4>
                <div className="mt-3 flex items-center justify-between">
                    <div>
                        <label className="text-sm">{i18n.t('settings.activityRecorder.runOcrLabel')}</label>
                        <p className="text-xs text-muted-foreground">{i18n.t('settings.activityRecorder.runOcrHint')}</p>
                    </div>
                    <Switch checked={cfg?.enableOcr ?? true} onCheckedChange={v => updateActivity({ enableOcr: v })} disabled={!enabled} />
                </div>
                <div className="mt-3 flex items-center justify-between">
                    <div>
                        <label className="text-sm">{i18n.t('settings.activityRecorder.inputMonitorLabel')}</label>
                        <p className="text-xs text-muted-foreground">{i18n.t('settings.activityRecorder.inputMonitorHint')}</p>
                    </div>
                    <Switch checked={cfg?.enableInputMonitor ?? true} onCheckedChange={v => updateActivity({ enableInputMonitor: v })} disabled={!enabled} />
                </div>
                <div className="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div className="sm:col-span-2">
                        <label className="text-xs font-medium text-muted-foreground">{i18n.t('settings.activityRecorder.ocrLanguagesLabel')}</label>
                        <Input
                            className="mt-1"
                            placeholder="en-US, zh-Hans, zh-Hant, ja"
                            value={(cfg?.ocrLanguages ?? []).join(', ')}
                            onChange={e =>
                                updateActivity({
                                    ocrLanguages: e.target.value
                                        .split(',')
                                        .map(s => s.trim())
                                        .filter(Boolean),
                                })
                            }
                            disabled={!enabled}
                        />
                    </div>
                    <NumberField
                        label={i18n.t('settings.activityRecorder.ocrEveryNLabel')}
                        hint={i18n.t('settings.activityRecorder.ocrEveryNHint')}
                        value={cfg?.ocrEveryN ?? 3}
                        onChange={n => updateActivity({ ocrEveryN: Math.max(1, Math.round(n)) })}
                        min={1}
                        max={20}
                        step={1}
                        disabled={!enabled}
                    />
                </div>
            </Card>

            {/* Privacy: sensitive apps */}
            <Card className="p-4">
                <h4 className="flex items-center gap-2 text-sm font-semibold">
                    <ShieldAlert size={16} strokeWidth={1.7} />
                    {i18n.t('settings.activityRecorder.sensitiveAppsSection')}
                </h4>
                <p className="mt-1 text-xs text-muted-foreground">{i18n.t('settings.activityRecorder.sensitiveAppsHint')}</p>
                <Textarea
                    className="mt-2 font-mono text-xs"
                    rows={4}
                    value={(cfg?.sensitiveApps ?? []).join('\n')}
                    onChange={e =>
                        updateActivity({
                            sensitiveApps: e.target.value
                                .split(/\r?\n/)
                                .map(s => s.trim())
                                .filter(Boolean),
                        })
                    }
                    disabled={!enabled}
                    placeholder={'com.apple.keychainaccess\ncom.apple.Passwords\ncom.bitwarden.desktop'}
                />
            </Card>

            {/* Storage quota */}
            <Card className="p-4">
                <h4 className="flex items-center gap-2 text-sm font-semibold">
                    <Database size={16} strokeWidth={1.7} />
                    {i18n.t('settings.activityRecorder.storageQuotaSection')}
                </h4>
                <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <NumberField
                        label={i18n.t('settings.activityRecorder.maxStorageLabel')}
                        hint={i18n.t('settings.activityRecorder.maxStorageHint')}
                        value={Math.round((cfg?.maxStorageBytes ?? 10 * 1024 * 1024 * 1024) / (1024 * 1024))}
                        onChange={n => updateActivity({ maxStorageBytes: n * 1024 * 1024 })}
                        min={100}
                        max={200_000}
                        step={100}
                        disabled={!enabled}
                    />
                    <div>
                        <label className="text-xs font-medium text-muted-foreground">{i18n.t('settings.activityRecorder.outputDirectory')}</label>
                        <Input className="mt-1 font-mono text-xs" value={cfg?.outputDir ?? status?.outputDir ?? ''} readOnly />
                    </div>
                </div>
                <p className="mt-2 text-[11px] text-muted-foreground/80">{i18n.t('settings.activityRecorder.tieringHint')}</p>
            </Card>

            {/* Recent sessions preview */}
            {enabled && sessions.length > 0 && (
                <Card className="p-4">
                    <div className="flex items-center justify-between">
                        <h4 className="flex items-center gap-2 text-sm font-semibold">
                            <Clock size={16} strokeWidth={1.7} />
                            {i18n.t('settings.activityRecorder.recentSessions')}
                        </h4>
                        <Button size="sm" variant="ghost" onClick={() => refreshSessions()}>
                            <RefreshCw size={14} />
                        </Button>
                    </div>
                    <div className="mt-3 space-y-2">
                        {sessions.map(s => (
                            <div key={s.id} className="flex items-start justify-between gap-3 rounded-md border border-border/60 p-2 text-xs">
                                <div className="flex-1 min-w-0">
                                    <div className="font-medium truncate">
                                        {s.analysisTitle || s.appNames.join(', ') || i18n.t('settings.activityRecorder.sessionFallback')}
                                    </div>
                                    <div className="mt-0.5 text-muted-foreground truncate">
                                        {i18n.t('settings.activityRecorder.sessionMeta', {
                                            when: formatRelative(s.startedAt),
                                            duration: s.durationMs ? formatDurationMin(s.durationMs) : i18n.t('settings.activityRecorder.active'),
                                            snapshots: s.snapshotCount,
                                            events: s.eventCount,
                                        })}
                                    </div>
                                    {s.analysisDescription && <div className="mt-0.5 text-muted-foreground/80 line-clamp-2">{s.analysisDescription}</div>}
                                </div>
                            </div>
                        ))}
                    </div>
                </Card>
            )}

            {/* Danger zone */}
            <Card className="p-4 border-destructive/30">
                <h4 className="flex items-center gap-2 text-sm font-semibold text-destructive">
                    <Trash2 size={16} strokeWidth={1.7} />
                    {i18n.t('settings.activityRecorder.dangerZone')}
                </h4>
                <p className="mt-1 text-xs text-muted-foreground">{i18n.t('settings.activityRecorder.dangerZoneHint')}</p>
                <Button
                    size="sm"
                    variant="outline"
                    className="mt-3 border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                    onClick={() => setConfirmClear(true)}
                    disabled={isClearing || !status || status.sessionCount === 0}
                >
                    {isClearing ? <Loader2 size={14} className="animate-spin" /> : <Trash2 size={14} />}
                    <span className="ml-1">{i18n.t('settings.activityRecorder.clearAllData')}</span>
                </Button>
            </Card>

            <AlertDialog open={confirmClear} onOpenChange={setConfirmClear}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{i18n.t('settings.activityRecorder.deleteAllTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>
                            {i18n.t('settings.activityRecorder.deleteAllDesc', { count: status?.sessionCount ?? 0 })}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{i18n.t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleClearAll}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {i18n.t('settings.activityRecorder.deleteEverything')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {running && <p className="text-xs text-muted-foreground">{i18n.t('settings.activityRecorder.runningFooter')}</p>}
        </div>
    );
}

// ── Small presentational helpers ─────────────────────────────

function Stat({ label, value, icon }: { label: string; value: string; icon?: React.ReactNode }) {
    return (
        <div className="rounded-md border border-border/60 p-2">
            <div className="flex items-center gap-1 text-xs text-muted-foreground">
                {icon}
                <span>{label}</span>
            </div>
            <div className="mt-0.5 truncate text-sm font-medium">{value}</div>
        </div>
    );
}

function NumberField({
    label,
    hint,
    value,
    onChange,
    min,
    max,
    step = 1,
    disabled,
}: {
    label: string;
    hint?: string;
    value: number;
    onChange: (n: number) => void;
    min?: number;
    max?: number;
    step?: number;
    disabled?: boolean;
}) {
    return (
        <div>
            <label className="text-xs font-medium text-muted-foreground">{label}</label>
            <NumberInput
                className="mt-1"
                integer={step === undefined || Number.isInteger(step)}
                value={value}
                min={min}
                max={max}
                step={step}
                disabled={disabled}
                onValueChange={onChange}
            />
            {hint && <p className="mt-0.5 text-[11px] text-muted-foreground/80">{hint}</p>}
        </div>
    );
}

function PermissionRow({ label, granted, detail, onOpen }: { label: string; granted: boolean; detail: string; onOpen: () => void }) {
    return (
        <div className="flex items-center justify-between rounded-md border border-border/60 p-2 text-sm">
            <div className="flex items-center gap-2">
                {granted ? <ShieldCheck size={15} className="text-emerald-500" /> : <ShieldAlert size={15} className="text-amber-500" />}
                <span>{label}</span>
                <span className="text-xs text-muted-foreground">({detail})</span>
            </div>
            {!granted && (
                <Button size="sm" variant="ghost" onClick={onOpen}>
                    <ExternalLink size={13} />
                    <span className="ml-1">{i18n.t('settings.activityRecorder.openSystemSettings')}</span>
                </Button>
            )}
        </div>
    );
}

function defaultActivitySettings(): NonNullable<AppSettings['activityRecorder']> {
    return {
        enabled: true,
        snapshotDebounceMs: 4000,
        heartbeatIntervalMs: 120_000,
        idleThresholdMs: 30_000,
        typingPauseMs: 1200,
        visualCheckIntervalMs: 12_000,
        histogramChangeThreshold: 0.05,
        pixelDiffThreshold: 0.02,
        pixelTolerance: 30,
        enableOcr: true,
        ocrLanguages: ['en-US', 'zh-Hans', 'zh-Hant', 'ja'],
        enableInputMonitor: true,
        sensitiveApps: [
            'com.apple.keychainaccess',
            'com.apple.Passwords',
            'com.1password.1password',
            'com.agilebits.onepassword7',
            'com.bitwarden.desktop',
            'com.lastpass.LastPass',
            'com.dashlane.dashlanephonefinal',
        ],
        maxStorageBytes: 10 * 1024 * 1024 * 1024,
        captureFormat: 'jpg',
        jpegQuality: 55,
        ocrEveryN: 3,
    };
}

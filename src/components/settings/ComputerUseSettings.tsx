import { useState, useCallback } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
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
import { ShieldCheck, ShieldAlert, Cpu, Eye, Lock, Loader2, RefreshCw, Trash2, CheckCircle2, XCircle } from 'lucide-react';

// API base matches the pattern in other settings components.
const API_BASE = typeof window !== 'undefined' && window.location.hostname === 'localhost' ? '' : 'http://localhost:23001';

async function cuFetch<T>(path: string, init?: RequestInit): Promise<T> {
    const res = await fetch(`${API_BASE}${path}`, init);
    if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
    return (await res.json()) as T;
}

interface PermStatus {
    accessibility: boolean;
    screen_recording: boolean;
    /** Health of the focus-steal guard. When it is not armed, actions can pull
     *  the user's frontmost window and key focus away — the guard used to fail
     *  silently, so this is surfaced rather than left to be discovered. */
    focus_guard?: { armed: boolean; arm_failures: number };
}

interface PingStatus {
    pong: boolean;
    version: string;
    uptime_s: number;
}

interface Approval {
    bundleId: string;
    appName: string | null;
    approvedAt: string | null;
    revokedAt: string | null;
    useCount: number;
    lastUsedAt: string | null;
}

interface HelperStatus {
    available: boolean;
    helper_path: string | null;
    platform: string;
}

function formatRelative(isoOrNull: string | null): string {
    if (!isoOrNull) return i18n.t('settings.computerUse.never');
    const t = new Date(isoOrNull).getTime();
    const diff = Date.now() - t;
    if (diff < 60_000) return i18n.t('settings.computerUse.justNow');
    if (diff < 3_600_000) return i18n.t('settings.computerUse.minutesAgo', { n: Math.round(diff / 60_000) });
    if (diff < 86_400_000) return i18n.t('settings.computerUse.hoursAgo', { n: Math.round(diff / 3_600_000) });
    return i18n.t('settings.computerUse.daysAgo', { n: Math.round(diff / 86_400_000) });
}

interface Props {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ComputerUseSettings({ settings, onUpdate }: Props) {
    const strict = (settings as unknown as Record<string, unknown>).computerUseStrictApproval === true;
    const logging = (settings as unknown as Record<string, unknown>).computerUseActionLogging === true;
    // Unset means on — the panel is how you watch the agent work.
    const pipEnabled = settings.computerUsePipEnabled !== false;

    const { data: helper, mutate: refreshHelper } = useSWR<HelperStatus>('cu:status', () => cuFetch('/api/computer-use/status'), {
        revalidateOnFocus: false,
    });
    const { data: perms, mutate: refreshPerms } = useSWR<PermStatus>(
        helper?.available ? 'cu:permissions' : null,
        () => cuFetch<PermStatus>('/api/computer-use/permissions'),
        { revalidateOnFocus: false }
    );
    const { data: ping, mutate: refreshPing } = useSWR<PingStatus>(helper?.available ? 'cu:ping' : null, () => cuFetch<PingStatus>('/api/computer-use/ping'), {
        revalidateOnFocus: false,
        refreshInterval: 15_000,
    });
    const { data: approvalsData, mutate: refreshApprovals } = useSWR<{ approvals: Approval[] }>('cu:approvals', () =>
        cuFetch<{ approvals: Approval[] }>('/api/computer-use/approvals')
    );
    const approvals = approvalsData?.approvals ?? [];

    const [granting, setGranting] = useState(false);
    const [confirmRevoke, setConfirmRevoke] = useState<string | null>(null);
    const [testBusy, setTestBusy] = useState(false);
    const [testResult, setTestResult] = useState<string | null>(null);

    const grantAX = useCallback(async () => {
        setGranting(true);
        try {
            await cuFetch('/api/computer-use/grant', { method: 'POST' });
            // Give the user a beat to react to the macOS dialog, then poll.
            setTimeout(() => {
                refreshPerms();
            }, 2500);
        } catch {
            /* ignore */
        } finally {
            setGranting(false);
        }
    }, [refreshPerms]);

    const revoke = useCallback(
        async (bundleId: string) => {
            await cuFetch(`/api/computer-use/approvals/${encodeURIComponent(bundleId)}`, { method: 'DELETE' });
            await refreshApprovals();
            setConfirmRevoke(null);
        },
        [refreshApprovals]
    );

    const runTest = useCallback(async () => {
        setTestBusy(true);
        setTestResult(null);
        try {
            const s = await cuFetch<HelperStatus>('/api/computer-use/status');
            if (!s.available) {
                setTestResult(i18n.t('settings.computerUse.helperNotFound'));
                return;
            }
            const p = await cuFetch<PingStatus>('/api/computer-use/ping');
            const perm = await cuFetch<PermStatus>('/api/computer-use/permissions');
            const bits: string[] = [i18n.t('settings.computerUse.helperAlive', { version: p.version, uptime: p.uptime_s })];
            bits.push(perm.accessibility ? i18n.t('settings.computerUse.axGranted') : i18n.t('settings.computerUse.axMissing'));
            bits.push(perm.screen_recording ? i18n.t('settings.computerUse.srGranted') : i18n.t('settings.computerUse.srMissing'));
            setTestResult(bits.join('\n'));
        } catch (e) {
            setTestResult(`✗ ${e instanceof Error ? e.message : String(e)}`);
        } finally {
            setTestBusy(false);
        }
    }, []);

    return (
        <div className="space-y-4">
            <Card className="p-4 space-y-4">
                <div className="flex items-center gap-2">
                    <Cpu className="size-4 text-muted-foreground" />
                    <h3 className="font-medium">{i18n.t('settings.computerUse.title')}</h3>
                </div>
                <p className="text-sm text-muted-foreground">
                    {i18n.t('settings.computerUse.desc1')}
                    <code className="text-xs">Alma Computer Use.app</code>
                    {i18n.t('settings.computerUse.desc2')}
                </p>

                {/* Helper status */}
                <div className="space-y-2">
                    <div className="text-xs font-medium uppercase text-muted-foreground">{i18n.t('settings.computerUse.helperSection')}</div>
                    <div className="flex items-center justify-between rounded-md border border-border/60 bg-muted/30 px-3 py-2 text-sm">
                        <div className="flex items-center gap-2">
                            {helper?.available ? <CheckCircle2 className="size-4 text-green-500" /> : <XCircle className="size-4 text-destructive" />}
                            <span className="font-mono text-xs">{helper?.helper_path ?? i18n.t('settings.computerUse.helperPathMissing')}</span>
                        </div>
                        {ping && <span className="text-xs text-muted-foreground">v{ping.version}</span>}
                    </div>
                </div>

                {/* Permissions */}
                <div className="space-y-2">
                    <div className="text-xs font-medium uppercase text-muted-foreground">{i18n.t('settings.computerUse.permissionsSection')}</div>
                    <div className="grid grid-cols-2 gap-2">
                        <PermRow label={i18n.t('settings.computerUse.accessibility')} ok={perms?.accessibility === true} />
                        <PermRow label={i18n.t('settings.computerUse.screenRecording')} ok={perms?.screen_recording === true} />
                    </div>
                    {/* Only shown once it has actually failed: before the first
                        action the guard is simply not armed yet, which is normal
                        and must not look like a problem. */}
                    {(perms?.focus_guard?.arm_failures ?? 0) > 0 && (
                        <div className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                            <ShieldAlert className="mt-0.5 size-3.5 shrink-0" />
                            <div className="space-y-0.5">
                                <div className="font-medium">{i18n.t('settings.computerUse.focusGuardTitle')}</div>
                                <div className="text-destructive/90">{i18n.t('settings.computerUse.focusGuardBody')}</div>
                            </div>
                        </div>
                    )}
                    <div className="flex items-center gap-2 pt-1">
                        <Button size="sm" variant="outline" onClick={grantAX} disabled={granting}>
                            {granting ? <Loader2 className="size-3.5 animate-spin mr-1.5" /> : <ShieldCheck className="size-3.5 mr-1.5" />}
                            {i18n.t('settings.computerUse.triggerAxDialog')}
                        </Button>
                        <Button
                            size="sm"
                            variant="outline"
                            onClick={() => {
                                refreshPerms();
                                refreshPing();
                                refreshHelper();
                            }}
                        >
                            <RefreshCw className="size-3.5 mr-1.5" /> {i18n.t('common.refresh')}
                        </Button>
                        <Button size="sm" variant="outline" onClick={runTest} disabled={testBusy}>
                            {testBusy ? <Loader2 className="size-3.5 animate-spin mr-1.5" /> : <Eye className="size-3.5 mr-1.5" />}
                            {i18n.t('settings.computerUse.testMySetup')}
                        </Button>
                    </div>
                    {testResult && (
                        <pre className="whitespace-pre-wrap rounded-md border border-border/60 bg-muted/30 px-3 py-2 text-xs text-foreground">{testResult}</pre>
                    )}
                </div>

                {/* Toggles */}
                <div className="space-y-3">
                    <ToggleRow
                        icon={<Lock className="size-3.5" />}
                        title={i18n.t('settings.computerUse.strictTitle')}
                        desc={i18n.t('settings.computerUse.strictDesc')}
                        checked={strict}
                        onChange={v => onUpdate({ computerUseStrictApproval: v } as unknown as Partial<AppSettings>)}
                    />
                    <ToggleRow
                        icon={<ShieldAlert className="size-3.5" />}
                        title={i18n.t('settings.computerUse.actionLogTitle')}
                        desc={i18n.t('settings.computerUse.actionLogDesc')}
                        checked={logging}
                        onChange={v => onUpdate({ computerUseActionLogging: v } as unknown as Partial<AppSettings>)}
                    />
                    <ToggleRow
                        icon={<Eye className="size-3.5" />}
                        title={i18n.t('settings.computerUse.pipTitle')}
                        desc={i18n.t('settings.computerUse.pipDesc')}
                        checked={pipEnabled}
                        onChange={async v => {
                            onUpdate({ computerUsePipEnabled: v });
                            // Switching off retires the live panel immediately
                            // instead of waiting for the session to idle out.
                            if (!v) {
                                try {
                                    await cuFetch('/api/pip/invalidate', {
                                        method: 'POST',
                                        headers: { 'Content-Type': 'application/json' },
                                        body: JSON.stringify({ id: 'computer:desktop' }),
                                    });
                                } catch {
                                    /* the next action will respect the setting anyway */
                                }
                            }
                        }}
                    />
                </div>
            </Card>

            {/* Approvals table */}
            <Card className="p-4 space-y-3">
                <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                        <ShieldCheck className="size-4 text-muted-foreground" />
                        <h3 className="font-medium">{i18n.t('settings.computerUse.approvedApps')}</h3>
                        <span className="text-xs text-muted-foreground">({approvals.length})</span>
                    </div>
                    <Button size="sm" variant="ghost" onClick={() => refreshApprovals()}>
                        <RefreshCw className="size-3.5" />
                    </Button>
                </div>
                {approvals.length === 0 ? (
                    <p className="text-sm text-muted-foreground">{i18n.t('settings.computerUse.noApprovedApps')}</p>
                ) : (
                    <div className="divide-y divide-border/60">
                        {approvals.map(a => (
                            <div key={a.bundleId} className="flex items-center justify-between py-2">
                                <div className="flex flex-col">
                                    <span className="text-sm">{a.appName || a.bundleId}</span>
                                    <span className="font-mono text-xs text-muted-foreground">{a.bundleId}</span>
                                </div>
                                <div className="flex items-center gap-3 text-xs text-muted-foreground">
                                    <span>{i18n.t('settings.computerUse.usedLast', { count: a.useCount, last: formatRelative(a.lastUsedAt) })}</span>
                                    <Button
                                        size="sm"
                                        variant="outline"
                                        className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                        onClick={() => setConfirmRevoke(a.bundleId)}
                                    >
                                        <Trash2 className="size-3.5 mr-1.5" /> {i18n.t('settings.computerUse.revoke')}
                                    </Button>
                                </div>
                            </div>
                        ))}
                    </div>
                )}
            </Card>

            <AlertDialog open={!!confirmRevoke} onOpenChange={o => !o && setConfirmRevoke(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{i18n.t('settings.computerUse.revokeTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>
                            {i18n.t('settings.computerUse.revokeDesc1')}
                            <code className="text-xs">{confirmRevoke}</code>
                            {i18n.t('settings.computerUse.revokeDesc2')}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{i18n.t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={() => confirmRevoke && revoke(confirmRevoke)}
                        >
                            {i18n.t('settings.computerUse.revoke')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

function PermRow({ label, ok }: { label: string; ok: boolean }) {
    return (
        <div className="flex items-center justify-between rounded-md border border-border/60 bg-muted/30 px-3 py-2 text-sm">
            <span>{label}</span>
            {ok ? <CheckCircle2 className="size-4 text-green-500" /> : <XCircle className="size-4 text-destructive" />}
        </div>
    );
}

function ToggleRow({
    icon,
    title,
    desc,
    checked,
    onChange,
}: {
    icon: React.ReactNode;
    title: string;
    desc: string;
    checked: boolean;
    onChange: (v: boolean) => void;
}) {
    return (
        <div className="flex items-start justify-between gap-4 rounded-md border border-border/60 bg-muted/20 px-3 py-2">
            <div className="flex flex-col">
                <div className="flex items-center gap-2 text-sm font-medium">
                    {icon}
                    {title}
                </div>
                <p className="mt-0.5 text-xs text-muted-foreground">{desc}</p>
            </div>
            <Switch checked={checked} onCheckedChange={onChange} />
        </div>
    );
}

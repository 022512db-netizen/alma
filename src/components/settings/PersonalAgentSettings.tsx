/**
 * PersonalAgentSettings — what background runs (routines, dispatched work,
 * routed messages) may do, the daily budget, and one place to see every
 * background run and every request waiting for the user's OK.
 *
 * The settings live in the personal agent's own state on the server
 * (`/api/personal`), not in AppSettings, so this tab ignores its props.
 */

import { useEffect, useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { chatApiClient, personalApiClient } from '@/services';
import type { ActionCategory, BackgroundRun, PermissionMode, PersonalApproval, PersonalSettings } from '@/services';
import type { AppSettings } from '@/types';

interface PersonalAgentSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

const CATEGORIES: ActionCategory[] = ['web', 'browser', 'files', 'send', 'spend'];

const STATUS_CLASS: Record<BackgroundRun['status'], string> = {
    running: 'text-foreground',
    waiting: 'text-amber-600 dark:text-amber-400',
    done: 'text-muted-foreground',
    failed: 'text-destructive',
    skipped: 'text-muted-foreground',
};

function money(v: number): string {
    return `$${v < 0.01 && v > 0 ? v.toFixed(3) : v.toFixed(2)}`;
}

function when(iso: string): string {
    const d = new Date(iso);
    const sameDay = d.toDateString() === new Date().toDateString();
    return sameDay ? d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString([], { month: 'short', day: 'numeric' });
}

function openThread(threadId?: string) {
    if (threadId) void window.settingsWindow?.navigateToThread(threadId);
}

export function PersonalAgentSettings(_props: PersonalAgentSettingsProps) {
    const { t } = useI18n();
    const { isMac } = usePlatformContext();
    const overview = useSWR(['personal-overview'], () => personalApiClient.overview(), { revalidateOnFocus: false, dedupingInterval: 2000 });
    const runs = useSWR(['personal-runs'], () => personalApiClient.runs(60), { revalidateOnFocus: false, dedupingInterval: 2000 });
    const [budgetDraft, setBudgetDraft] = useState('');
    const [deciding, setDeciding] = useState<string | null>(null);

    const settings = overview.data?.settings;
    const { mutate: mutateOverview } = overview;
    const { mutate: mutateRuns } = runs;

    useEffect(() => {
        if (settings) setBudgetDraft(settings.dailyBudgetUsd == null ? '' : String(settings.dailyBudgetUsd));
    }, [settings?.dailyBudgetUsd]); // eslint-disable-line react-hooks/exhaustive-deps

    // The server broadcasts personal_state_changed whenever a run, an approval
    // or the settings change, from any client (phone, CLI, this window).
    useEffect(() => {
        void chatApiClient.initialize();
        return chatApiClient.addThreadListener(message => {
            if (message.type === 'personal_state_changed') {
                void mutateOverview();
                void mutateRuns();
            }
        });
    }, [mutateOverview, mutateRuns]);

    const save = async (patch: Partial<PersonalSettings>) => {
        const next = await personalApiClient.updateSettings(patch);
        void mutateOverview(next, { revalidate: false });
    };

    const commitBudget = () => {
        const raw = budgetDraft.trim();
        const value = raw === '' ? null : Number(raw);
        if (value !== null && (!Number.isFinite(value) || value < 0)) {
            setBudgetDraft(settings?.dailyBudgetUsd == null ? '' : String(settings.dailyBudgetUsd));
            return;
        }
        if (value !== (settings?.dailyBudgetUsd ?? null)) void save({ dailyBudgetUsd: value });
    };

    // Switching notification routing on should show at once whether Alma can read them.
    const setRouteNotifications = async (on: boolean) => {
        if (!settings) return;
        await save({ routing: { ...settings.routing, notifications: on } });
        if (on) void mutateOverview(await personalApiClient.checkNotifications(), { revalidate: false });
    };

    const toggleMuted = (bundleId: string, muted: boolean) => {
        if (!settings) return;
        const rest = settings.routing.mutedApps.filter(b => b !== bundleId);
        void save({ routing: { ...settings.routing, mutedApps: muted ? [...rest, bundleId] : rest } });
    };

    const decide = async (a: PersonalApproval, decision: 'approve' | 'deny') => {
        setDeciding(a.id);
        try {
            await personalApiClient.decide(a.id, decision);
            await Promise.all([mutateOverview(), mutateRuns()]);
        } finally {
            setDeciding(null);
        }
    };

    if (overview.error) {
        return (
            <Card className="p-6">
                <p className="text-sm text-muted-foreground">
                    {t('settings.personal.unavailable', 'The personal agent is not available. Restart Alma and try again.')}
                </p>
            </Card>
        );
    }
    if (!settings || !overview.data) return null;

    const today = overview.data.today;
    const notif = overview.data.notifications;
    // Apps seen since Alma started, plus muted ones that haven't shown up yet (so they can be unmuted).
    const notifApps = [
        ...(notif?.apps ?? []).map(a => ({ bundleId: a.bundleId, app: a.app, count: a.count })),
        ...settings.routing.mutedApps.filter(b => !notif?.apps.some(a => a.bundleId === b)).map(b => ({ bundleId: b, app: b, count: 0 })),
    ];
    const approvals = runs.data?.approvals ?? [];
    const runList = runs.data?.runs ?? [];
    const kindLabel: Record<BackgroundRun['kind'], string> = {
        routine: t('settings.personal.kind.routine', 'Routine'),
        dispatch: t('settings.personal.kind.dispatch', 'Dispatched'),
        inbound: t('settings.personal.kind.inbound', 'Message'),
    };
    const statusLabel: Record<BackgroundRun['status'], string> = {
        running: t('settings.personal.status.running', 'Running'),
        waiting: t('settings.personal.status.waiting', 'Waiting for you'),
        done: t('settings.personal.status.done', 'Done'),
        failed: t('settings.personal.status.failed', 'Failed'),
        skipped: t('settings.personal.status.skipped', 'Skipped'),
    };
    const modeLabel: Record<PermissionMode, string> = {
        allow: t('settings.personal.mode.allow', 'Allow'),
        ask: t('settings.personal.mode.ask', 'Ask first'),
        never: t('settings.personal.mode.never', 'Never'),
    };
    const categoryLabel: Record<ActionCategory, [string, string]> = {
        web: [t('settings.personal.cat.web', 'Search and read the web'), t('settings.personal.cat.webHint', 'Web search, fetching pages')],
        browser: [t('settings.personal.cat.browser', 'Use the browser'), t('settings.personal.cat.browserHint', 'Clicking and typing on pages')],
        files: [t('settings.personal.cat.files', 'Change files and run commands'), t('settings.personal.cat.filesHint', 'Writing files, shell commands')],
        send: [t('settings.personal.cat.send', 'Send messages as you'), t('settings.personal.cat.sendHint', 'Email, chat, posts')],
        spend: [t('settings.personal.cat.spend', 'Buy, pay or book'), t('settings.personal.cat.spendHint', 'Orders, payments, reservations')],
    };

    return (
        <div className="space-y-6">
            <Card className="p-6">
                <div className="space-y-1">
                    <h3 className="text-lg font-medium">{t('settings.personal.heading', 'Personal agent')}</h3>
                    <p className="text-sm text-muted-foreground">
                        {t(
                            'settings.personal.intro',
                            'Routines, work dispatched from your main conversation and routed messages run in the background. They report back to your main conversation and follow these rules.'
                        )}
                    </p>
                </div>
                <div className="mt-4 flex items-center justify-between gap-4 text-sm">
                    <span className="text-left text-muted-foreground">{t('settings.personal.main', 'Main conversation')}</span>
                    {overview.data.threadId ? (
                        <Button variant="outline" size="sm" onClick={() => openThread(overview.data?.threadId ?? undefined)}>
                            {t('settings.personal.openMain', 'Open')}
                        </Button>
                    ) : (
                        <span className="text-muted-foreground">
                            {t('settings.personal.noMain', 'Not set yet. Open Alma on your phone, or start one from the Personal home.')}
                        </span>
                    )}
                </div>
            </Card>

            {approvals.length > 0 && (
                <Card className="p-6">
                    <h3 className="text-sm font-medium">{t('settings.personal.waiting', 'Waiting for your OK')}</h3>
                    <div className="mt-3 divide-y divide-border">
                        {approvals.map(a => (
                            <div key={a.id} className="flex items-center gap-3 py-3">
                                <div className="min-w-0 flex-1 text-left">
                                    <div className="truncate text-sm">{a.action}</div>
                                    <div className="text-xs text-muted-foreground">
                                        {categoryLabel[a.category]?.[0] ?? a.category} · {when(a.createdAt)}
                                    </div>
                                </div>
                                <Button variant="outline" size="sm" disabled={deciding === a.id} onClick={() => void decide(a, 'deny')}>
                                    {t('settings.personal.deny', 'Decline')}
                                </Button>
                                <Button size="sm" disabled={deciding === a.id} onClick={() => void decide(a, 'approve')}>
                                    {t('settings.personal.approve', 'Approve')}
                                </Button>
                            </div>
                        ))}
                    </div>
                </Card>
            )}

            <Card className="p-6">
                <h3 className="text-sm font-medium">{t('settings.personal.rules', 'What background runs may do')}</h3>
                <p className="mt-1 text-xs text-muted-foreground">
                    {t(
                        'settings.personal.rulesHint',
                        '“Ask first” holds the step and asks you in the main conversation and on your phone. The run resumes when you approve.'
                    )}
                </p>
                <div className="mt-3 divide-y divide-border">
                    {CATEGORIES.map(cat => (
                        <div key={cat} className="flex items-center gap-4 py-3">
                            <div className="min-w-0 flex-1 text-left">
                                <div className="text-sm">{categoryLabel[cat][0]}</div>
                                <div className="text-xs text-muted-foreground">{categoryLabel[cat][1]}</div>
                            </div>
                            <Select
                                value={settings.permissions[cat]}
                                onValueChange={v => void save({ permissions: { ...settings.permissions, [cat]: v as PermissionMode } })}
                            >
                                <SelectTrigger className="w-32">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {(['allow', 'ask', 'never'] as PermissionMode[]).map(m => (
                                        <SelectItem key={m} value={m}>
                                            {modeLabel[m]}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                    ))}
                </div>
            </Card>

            <Card className="p-6">
                <h3 className="text-sm font-medium">{t('settings.personal.budget', 'Daily budget')}</h3>
                <div className="mt-3 flex items-center gap-4">
                    <div className="min-w-0 flex-1 text-left text-sm text-muted-foreground">
                        {t('settings.personal.spentToday', 'Spent today: {{spent}}', { spent: money(today.spentUsd) })}
                        {today.over && (
                            <span className="ml-2 text-destructive">{t('settings.personal.overBudget', 'Background runs are paused until tomorrow.')}</span>
                        )}
                    </div>
                    <div className="flex items-center gap-2">
                        <span className="text-sm text-muted-foreground">$</span>
                        <Input
                            className="w-24"
                            inputMode="decimal"
                            value={budgetDraft}
                            placeholder={t('settings.personal.noLimit', 'No limit')}
                            onChange={e => setBudgetDraft(e.target.value)}
                            onBlur={commitBudget}
                            onKeyDown={e => {
                                if (e.key === 'Enter') (e.target as HTMLInputElement).blur();
                            }}
                        />
                    </div>
                </div>
                <p className="mt-2 text-xs text-muted-foreground">
                    {t('settings.personal.budgetHint', 'Model costs of background runs only. Leave empty for no limit.')}
                </p>
            </Card>

            <Card className="p-6">
                <div className="space-y-4">
                    <label className="flex items-center gap-4">
                        <div className="min-w-0 flex-1 text-left">
                            <div className="text-sm">{t('settings.personal.report', 'Report results to the main conversation')}</div>
                            <div className="text-xs text-muted-foreground">
                                {t('settings.personal.reportHint', 'A short conclusion with a link to the run.')}
                            </div>
                        </div>
                        <Switch checked={settings.reportResults} onCheckedChange={v => void save({ reportResults: v })} />
                    </label>
                    <label className="flex items-center gap-4">
                        <div className="min-w-0 flex-1 text-left">
                            <div className="text-sm">{t('settings.personal.routeEmail', 'Route new email through the main conversation')}</div>
                            <div className="text-xs text-muted-foreground">
                                {t('settings.personal.routeEmailHint', 'It decides whether to tell you, and hands real work to a thread.')}
                            </div>
                        </div>
                        <Switch checked={settings.routing.email} onCheckedChange={v => void save({ routing: { ...settings.routing, email: v } })} />
                    </label>
                    <label className="flex items-center gap-4">
                        <div className="min-w-0 flex-1 text-left">
                            <div className="text-sm">{t('settings.personal.routeTelegram', 'Route Telegram messages through the main conversation')}</div>
                            <div className="text-xs text-muted-foreground">
                                {t(
                                    'settings.personal.routeTelegramHint',
                                    'Messages the Alma bot won’t answer itself: direct messages from others, and group replies or @-mentions for you.'
                                )}
                            </div>
                        </div>
                        <Switch checked={settings.routing.telegram} onCheckedChange={v => void save({ routing: { ...settings.routing, telegram: v } })} />
                    </label>
                    {isMac && (
                        <div className="space-y-3">
                            <label className="flex items-center gap-4">
                                <div className="min-w-0 flex-1 text-left">
                                    <div className="text-sm">
                                        {t('settings.personal.routeNotifications', 'Route Mac notifications through the main conversation')}
                                    </div>
                                    <div className="text-xs text-muted-foreground">
                                        {t(
                                            'settings.personal.routeNotificationsHint',
                                            'Notifications from other apps, batched per app. Most are only noted; ones that need you are passed on.'
                                        )}
                                    </div>
                                </div>
                                <Switch checked={settings.routing.notifications} onCheckedChange={v => void setRouteNotifications(v)} />
                            </label>
                            {settings.routing.notifications && notif?.status === 'needs_access' && (
                                <div className="flex items-center gap-3 rounded-md bg-muted/50 px-3 py-2">
                                    <div className="min-w-0 flex-1 text-left text-xs text-muted-foreground">
                                        {t(
                                            'settings.personal.notificationsAccess',
                                            'Alma needs Full Disk Access to read notifications. Turn it on for Alma in System Settings, then check again.'
                                        )}
                                    </div>
                                    <Button variant="outline" size="sm" onClick={() => void personalApiClient.openNotificationAccess()}>
                                        {t('settings.personal.openSettings', 'Open System Settings')}
                                    </Button>
                                    <Button
                                        variant="outline"
                                        size="sm"
                                        onClick={async () => void mutateOverview(await personalApiClient.checkNotifications(), { revalidate: false })}
                                    >
                                        {t('settings.personal.checkAgain', 'Check again')}
                                    </Button>
                                </div>
                            )}
                            {settings.routing.notifications && notif?.status === 'error' && (
                                <div className="text-left text-xs text-destructive">
                                    {t('settings.personal.notificationsError', 'Alma couldn’t read notifications. It will keep trying.')}
                                </div>
                            )}
                            {settings.routing.notifications && notifApps.length > 0 && (
                                <div className="rounded-md border border-border">
                                    <div className="px-3 pt-2 text-left text-xs text-muted-foreground">
                                        {t('settings.personal.notificationApps', 'Apps (switch off to mute)')}
                                    </div>
                                    <div className="divide-y divide-border">
                                        {notifApps.map(a => (
                                            <label key={a.bundleId} className="flex items-center gap-3 px-3 py-2">
                                                <span className="min-w-0 flex-1 truncate text-left text-sm">{a.app}</span>
                                                {a.count > 0 && <span className="text-xs text-muted-foreground tabular-nums">{a.count}</span>}
                                                <Switch
                                                    checked={!settings.routing.mutedApps.includes(a.bundleId)}
                                                    onCheckedChange={v => toggleMuted(a.bundleId, !v)}
                                                />
                                            </label>
                                        ))}
                                    </div>
                                </div>
                            )}
                        </div>
                    )}
                    <label className="flex items-center gap-4">
                        <div className="min-w-0 flex-1 text-left">
                            <div className="text-sm">{t('settings.personal.autoHandle', 'Let routed messages start work')}</div>
                            <div className="text-xs text-muted-foreground">
                                {t('settings.personal.autoHandleHint', 'When off, messages are only noted; nothing runs until you ask.')}
                            </div>
                        </div>
                        <Switch checked={settings.routing.autoHandle} onCheckedChange={v => void save({ routing: { ...settings.routing, autoHandle: v } })} />
                    </label>
                </div>
            </Card>

            <Card className="p-6">
                <h3 className="text-sm font-medium">{t('settings.personal.runs', 'Background runs')}</h3>
                {runList.length === 0 ? (
                    <p className="mt-2 text-sm text-muted-foreground">{t('settings.personal.noRuns', 'Nothing has run in the background yet.')}</p>
                ) : (
                    <div className="mt-3 divide-y divide-border">
                        {runList.map(r => (
                            <button
                                key={r.id}
                                type="button"
                                disabled={!r.threadId}
                                onClick={() => openThread(r.threadId)}
                                className="flex w-full items-start gap-3 rounded-md py-3 text-left hover:bg-muted/50 disabled:hover:bg-transparent"
                            >
                                <div className="min-w-0 flex-1 text-left">
                                    <div className="flex items-baseline gap-2">
                                        <span className="truncate text-sm">{r.title}</span>
                                        <span className={`shrink-0 text-xs ${STATUS_CLASS[r.status]}`}>{statusLabel[r.status]}</span>
                                    </div>
                                    {(r.summary || r.error) && <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{r.error ?? r.summary}</div>}
                                </div>
                                <div className="shrink-0 text-right text-xs text-muted-foreground tabular-nums">
                                    <div>
                                        {kindLabel[r.kind]} · {when(r.startedAt)}
                                    </div>
                                    {r.costUsd > 0 && <div>{money(r.costUsd)}</div>}
                                </div>
                            </button>
                        ))}
                    </div>
                )}
            </Card>
        </div>
    );
}

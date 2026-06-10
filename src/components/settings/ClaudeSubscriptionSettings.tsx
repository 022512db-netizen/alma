import { useState, useCallback, useEffect, useRef } from 'react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Progress } from '@/components/ui/progress';
import { AlertTriangle, Check, Loader2, RefreshCw, Sparkles, Terminal } from 'lucide-react';
import ClaudeMono from '@lobehub/icons/es/Claude/components/Mono';

interface ClaudeSubscriptionSettingsProps {
    providerId: string;
    isAuthed: boolean;
    onAuthSuccess: () => void;
    onLogout: () => void;
}

type CliStatus = {
    installed: boolean;
    binaryPath: string | null;
    loggedIn: boolean;
    version: string | null;
};

function formatReset(iso: string | null): string {
    if (!iso) return '';
    const t = new Date(iso).getTime();
    if (Number.isNaN(t)) return '';
    const diff = t - Date.now();
    if (diff <= 0) return 'resets soon';
    const mins = Math.round(diff / 60_000);
    if (mins < 60) return `resets in ${mins}m`;
    const hours = Math.floor(mins / 60);
    if (hours < 24) return `resets in ${hours}h ${mins % 60}m`;
    const days = Math.floor(hours / 24);
    return `resets in ${days}d ${hours % 24}h`;
}

function QuotaRow({ label, window }: { label: string; window?: ClaudeSubscriptionQuotaWindow }) {
    if (!window) return null;
    const pct = Math.min(100, Math.max(0, window.utilization));
    const reset = formatReset(window.resetsAt);
    return (
        <div>
            <div className="flex items-baseline justify-between gap-2 text-xs">
                <span className="font-medium">{label}</span>
                <span className="text-muted-foreground">
                    {pct}% used{reset ? ` · ${reset}` : ''}
                </span>
            </div>
            <Progress value={pct} className="mt-1.5 h-1.5" indicatorClassName={pct >= 90 ? 'bg-destructive' : pct >= 75 ? 'bg-amber-500' : undefined} />
        </div>
    );
}

/**
 * Claude Pro/Max is served by driving the local `claude` CLI (the only path that
 * bills against the subscription since Anthropic blocked HTTP cloaking on
 * 2026-04-04). Authentication is therefore the CLI's own login state — this panel
 * just reflects whether `claude` is installed and logged in.
 */
export function ClaudeSubscriptionSettings({ providerId: _providerId, isAuthed, onAuthSuccess, onLogout }: ClaudeSubscriptionSettingsProps) {
    void _providerId;

    const [status, setStatus] = useState<CliStatus | null>(null);
    const [isChecking, setIsChecking] = useState(true);
    const [quota, setQuota] = useState<ClaudeSubscriptionQuota | null>(null);
    const [isLoadingQuota, setIsLoadingQuota] = useState(false);
    const [accountEmail, setAccountEmail] = useState<string | null>(null);
    // Keep latest callbacks/authed flag in refs so the check effect can run once on mount.
    const onAuthSuccessRef = useRef(onAuthSuccess);
    const onLogoutRef = useRef(onLogout);
    const isAuthedRef = useRef(isAuthed);
    onAuthSuccessRef.current = onAuthSuccess;
    onLogoutRef.current = onLogout;
    isAuthedRef.current = isAuthed;

    const checkStatus = useCallback(async () => {
        setIsChecking(true);
        try {
            const result = await window.claudeSubscription?.getCliStatus();
            const cli: CliStatus = result ?? { installed: false, binaryPath: null, loggedIn: false, version: null };
            setStatus(cli);

            const ready = cli.installed && cli.loggedIn;
            if (ready && !isAuthedRef.current) {
                // Mark the provider connected so it becomes usable and its models are fetched.
                onAuthSuccessRef.current();
            } else if (!ready && isAuthedRef.current) {
                // CLI is no longer available/logged in — reflect that in the provider state.
                onLogoutRef.current();
            }
        } catch (err) {
            console.error('Failed to check claude CLI status:', err);
            setStatus({ installed: false, binaryPath: null, loggedIn: false, version: null });
        } finally {
            setIsChecking(false);
        }
    }, []);

    const fetchQuota = useCallback(async () => {
        setIsLoadingQuota(true);
        try {
            const [quotaResult, profileResult] = await Promise.all([
                window.claudeSubscription?.getQuota(),
                window.claudeSubscription?.getUserProfile().catch(() => undefined),
            ]);
            setQuota(quotaResult ?? null);
            setAccountEmail(profileResult?.email ?? null);
        } catch (err) {
            console.error('Failed to fetch Claude usage quota:', err);
            setQuota(null);
        } finally {
            setIsLoadingQuota(false);
        }
    }, []);

    useEffect(() => {
        checkStatus();
    }, [checkStatus]);

    const ready = !!status?.installed && !!status?.loggedIn;

    useEffect(() => {
        if (ready) fetchQuota();
    }, [ready, fetchQuota]);

    if (isChecking && !status) {
        return (
            <div className="flex items-center justify-center py-8">
                <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                <span className="ml-2 text-muted-foreground">Checking Claude CLI status...</span>
            </div>
        );
    }

    return (
        <div className="space-y-4">
            {ready ? (
                <>
                    <div className="flex items-start gap-3 rounded-lg border border-border/50 bg-muted/30 p-4">
                        <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-border/50 bg-background/60">
                            <ClaudeMono className="size-5 text-foreground/80" />
                        </div>
                        <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                                <Badge variant="secondary" className="text-xs font-medium">
                                    <Check className="mr-1 h-3 w-3 text-emerald-600 dark:text-emerald-400" />
                                    Claude CLI connected
                                </Badge>
                                {quota?.subscriptionType ? (
                                    <Badge variant="outline" className="text-xs font-medium uppercase">
                                        {quota.subscriptionType}
                                    </Badge>
                                ) : null}
                            </div>
                            {accountEmail ? (
                                <p className="mt-1 text-left text-xs text-muted-foreground">
                                    Signed in as <span className="font-medium text-foreground/80">{accountEmail}</span>
                                </p>
                            ) : null}
                            <p className="mt-1 text-left text-sm text-muted-foreground">
                                Requests run through your local <code className="font-mono">claude</code> binary and bill against your Pro/Max subscription.
                                {status?.version ? ` (${status.version})` : ''}
                            </p>
                        </div>
                        <Button
                            variant="ghost"
                            size="icon"
                            onClick={() => {
                                checkStatus();
                                fetchQuota();
                            }}
                            disabled={isChecking || isLoadingQuota}
                            className="shrink-0 rounded-lg"
                        >
                            <RefreshCw className={`h-3.5 w-3.5 ${isChecking || isLoadingQuota ? 'animate-spin' : ''}`} />
                        </Button>
                    </div>

                    <div className="rounded-lg border border-border/50 bg-muted/30 p-4">
                        <div className="mb-3 flex items-center justify-between">
                            <p className="text-left text-sm font-medium">Quota usage</p>
                            {isLoadingQuota ? <Loader2 className="h-3.5 w-3.5 animate-spin text-muted-foreground" /> : null}
                        </div>
                        {quota && (quota.fiveHour || quota.sevenDay) ? (
                            <div className="space-y-3">
                                <QuotaRow label="Current session (5h)" window={quota.fiveHour} />
                                <QuotaRow label="Weekly (7d)" window={quota.sevenDay} />
                                {quota.sevenDayOpus && quota.sevenDayOpus.utilization > 0 ? (
                                    <QuotaRow label="Opus weekly (7d)" window={quota.sevenDayOpus} />
                                ) : null}
                                {quota.sevenDaySonnet && quota.sevenDaySonnet.utilization > 0 ? (
                                    <QuotaRow label="Sonnet weekly (7d)" window={quota.sevenDaySonnet} />
                                ) : null}
                                {quota.extraUsage?.isEnabled ? (
                                    <p className="text-left text-xs text-muted-foreground">
                                        Extra usage: {quota.extraUsage.usedCredits ?? 0} / {quota.extraUsage.monthlyLimit ?? 0}{' '}
                                        {quota.extraUsage.currency ?? ''}
                                    </p>
                                ) : null}
                            </div>
                        ) : (
                            <p className="text-left text-xs text-muted-foreground">{isLoadingQuota ? 'Loading usage data...' : 'Usage data unavailable.'}</p>
                        )}
                    </div>
                </>
            ) : (
                <>
                    <div className="rounded-lg border bg-muted/30 p-4">
                        <div className="flex items-start gap-3">
                            <Sparkles className="mt-0.5 h-5 w-5 text-orange-500" />
                            <div className="flex-1 text-left">
                                <p className="text-sm font-medium">Claude Pro/Max via the Claude CLI</p>
                                <p className="mt-1 text-xs text-muted-foreground">
                                    Alma drives the official <code className="font-mono">claude</code> command-line tool so requests bill against your Pro/Max
                                    subscription. Anthropic no longer allows third-party apps to use subscription quota over the API directly.
                                </p>
                            </div>
                        </div>
                    </div>

                    {!status?.installed ? (
                        <div className="space-y-3 rounded-lg border border-amber-200 bg-amber-50 p-4 dark:border-amber-800 dark:bg-amber-950/30">
                            <div className="flex items-start gap-2">
                                <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                                <div className="flex-1 space-y-2 text-left">
                                    <p className="text-sm font-medium text-amber-700 dark:text-amber-300">Claude CLI not found</p>
                                    <p className="text-xs text-amber-700/80 dark:text-amber-300/80">Install Claude Code, then click Re-check:</p>
                                    <code className="block rounded bg-amber-100 px-2 py-1 font-mono text-xs text-amber-900 dark:bg-amber-900/40 dark:text-amber-100">
                                        npm install -g @anthropic-ai/claude-code
                                    </code>
                                </div>
                            </div>
                        </div>
                    ) : (
                        <div className="space-y-3 rounded-lg border border-amber-200 bg-amber-50 p-4 dark:border-amber-800 dark:bg-amber-950/30">
                            <div className="flex items-start gap-2">
                                <Terminal className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                                <div className="flex-1 space-y-2 text-left">
                                    <p className="text-sm font-medium text-amber-700 dark:text-amber-300">Claude CLI is installed but not logged in</p>
                                    <p className="text-xs text-amber-700/80 dark:text-amber-300/80">
                                        Run <code className="font-mono">claude</code> in a terminal and complete the login with your Pro/Max account, then click
                                        Re-check.
                                    </p>
                                    {status?.version ? <p className="text-xs text-amber-700/60 dark:text-amber-300/60">Detected {status.version}</p> : null}
                                </div>
                            </div>
                        </div>
                    )}

                    <Button variant="outline" onClick={checkStatus} disabled={isChecking} className="w-full">
                        {isChecking ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : <RefreshCw className="mr-2 h-4 w-4" />}
                        Re-check
                    </Button>
                </>
            )}
        </div>
    );
}

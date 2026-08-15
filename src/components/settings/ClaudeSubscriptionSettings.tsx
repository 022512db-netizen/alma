import { useState, useCallback, useEffect, useRef } from 'react';
import i18n from '@/lib/i18n';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Input } from '@/components/ui/input';
import { Progress } from '@/components/ui/progress';
import { Check, Loader2, LogOut, RefreshCw, Sparkles, X } from 'lucide-react';

interface ClaudeSubscriptionSettingsProps {
    providerId: string;
    isAuthed: boolean;
    onAuthSuccess: () => void;
    onLogout: () => void;
}

type AuthStep = 'idle' | 'waiting_for_code' | 'submitting' | 'success' | 'error';

interface QuotaWindow {
    utilization: number;
    resetsAt: string | null;
}

interface QuotaInfo {
    fiveHour?: QuotaWindow;
    sevenDay?: QuotaWindow;
    sevenDayOpus?: QuotaWindow;
    sevenDaySonnet?: QuotaWindow;
}

function formatResetTime(isoString: string): string {
    if (!isoString) return '';
    try {
        const date = new Date(isoString);
        if (isNaN(date.getTime())) return isoString;

        const now = new Date();
        const isToday = date.toDateString() === now.toDateString();
        const tomorrow = new Date(now);
        tomorrow.setDate(tomorrow.getDate() + 1);
        const isTomorrow = date.toDateString() === tomorrow.toDateString();

        const timeStr = date.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });

        if (isToday) {
            return timeStr;
        } else if (isTomorrow) {
            return i18n.t('settings.claudeSubscription.tomorrowAt', { time: timeStr });
        } else {
            const dateStr = date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
            return `${dateStr}, ${timeStr}`;
        }
    } catch {
        return isoString;
    }
}

function getProgressColor(used: number): string {
    if (used >= 90) return 'bg-red-500';
    if (used >= 70) return 'bg-yellow-500';
    return 'bg-emerald-500';
}

export function ClaudeSubscriptionSettings({ providerId: _providerId, isAuthed: initialIsAuthed, onAuthSuccess, onLogout }: ClaudeSubscriptionSettingsProps) {
    // providerId is passed for future use
    void _providerId;

    const [authStep, setAuthStep] = useState<AuthStep>('idle');
    const [error, setError] = useState<string>('');
    const [isAuthed, setIsAuthed] = useState(initialIsAuthed);
    const [isCheckingAuth, setIsCheckingAuth] = useState(true);
    const [authCode, setAuthCode] = useState('');
    const [codeVerifier, setCodeVerifier] = useState<string | null>(null);
    const inputRef = useRef<HTMLInputElement>(null);

    // Profile & quota state
    const [userEmail, setUserEmail] = useState<string | null>(null);
    const [quota, setQuota] = useState<QuotaInfo | null>(null);
    const [isLoadingQuota, setIsLoadingQuota] = useState(false);

    // Fetch user profile and quota
    const fetchProfileAndQuota = useCallback(async () => {
        setIsLoadingQuota(true);
        try {
            const [profileResult, quotaResult] = await Promise.all([
                window.claudeSubscription?.getUserProfile().catch(() => null),
                window.claudeSubscription?.getQuota().catch(() => null),
            ]);

            if (profileResult?.email) {
                setUserEmail(profileResult.email);
            }

            if (quotaResult) {
                setQuota({
                    fiveHour: quotaResult.fiveHour,
                    sevenDay: quotaResult.sevenDay,
                    sevenDayOpus: quotaResult.sevenDayOpus,
                    sevenDaySonnet: quotaResult.sevenDaySonnet,
                });
            }
        } catch (err) {
            console.error('Failed to fetch profile/quota:', err);
        } finally {
            setIsLoadingQuota(false);
        }
    }, []);

    // Check initial authentication status
    useEffect(() => {
        const checkAuth = async () => {
            try {
                const authenticated = await window.claudeSubscription?.isAuthenticated();
                setIsAuthed(authenticated || false);
                if (authenticated) {
                    // Check if token is still valid
                    const isValid = await window.claudeSubscription?.isTokenValid();
                    if (isValid) {
                        setAuthStep('success');
                        // If parent doesn't know about auth yet, notify it
                        // so it can set the placeholder apiKey and fetch models
                        if (!initialIsAuthed) {
                            onAuthSuccess();
                        }
                    } else {
                        // Try to refresh token
                        try {
                            await window.claudeSubscription?.refreshTokens();
                            setAuthStep('success');
                            if (!initialIsAuthed) {
                                onAuthSuccess();
                            }
                        } catch {
                            // Token refresh failed, need to re-authenticate
                            setIsAuthed(false);
                            setAuthStep('idle');
                        }
                    }
                }
            } catch (err) {
                console.error('Failed to check auth status:', err);
            } finally {
                setIsCheckingAuth(false);
            }
        };
        checkAuth();
    }, [initialIsAuthed, onAuthSuccess]);

    // Fetch profile/quota when authenticated
    useEffect(() => {
        if (isAuthed && authStep === 'success') {
            fetchProfileAndQuota();
        }
    }, [isAuthed, authStep, fetchProfileAndQuota]);

    // Start OAuth flow - opens browser and shows code input
    const handleStartAuth = useCallback(async () => {
        setAuthStep('waiting_for_code');
        setError('');
        setAuthCode('');

        try {
            // Start authorization - opens browser
            const result = await window.claudeSubscription?.startAuthorization();
            if (result?.codeVerifier) {
                setCodeVerifier(result.codeVerifier);
                // Focus the input after a short delay
                setTimeout(() => inputRef.current?.focus(), 100);
            } else {
                throw new Error(i18n.t('settings.claudeSubscription.failedStartAuth'));
            }
        } catch (err) {
            console.error('Failed to start auth:', err);
            setError(err instanceof Error ? err.message : i18n.t('settings.claudeSubscription.failedStartAuth'));
            setAuthStep('error');
        }
    }, []);

    // Submit the authorization code
    const handleSubmitCode = useCallback(async () => {
        if (!authCode.trim()) return;

        setAuthStep('submitting');
        setError('');

        try {
            const tokens = await window.claudeSubscription?.completeAuthorization(authCode.trim(), codeVerifier || undefined);

            if (tokens) {
                setIsAuthed(true);
                setAuthStep('success');
                setAuthCode('');
                setCodeVerifier(null);
                onAuthSuccess();
            } else {
                throw new Error(i18n.t('settings.claudeSubscription.failedGetTokens'));
            }
        } catch (err) {
            console.error('Failed to complete auth:', err);
            setError(err instanceof Error ? err.message : i18n.t('settings.claudeSubscription.failedCompleteAuth'));
            setAuthStep('error');
        }
    }, [authCode, codeVerifier, onAuthSuccess]);

    // Cancel authorization
    const handleCancelAuth = useCallback(async () => {
        await window.claudeSubscription?.cancelAuthorization();
        setAuthStep('idle');
        setAuthCode('');
        setCodeVerifier(null);
        setError('');
    }, []);

    // Logout
    const handleLogout = useCallback(async () => {
        try {
            await window.claudeSubscription?.logout();
            setIsAuthed(false);
            setAuthStep('idle');
            setUserEmail(null);
            setQuota(null);
            onLogout();
        } catch (err) {
            console.error('Failed to logout:', err);
        }
    }, [onLogout]);

    // Reset to try again
    const handleReset = useCallback(() => {
        setAuthStep('idle');
        setError('');
        setAuthCode('');
        setCodeVerifier(null);
    }, []);

    // Refresh quota
    const handleRefreshQuota = useCallback(async () => {
        await fetchProfileAndQuota();
    }, [fetchProfileAndQuota]);

    if (isCheckingAuth) {
        return (
            <div className="flex items-center justify-center py-8">
                <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                <span className="ml-2 text-muted-foreground">{i18n.t('settings.claudeSubscription.checkingAuth')}</span>
            </div>
        );
    }

    // Show authenticated state
    if (isAuthed && authStep === 'success') {
        return (
            <div className="space-y-4">
                <div className="flex items-center gap-4 p-4 rounded-lg border bg-muted/30 border-border/50">
                    <div className="flex items-center gap-3">
                        <div className="h-10 w-10 rounded-full bg-gradient-to-br from-orange-400 to-orange-600 flex items-center justify-center">
                            <Sparkles className="h-5 w-5 text-white" />
                        </div>
                        <div>
                            <div className="flex items-center gap-2">
                                <Badge variant="secondary" className="text-xs font-medium">
                                    <Check className="h-3 w-3 mr-1 text-emerald-600 dark:text-emerald-400" />
                                    {i18n.t('settings.claudeSubscription.authenticated')}
                                </Badge>
                            </div>
                            <p className="text-sm text-muted-foreground mt-1">{userEmail || i18n.t('settings.claudeSubscription.connectedFallback')}</p>
                        </div>
                    </div>
                    <Button variant="outline" size="sm" onClick={handleLogout} className="ml-auto">
                        <LogOut className="h-4 w-4 mr-2" />
                        {i18n.t('settings.claudeSubscription.logout')}
                    </Button>
                </div>

                {/* Usage Quota Section */}
                <div className="rounded-lg border p-4 space-y-3">
                    <div className="flex items-center justify-between">
                        <span className="text-sm font-medium">{i18n.t('settings.claudeSubscription.usageQuota')}</span>
                        <Button variant="ghost" size="sm" onClick={handleRefreshQuota} disabled={isLoadingQuota} className="h-7 w-7 p-0">
                            <RefreshCw className={`h-3.5 w-3.5 ${isLoadingQuota ? 'animate-spin' : ''}`} />
                        </Button>
                    </div>

                    {isLoadingQuota && !quota ? (
                        <div className="flex items-center gap-2 py-2">
                            <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
                            <span className="text-xs text-muted-foreground">{i18n.t('settings.claudeSubscription.loadingQuota')}</span>
                        </div>
                    ) : quota?.fiveHour || quota?.sevenDay ? (
                        <div className="space-y-3">
                            {[
                                { label: i18n.t('settings.claudeSubscription.fiveHour'), window: quota.fiveHour },
                                { label: i18n.t('settings.claudeSubscription.sevenDay'), window: quota.sevenDay },
                                { label: i18n.t('settings.claudeSubscription.opusSevenDay'), window: quota.sevenDayOpus },
                                { label: i18n.t('settings.claudeSubscription.sonnetSevenDay'), window: quota.sevenDaySonnet },
                            ]
                                .filter((row): row is { label: string; window: QuotaWindow } => !!row.window)
                                .map(({ label, window }) => (
                                    <div key={label} className="space-y-1.5">
                                        <div className="flex items-center justify-between">
                                            <span className="text-xs text-muted-foreground">{label}</span>
                                            <div className="flex items-center gap-2">
                                                <span className="text-xs font-medium">{window.utilization}%</span>
                                                {window.resetsAt && (
                                                    <span className="text-xs text-muted-foreground">
                                                        {i18n.t('settings.claudeSubscription.resetsAt', { time: formatResetTime(window.resetsAt) })}
                                                    </span>
                                                )}
                                            </div>
                                        </div>
                                        <Progress value={window.utilization} className="h-2" indicatorClassName={getProgressColor(window.utilization)} />
                                    </div>
                                ))}
                        </div>
                    ) : (
                        <p className="text-xs text-muted-foreground py-1">{i18n.t('settings.claudeSubscription.quotaLoadFailed')}</p>
                    )}
                </div>
            </div>
        );
    }

    // Show OAuth flow steps
    return (
        <div className="space-y-4">
            <div className="rounded-lg border p-4 bg-muted/30">
                <div className="flex items-start gap-3">
                    <Sparkles className="h-5 w-5 mt-0.5 text-orange-500" />
                    <div className="flex-1">
                        <p className="text-sm font-medium">{i18n.t('settings.claudeSubscription.authTitle')}</p>
                        <p className="text-xs text-muted-foreground mt-1">{i18n.t('settings.claudeSubscription.authDesc')}</p>
                    </div>
                </div>
            </div>

            {authStep === 'idle' && (
                <Button onClick={handleStartAuth} className="w-full">
                    <Sparkles className="h-4 w-4 mr-2" />
                    {i18n.t('settings.claudeSubscription.connectButton')}
                </Button>
            )}

            {(authStep === 'waiting_for_code' || authStep === 'submitting') && (
                <div className="space-y-4">
                    <div className="rounded-lg border p-4 space-y-3">
                        <div className="flex items-center justify-between">
                            <span className="text-sm font-medium">{i18n.t('settings.claudeSubscription.enterCode')}</span>
                            <Badge variant="outline">{i18n.t('settings.claudeSubscription.stepBadge')}</Badge>
                        </div>
                        <p className="text-xs text-muted-foreground">{i18n.t('settings.claudeSubscription.enterCodeDesc')}</p>
                        <div className="flex gap-2">
                            <Input
                                ref={inputRef}
                                type="text"
                                placeholder={i18n.t('settings.claudeSubscription.codePlaceholder')}
                                value={authCode}
                                onChange={e => setAuthCode(e.target.value)}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' && authCode.trim()) {
                                        handleSubmitCode();
                                    }
                                }}
                                disabled={authStep === 'submitting'}
                                className="flex-1"
                            />
                            <Button onClick={handleSubmitCode} disabled={!authCode.trim() || authStep === 'submitting'}>
                                {authStep === 'submitting' ? <Loader2 className="h-4 w-4 animate-spin" /> : i18n.t('common.submit')}
                            </Button>
                        </div>
                    </div>
                    <Button variant="ghost" onClick={handleCancelAuth} className="w-full" disabled={authStep === 'submitting'}>
                        <X className="h-4 w-4 mr-2" />
                        {i18n.t('common.cancel')}
                    </Button>
                </div>
            )}

            {authStep === 'error' && (
                <div className="space-y-3">
                    <div className="rounded-lg border border-red-200 dark:border-red-800 bg-red-50 dark:bg-red-950/30 p-4">
                        <p className="text-sm text-red-600 dark:text-red-400">{error || i18n.t('settings.claudeSubscription.authError')}</p>
                    </div>
                    <Button variant="outline" onClick={handleReset} className="w-full">
                        {i18n.t('settings.claudeSubscription.tryAgain')}
                    </Button>
                </div>
            )}
        </div>
    );
}

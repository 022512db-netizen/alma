import { useState, useCallback, useEffect } from 'react';
import i18n from '@/lib/i18n';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Check, Copy, ExternalLink, Github, Loader2, LogOut, Plus, User, Users, X } from 'lucide-react';
import { writeTextToClipboard } from '@/lib/clipboard';

interface GithubCopilotSettingsProps {
    providerId: string;
    isAuthed: boolean;
    copilotAccountId?: string;
    onAuthSuccess: (accountId: string) => void;
    onLogout: () => void;
}

interface CopilotAccountInfo {
    id: string;
    username: string;
    avatar: string;
}

type AddAccountStep = 'getting_code' | 'waiting_auth' | 'getting_token' | 'error';

export function GithubCopilotSettings({
    providerId: _providerId,
    isAuthed: initialIsAuthed,
    copilotAccountId,
    onAuthSuccess,
    onLogout,
}: GithubCopilotSettingsProps) {
    void _providerId;

    const [isAuthed, setIsAuthed] = useState(initialIsAuthed);
    const [isCheckingAuth, setIsCheckingAuth] = useState(true);
    // Multi-account state
    const [accounts, setAccounts] = useState<CopilotAccountInfo[]>([]);
    const [linkedAccount, setLinkedAccount] = useState<CopilotAccountInfo | null>(null);
    const [showAccountPicker, setShowAccountPicker] = useState(false);
    // "Add account" OAuth flow — separate from main auth state
    const [addAccountStep, setAddAccountStep] = useState<AddAccountStep | null>(null);
    const [deviceCode, setDeviceCode] = useState('');
    const [userCode, setUserCode] = useState('');
    const [verificationUri, setVerificationUri] = useState('');
    const [copied, setCopied] = useState(false);
    const [error, setError] = useState('');

    // Check initial authentication status
    useEffect(() => {
        const checkAuth = async () => {
            try {
                // isAuthenticated() triggers legacy token migration, so call it first
                const authenticated = await window.copilot?.isAuthenticated();
                setIsAuthed(authenticated || false);

                if (!authenticated) return;

                // Load accounts after migration has happened
                const allAccounts = (await window.copilot?.listAccounts()) || [];
                setAccounts(allAccounts);

                if (copilotAccountId) {
                    const found = allAccounts.find(a => a.id === copilotAccountId);
                    setLinkedAccount(found || null);
                    if (!initialIsAuthed) {
                        onAuthSuccess(copilotAccountId);
                    }
                } else if (allAccounts.length > 0) {
                    // Legacy: authenticated but no copilotAccountId on provider yet
                    setLinkedAccount(allAccounts[0]);
                    if (!initialIsAuthed) {
                        onAuthSuccess(allAccounts[0].id);
                    }
                }
            } catch (err) {
                console.error('Failed to check auth status:', err);
            } finally {
                setIsCheckingAuth(false);
            }
        };
        checkAuth();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const reloadAccounts = useCallback(async () => {
        try {
            const allAccounts = (await window.copilot?.listAccounts()) || [];
            setAccounts(allAccounts);
            return allAccounts;
        } catch {
            return [];
        }
    }, []);

    // ── Add account OAuth flow ──────────────────────────────────────────

    const handleStartAddAccount = useCallback(async () => {
        setAddAccountStep('getting_code');
        setError('');
        setShowAccountPicker(false);

        try {
            const response = await window.copilot?.getAuthMessage();
            if (response) {
                setDeviceCode(response.device_code);
                setUserCode(response.user_code);
                setVerificationUri(response.verification_uri);
                setAddAccountStep('waiting_auth');
            } else {
                throw new Error(i18n.t('settings.copilot.failedGetDeviceCode'));
            }
        } catch (err) {
            console.error('Failed to get device code:', err);
            setError(err instanceof Error ? err.message : i18n.t('settings.copilot.failedStartAuth'));
            setAddAccountStep('error');
        }
    }, []);

    const handleCopyCode = useCallback(async () => {
        try {
            await writeTextToClipboard(userCode);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy:', err);
        }
    }, [userCode]);

    const handleOpenVerificationUrl = useCallback(() => {
        if (verificationUri) {
            window.systemFile?.openExternal(verificationUri);
        }
    }, [verificationUri]);

    const handleCompleteAuth = useCallback(async () => {
        if (!deviceCode) return;

        setAddAccountStep('getting_token');
        setError('');

        try {
            const tokenResponse = await window.copilot?.getCopilotToken(deviceCode);

            if (tokenResponse?.access_token) {
                const accountInfo = await window.copilot?.saveCopilotToken(tokenResponse.access_token);

                if (accountInfo) {
                    setLinkedAccount(accountInfo);
                    setIsAuthed(true);
                    setAddAccountStep(null);
                    await reloadAccounts();
                    onAuthSuccess(accountInfo.id);
                } else {
                    throw new Error(i18n.t('settings.copilot.failedSaveToken'));
                }
            } else if (tokenResponse?.error) {
                throw new Error(tokenResponse.error_description || tokenResponse.error);
            } else {
                throw new Error(i18n.t('settings.copilot.failedGetAccessToken'));
            }
        } catch (err) {
            console.error('Failed to get token:', err);
            setError(err instanceof Error ? err.message : i18n.t('settings.copilot.failedCompleteAuth'));
            setAddAccountStep('error');
        }
    }, [deviceCode, onAuthSuccess, reloadAccounts]);

    const handleCancelAddAccount = useCallback(() => {
        setAddAccountStep(null);
        setError('');
        setDeviceCode('');
        setUserCode('');
        setVerificationUri('');
    }, []);

    // ── Account switching ───────────────────────────────────────────────

    const handlePickAccount = useCallback(
        (account: CopilotAccountInfo) => {
            setLinkedAccount(account);
            setIsAuthed(true);
            setShowAccountPicker(false);
            setAddAccountStep(null);
            onAuthSuccess(account.id);
        },
        [onAuthSuccess]
    );

    const handleLogout = useCallback(async () => {
        try {
            setIsAuthed(false);
            setLinkedAccount(null);
            setAddAccountStep(null);
            onLogout();
        } catch (err) {
            console.error('Failed to logout:', err);
        }
    }, [onLogout]);

    const handleRemoveAccount = useCallback(
        async (accountId: string) => {
            try {
                await window.copilot?.removeAccount(accountId);
                const remaining = await reloadAccounts();
                if (linkedAccount?.id === accountId) {
                    if (remaining.length > 0) {
                        // Switch to another account
                        setLinkedAccount(remaining[0]);
                        onAuthSuccess(remaining[0].id);
                    } else {
                        handleLogout();
                    }
                }
            } catch (err) {
                console.error('Failed to remove account:', err);
            }
        },
        [linkedAccount, handleLogout, reloadAccounts, onAuthSuccess]
    );

    // ── OAuth flow UI (shared between initial auth and add-account) ─────

    const renderOAuthFlow = () => {
        if (!addAccountStep) return null;

        return (
            <div className="space-y-4">
                {/* Cancel bar */}
                <div className="flex items-center justify-between">
                    <span className="text-sm font-medium">
                        {isAuthed ? i18n.t('settings.copilot.addAnotherAccount') : i18n.t('settings.copilot.connectAccount')}
                    </span>
                    <Button variant="ghost" size="sm" onClick={handleCancelAddAccount}>
                        <X className="h-4 w-4" />
                    </Button>
                </div>

                {addAccountStep === 'getting_code' && (
                    <div className="flex items-center justify-center py-4">
                        <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                        <span className="ml-2 text-sm text-muted-foreground">{i18n.t('settings.copilot.gettingCode')}</span>
                    </div>
                )}

                {addAccountStep === 'waiting_auth' && (
                    <div className="space-y-4">
                        <div className="rounded-lg border p-4 space-y-3">
                            <div className="flex items-center justify-between">
                                <span className="text-sm font-medium">{i18n.t('settings.copilot.step1')}</span>
                                <Badge variant="outline">{i18n.t('settings.copilot.requiredBadge')}</Badge>
                            </div>
                            <div className="flex items-center gap-2">
                                <code className="flex-1 px-4 py-3 bg-muted rounded-md text-center text-lg font-mono font-bold tracking-widest">{userCode}</code>
                                <Button variant="outline" size="icon" onClick={handleCopyCode}>
                                    {copied ? <Check className="h-4 w-4 text-green-600" /> : <Copy className="h-4 w-4" />}
                                </Button>
                            </div>
                        </div>

                        <div className="rounded-lg border p-4 space-y-3">
                            <div className="flex items-center justify-between">
                                <span className="text-sm font-medium">{i18n.t('settings.copilot.step2')}</span>
                                <Badge variant="outline">{i18n.t('settings.copilot.requiredBadge')}</Badge>
                            </div>
                            <Button variant="outline" onClick={handleOpenVerificationUrl} className="w-full">
                                <ExternalLink className="h-4 w-4 mr-2" />
                                {i18n.t('settings.copilot.openVerificationPage')}
                            </Button>
                        </div>

                        <div className="rounded-lg border p-4 space-y-3">
                            <div className="flex items-center justify-between">
                                <span className="text-sm font-medium">{i18n.t('settings.copilot.step3')}</span>
                                <Badge variant="outline">{i18n.t('settings.copilot.finalStepBadge')}</Badge>
                            </div>
                            <Button onClick={handleCompleteAuth} className="w-full">
                                {i18n.t('settings.copilot.authorizedButton')}
                            </Button>
                        </div>
                    </div>
                )}

                {addAccountStep === 'getting_token' && (
                    <div className="flex items-center justify-center py-4">
                        <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                        <span className="ml-2 text-sm text-muted-foreground">{i18n.t('settings.copilot.completingAuth')}</span>
                    </div>
                )}

                {addAccountStep === 'error' && (
                    <div className="space-y-3">
                        <div className="rounded-lg border border-red-200 dark:border-red-800 bg-red-50 dark:bg-red-950/30 p-4">
                            <p className="text-sm text-red-600 dark:text-red-400">{error || i18n.t('settings.copilot.authError')}</p>
                        </div>
                        <div className="flex gap-2">
                            <Button variant="outline" onClick={handleStartAddAccount} className="flex-1">
                                {i18n.t('settings.copilot.tryAgain')}
                            </Button>
                            <Button variant="outline" onClick={handleCancelAddAccount} className="flex-1">
                                {i18n.t('common.cancel')}
                            </Button>
                        </div>
                    </div>
                )}
            </div>
        );
    };

    // ── Render ───────────────────────────────────────────────────────────

    if (isCheckingAuth) {
        return (
            <div className="flex items-center justify-center py-8">
                <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                <span className="ml-2 text-muted-foreground">{i18n.t('settings.copilot.checkingAuth')}</span>
            </div>
        );
    }

    // Authenticated: always show account card, plus optional add-account flow below
    if (isAuthed && linkedAccount) {
        return (
            <div className="space-y-4">
                {/* Current account card */}
                <div className="space-y-3 p-4 rounded-lg border bg-muted/30 border-border/50">
                    <div className="flex items-center gap-3">
                        <Avatar className="h-10 w-10 shrink-0">
                            <AvatarImage src={linkedAccount.avatar} alt={linkedAccount.username} />
                            <AvatarFallback>
                                <User className="h-5 w-5" />
                            </AvatarFallback>
                        </Avatar>
                        <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-2">
                                <Badge variant="secondary" className="text-xs font-medium">
                                    <Check className="h-3 w-3 mr-1 text-emerald-600 dark:text-emerald-400" />
                                    {i18n.t('settings.copilot.authenticated')}
                                </Badge>
                            </div>
                            <p className="text-sm text-muted-foreground mt-1 truncate">
                                {i18n.t('settings.copilot.signedInAs', { username: linkedAccount.username })}
                            </p>
                        </div>
                    </div>
                    <div className="flex items-center gap-2">
                        {accounts.length > 1 && (
                            <Button variant="outline" size="sm" onClick={() => setShowAccountPicker(!showAccountPicker)}>
                                <Users className="h-4 w-4 mr-2" />
                                {i18n.t('settings.copilot.switch')}
                            </Button>
                        )}
                        {!addAccountStep && (
                            <Button variant="outline" size="sm" onClick={handleStartAddAccount}>
                                <Plus className="h-4 w-4 mr-2" />
                                {i18n.t('settings.copilot.addAccount')}
                            </Button>
                        )}
                        <Button variant="outline" size="sm" onClick={handleLogout}>
                            <LogOut className="h-4 w-4 mr-2" />
                            {i18n.t('settings.copilot.disconnect')}
                        </Button>
                    </div>
                </div>

                {/* Account picker */}
                {showAccountPicker && (
                    <div className="rounded-lg border p-4 space-y-3">
                        <span className="text-sm font-medium">{i18n.t('settings.copilot.switchAccount')}</span>
                        <div className="space-y-2">
                            {accounts.map(account => (
                                <div
                                    key={account.id}
                                    className={`flex items-center gap-3 p-3 rounded-md border cursor-pointer transition-colors ${
                                        linkedAccount.id === account.id ? 'border-primary/50 bg-primary/5' : 'border-border/50 hover:bg-muted/50'
                                    }`}
                                    onClick={() => handlePickAccount(account)}
                                >
                                    <Avatar className="h-8 w-8 shrink-0">
                                        <AvatarImage src={account.avatar} alt={account.username} />
                                        <AvatarFallback>
                                            <User className="h-4 w-4" />
                                        </AvatarFallback>
                                    </Avatar>
                                    <span className="flex-1 text-left text-sm font-medium truncate">@{account.username}</span>
                                    {linkedAccount.id === account.id && (
                                        <Badge variant="secondary" className="text-xs shrink-0">
                                            {i18n.t('settings.copilot.active')}
                                        </Badge>
                                    )}
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-7 px-2 shrink-0 text-muted-foreground hover:text-destructive"
                                        onClick={e => {
                                            e.stopPropagation();
                                            handleRemoveAccount(account.id);
                                        }}
                                    >
                                        <LogOut className="h-3 w-3" />
                                    </Button>
                                </div>
                            ))}
                        </div>
                    </div>
                )}

                {/* Add account OAuth flow — shown below the card */}
                {renderOAuthFlow()}

                <p className="text-xs text-muted-foreground">
                    {i18n.t('settings.copilot.connectedFooter')}
                    {accounts.length > 1 && ` ${i18n.t('settings.copilot.accountsAvailable', { count: accounts.length })}`}
                </p>
            </div>
        );
    }

    // Not authenticated: show initial connect UI
    return (
        <div className="space-y-4">
            <div className="rounded-lg border p-4 bg-muted/30">
                <div className="flex items-start gap-3">
                    <Github className="h-5 w-5 mt-0.5 text-muted-foreground" />
                    <div className="flex-1">
                        <p className="text-sm font-medium">{i18n.t('settings.copilot.authTitle')}</p>
                        <p className="text-xs text-muted-foreground mt-1">{i18n.t('settings.copilot.authDesc')}</p>
                    </div>
                </div>
            </div>

            {/* If there are existing accounts, show option to pick one */}
            {accounts.length > 0 && !addAccountStep && (
                <div className="rounded-lg border p-4 space-y-3">
                    <span className="text-sm font-medium">{i18n.t('settings.copilot.useExistingAccount')}</span>
                    <div className="space-y-2">
                        {accounts.map(account => (
                            <div
                                key={account.id}
                                className="flex items-center gap-3 p-3 rounded-md border border-border/50 cursor-pointer hover:bg-muted/50 transition-colors"
                                onClick={() => handlePickAccount(account)}
                            >
                                <Avatar className="h-8 w-8 shrink-0">
                                    <AvatarImage src={account.avatar} alt={account.username} />
                                    <AvatarFallback>
                                        <User className="h-4 w-4" />
                                    </AvatarFallback>
                                </Avatar>
                                <span className="flex-1 text-left text-sm font-medium truncate">@{account.username}</span>
                                <Button variant="outline" size="sm">
                                    {i18n.t('settings.copilot.use')}
                                </Button>
                            </div>
                        ))}
                    </div>
                    <div className="relative">
                        <div className="absolute inset-0 flex items-center">
                            <span className="w-full border-t" />
                        </div>
                        <div className="relative flex justify-center text-xs uppercase">
                            <span className="bg-background px-2 text-muted-foreground">{i18n.t('settings.copilot.or')}</span>
                        </div>
                    </div>
                </div>
            )}

            {/* OAuth flow or connect button */}
            {addAccountStep ? (
                renderOAuthFlow()
            ) : (
                <Button onClick={handleStartAddAccount} className="w-full">
                    <Github className="h-4 w-4 mr-2" />
                    {accounts.length > 0 ? i18n.t('settings.copilot.connectAnotherAccountTitle') : i18n.t('settings.copilot.connectAccountTitle')}
                </Button>
            )}
        </div>
    );
}

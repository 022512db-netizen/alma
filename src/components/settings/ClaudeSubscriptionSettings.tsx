import { useState, useCallback, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Check, Loader2, LogOut, Sparkles } from 'lucide-react';

interface ClaudeSubscriptionSettingsProps {
    providerId: string;
    isAuthed: boolean;
    onAuthSuccess: () => void;
    onLogout: () => void;
}

type AuthStep = 'idle' | 'authorizing' | 'success' | 'error';

export function ClaudeSubscriptionSettings({ providerId: _providerId, isAuthed: initialIsAuthed, onAuthSuccess, onLogout }: ClaudeSubscriptionSettingsProps) {
    // providerId is passed for future use
    void _providerId;

    const [authStep, setAuthStep] = useState<AuthStep>('idle');
    const [error, setError] = useState<string>('');
    const [isAuthed, setIsAuthed] = useState(initialIsAuthed);
    const [isCheckingAuth, setIsCheckingAuth] = useState(true);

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
                    } else {
                        // Try to refresh token
                        try {
                            await window.claudeSubscription?.refreshTokens();
                            setAuthStep('success');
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
    }, []);

    // Start OAuth flow
    const handleStartAuth = useCallback(async () => {
        setAuthStep('authorizing');
        setError('');

        try {
            // Call authorize() which handles the entire flow:
            // 1. Opens browser to authorization URL
            // 2. Shows dialog for user to paste the code
            // 3. Exchanges code for tokens
            const tokens = await window.claudeSubscription?.authorize();

            if (tokens) {
                setIsAuthed(true);
                setAuthStep('success');
                onAuthSuccess();
            } else {
                throw new Error('Failed to get tokens');
            }
        } catch (err) {
            console.error('Failed to authenticate:', err);
            const errorMessage = err instanceof Error ? err.message : 'Failed to complete authentication';
            // Don't show error for user-cancelled operations
            if (errorMessage.includes('cancelled') || errorMessage.includes('closed')) {
                setAuthStep('idle');
            } else {
                setError(errorMessage);
                setAuthStep('error');
            }
        }
    }, [onAuthSuccess]);

    // Logout
    const handleLogout = useCallback(async () => {
        try {
            await window.claudeSubscription?.logout();
            setIsAuthed(false);
            setAuthStep('idle');
            onLogout();
        } catch (err) {
            console.error('Failed to logout:', err);
        }
    }, [onLogout]);

    // Reset to try again
    const handleReset = useCallback(() => {
        setAuthStep('idle');
        setError('');
    }, []);

    if (isCheckingAuth) {
        return (
            <div className="flex items-center justify-center py-8">
                <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                <span className="ml-2 text-muted-foreground">Checking authentication status...</span>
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
                                    Authenticated
                                </Badge>
                            </div>
                            <p className="text-sm text-muted-foreground mt-1">Connected to Claude Pro/Max</p>
                        </div>
                    </div>
                    <Button variant="outline" size="sm" onClick={handleLogout} className="ml-auto">
                        <LogOut className="h-4 w-4 mr-2" />
                        Logout
                    </Button>
                </div>
                <p className="text-xs text-muted-foreground">Your Claude Pro/Max subscription is connected. You can now use Claude models in your chats.</p>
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
                        <p className="text-sm font-medium">Claude Pro/Max Authentication</p>
                        <p className="text-xs text-muted-foreground mt-1">
                            Connect your Anthropic account to use Claude models through your Pro or Max subscription. You'll be redirected to Anthropic's
                            authorization page, then paste the code back here.
                        </p>
                    </div>
                </div>
            </div>

            {authStep === 'idle' && (
                <Button onClick={handleStartAuth} className="w-full">
                    <Sparkles className="h-4 w-4 mr-2" />
                    Connect Claude Pro/Max
                </Button>
            )}

            {authStep === 'authorizing' && (
                <div className="space-y-4">
                    <div className="rounded-lg border p-4 space-y-3">
                        <div className="flex items-center justify-between">
                            <span className="text-sm font-medium">Authorizing...</span>
                            <Badge variant="outline">In Progress</Badge>
                        </div>
                        <div className="flex items-center justify-center py-4">
                            <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                            <span className="ml-2 text-sm text-muted-foreground">Complete the login in your browser, then paste the code in the dialog.</span>
                        </div>
                    </div>
                    <Button variant="ghost" onClick={handleReset} className="w-full">
                        Cancel
                    </Button>
                </div>
            )}

            {authStep === 'error' && (
                <div className="space-y-3">
                    <div className="rounded-lg border border-red-200 dark:border-red-800 bg-red-50 dark:bg-red-950/30 p-4">
                        <p className="text-sm text-red-600 dark:text-red-400">{error || 'An error occurred during authentication'}</p>
                    </div>
                    <Button variant="outline" onClick={handleReset} className="w-full">
                        Try Again
                    </Button>
                </div>
            )}
        </div>
    );
}

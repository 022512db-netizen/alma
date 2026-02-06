import { useState, useCallback, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Check, Copy, ExternalLink, Github, Loader2, LogOut, User } from 'lucide-react';
import { writeTextToClipboard } from '@/lib/clipboard';

interface GithubCopilotSettingsProps {
    providerId: string;
    isAuthed: boolean;
    onAuthSuccess: () => void;
    onLogout: () => void;
}

interface CopilotUserInfo {
    username: string;
    avatar: string;
}

type AuthStep = 'idle' | 'getting_code' | 'waiting_auth' | 'getting_token' | 'success' | 'error';

export function GithubCopilotSettings({ providerId: _providerId, isAuthed: initialIsAuthed, onAuthSuccess, onLogout }: GithubCopilotSettingsProps) {
    // providerId is passed for future use (e.g., multiple Copilot accounts)
    void _providerId;

    const [authStep, setAuthStep] = useState<AuthStep>('idle');
    const [deviceCode, setDeviceCode] = useState<string>('');
    const [userCode, setUserCode] = useState<string>('');
    const [verificationUri, setVerificationUri] = useState<string>('');
    const [copied, setCopied] = useState(false);
    const [error, setError] = useState<string>('');
    const [isAuthed, setIsAuthed] = useState(initialIsAuthed);
    const [userInfo, setUserInfo] = useState<CopilotUserInfo | null>(null);
    const [isCheckingAuth, setIsCheckingAuth] = useState(true);

    // Check initial authentication status
    useEffect(() => {
        const checkAuth = async () => {
            try {
                const authenticated = await window.copilot?.isAuthenticated();
                setIsAuthed(authenticated || false);
                if (authenticated) {
                    // Try to get user info
                    try {
                        const tokenResponse = await window.copilot?.getToken();
                        if (tokenResponse && !tokenResponse.error) {
                            // Token is valid, we're authenticated
                            setAuthStep('success');
                            // If parent doesn't know about auth yet, notify it
                            // so it can set the placeholder apiKey and fetch models
                            if (!initialIsAuthed) {
                                onAuthSuccess();
                            }
                        }
                    } catch {
                        // Token might be expired, but we're still "authenticated"
                        setAuthStep('success');
                        if (!initialIsAuthed) {
                            onAuthSuccess();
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

    // Step 1: Get device code
    const handleStartAuth = useCallback(async () => {
        setAuthStep('getting_code');
        setError('');

        try {
            const response = await window.copilot?.getAuthMessage();
            if (response) {
                setDeviceCode(response.device_code);
                setUserCode(response.user_code);
                setVerificationUri(response.verification_uri);
                setAuthStep('waiting_auth');
            } else {
                throw new Error('Failed to get device code');
            }
        } catch (err) {
            console.error('Failed to get device code:', err);
            setError(err instanceof Error ? err.message : 'Failed to start authentication');
            setAuthStep('error');
        }
    }, []);

    // Step 2: Copy user code
    const handleCopyCode = useCallback(async () => {
        try {
            await writeTextToClipboard(userCode);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy:', err);
        }
    }, [userCode]);

    // Step 3: Open verification URL
    const handleOpenVerificationUrl = useCallback(() => {
        if (verificationUri) {
            window.systemFile?.openExternal(verificationUri);
        }
    }, [verificationUri]);

    // Step 4: Get token after user authorizes
    const handleGetToken = useCallback(async () => {
        if (!deviceCode) return;

        setAuthStep('getting_token');
        setError('');

        try {
            // Poll for access token
            const tokenResponse = await window.copilot?.getCopilotToken(deviceCode);

            if (tokenResponse?.access_token) {
                // Save the access token
                await window.copilot?.saveCopilotToken(tokenResponse.access_token);

                // Get user info
                const user = await window.copilot?.getUser(tokenResponse.access_token);
                if (user) {
                    setUserInfo({
                        username: user.login,
                        avatar: user.avatar,
                    });
                }

                setIsAuthed(true);
                setAuthStep('success');
                onAuthSuccess();
            } else if (tokenResponse?.error) {
                throw new Error(tokenResponse.error_description || tokenResponse.error);
            } else {
                throw new Error('Failed to get access token');
            }
        } catch (err) {
            console.error('Failed to get token:', err);
            setError(err instanceof Error ? err.message : 'Failed to complete authentication');
            setAuthStep('error');
        }
    }, [deviceCode, onAuthSuccess]);

    // Logout
    const handleLogout = useCallback(async () => {
        try {
            await window.copilot?.logout();
            setIsAuthed(false);
            setUserInfo(null);
            setAuthStep('idle');
            setDeviceCode('');
            setUserCode('');
            setVerificationUri('');
            onLogout();
        } catch (err) {
            console.error('Failed to logout:', err);
        }
    }, [onLogout]);

    // Reset to try again
    const handleReset = useCallback(() => {
        setAuthStep('idle');
        setError('');
        setDeviceCode('');
        setUserCode('');
        setVerificationUri('');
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
                        <Avatar className="h-10 w-10">
                            <AvatarImage src={userInfo?.avatar} alt={userInfo?.username} />
                            <AvatarFallback>
                                <User className="h-5 w-5" />
                            </AvatarFallback>
                        </Avatar>
                        <div>
                            <div className="flex items-center gap-2">
                                <Badge variant="secondary" className="text-xs font-medium">
                                    <Check className="h-3 w-3 mr-1 text-emerald-600 dark:text-emerald-400" />
                                    Authenticated
                                </Badge>
                            </div>
                            {userInfo?.username && <p className="text-sm text-muted-foreground mt-1">Signed in as @{userInfo.username}</p>}
                        </div>
                    </div>
                    <Button variant="outline" size="sm" onClick={handleLogout} className="ml-auto">
                        <LogOut className="h-4 w-4 mr-2" />
                        Logout
                    </Button>
                </div>
                <p className="text-xs text-muted-foreground">Your GitHub Copilot subscription is connected. You can now use Copilot models in your chats.</p>
            </div>
        );
    }

    // Show OAuth flow steps
    return (
        <div className="space-y-4">
            <div className="rounded-lg border p-4 bg-muted/30">
                <div className="flex items-start gap-3">
                    <Github className="h-5 w-5 mt-0.5 text-muted-foreground" />
                    <div className="flex-1">
                        <p className="text-sm font-medium">GitHub Copilot Authentication</p>
                        <p className="text-xs text-muted-foreground mt-1">
                            Connect your GitHub account to use models through your Copilot subscription. You'll need an active GitHub Copilot subscription.
                        </p>
                    </div>
                </div>
            </div>

            {authStep === 'idle' && (
                <Button onClick={handleStartAuth} className="w-full">
                    <Github className="h-4 w-4 mr-2" />
                    Connect GitHub Account
                </Button>
            )}

            {authStep === 'getting_code' && (
                <div className="flex items-center justify-center py-4">
                    <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                    <span className="ml-2 text-sm text-muted-foreground">Getting authorization code...</span>
                </div>
            )}

            {authStep === 'waiting_auth' && (
                <div className="space-y-4">
                    <div className="rounded-lg border p-4 space-y-3">
                        <div className="flex items-center justify-between">
                            <span className="text-sm font-medium">Step 1: Copy this code</span>
                            <Badge variant="outline">Required</Badge>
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
                            <span className="text-sm font-medium">Step 2: Open GitHub & paste the code</span>
                            <Badge variant="outline">Required</Badge>
                        </div>
                        <Button variant="outline" onClick={handleOpenVerificationUrl} className="w-full">
                            <ExternalLink className="h-4 w-4 mr-2" />
                            Open GitHub Verification Page
                        </Button>
                    </div>

                    <div className="rounded-lg border p-4 space-y-3">
                        <div className="flex items-center justify-between">
                            <span className="text-sm font-medium">Step 3: Click here after authorizing</span>
                            <Badge variant="outline">Final step</Badge>
                        </div>
                        <Button onClick={handleGetToken} className="w-full">
                            I've Authorized on GitHub
                        </Button>
                    </div>
                </div>
            )}

            {authStep === 'getting_token' && (
                <div className="flex items-center justify-center py-4">
                    <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                    <span className="ml-2 text-sm text-muted-foreground">Completing authentication...</span>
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

import { useCallback, useEffect, useRef, useState } from 'react';
import { Loader2, ExternalLink, LogOut, CheckCircle2 } from 'lucide-react';
import { Button } from '@/components/ui/button';

interface OpencodeGoBridge {
    startAuthorization(): Promise<{ userCode: string; verificationUri: string; expiresIn: number }>;
    getAuthStatus(): Promise<{ status: 'idle' | 'pending' | 'authorized' | 'denied' | 'expired' | 'error'; error: string | null }>;
    cancelAuthorization(): Promise<void>;
    isAuthenticated(): Promise<boolean>;
    logout(): Promise<void>;
}

const bridge = (): OpencodeGoBridge | undefined => (window as unknown as { opencodeGo?: OpencodeGoBridge }).opencodeGo;

interface OpencodeGoSettingsProps {
    providerId: string;
    isAuthed: boolean;
    onAuthSuccess: () => void;
    onLogout: () => void;
}

export function OpencodeGoSettings({ isAuthed, onAuthSuccess, onLogout }: OpencodeGoSettingsProps) {
    const [authed, setAuthed] = useState(isAuthed);
    const [busy, setBusy] = useState(false);
    const [userCode, setUserCode] = useState<string | null>(null);
    const [verificationUri, setVerificationUri] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);
    const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

    const stopPolling = useCallback(() => {
        if (pollRef.current) {
            clearInterval(pollRef.current);
            pollRef.current = null;
        }
    }, []);

    // Reconcile with the actual stored auth state on mount.
    useEffect(() => {
        void bridge()
            ?.isAuthenticated()
            .then(setAuthed)
            .catch(() => {});
        return () => stopPolling();
    }, [stopPolling]);

    const startLogin = useCallback(async () => {
        const api = bridge();
        if (!api) return;
        setBusy(true);
        setError(null);
        setUserCode(null);
        try {
            const { userCode, verificationUri } = await api.startAuthorization();
            setUserCode(userCode);
            setVerificationUri(verificationUri);
            // Poll for completion.
            stopPolling();
            pollRef.current = setInterval(async () => {
                const { status, error } = await api.getAuthStatus();
                if (status === 'authorized') {
                    stopPolling();
                    setBusy(false);
                    setUserCode(null);
                    setAuthed(true);
                    onAuthSuccess();
                } else if (status === 'denied' || status === 'expired' || status === 'error') {
                    stopPolling();
                    setBusy(false);
                    setUserCode(null);
                    setError(error || `Login ${status}.`);
                }
            }, 2000);
        } catch (err) {
            setBusy(false);
            setError(err instanceof Error ? err.message : 'Failed to start login.');
        }
    }, [onAuthSuccess, stopPolling]);

    const cancel = useCallback(async () => {
        stopPolling();
        await bridge()?.cancelAuthorization();
        setBusy(false);
        setUserCode(null);
        setError(null);
    }, [stopPolling]);

    const logout = useCallback(async () => {
        await bridge()?.logout();
        setAuthed(false);
        onLogout();
    }, [onLogout]);

    if (authed) {
        return (
            <div className="space-y-3">
                <div className="flex items-center gap-2 text-sm text-emerald-600 dark:text-emerald-400">
                    <CheckCircle2 className="size-4" />
                    Signed in to OpenCode Zen
                </div>
                <p className="text-xs text-muted-foreground">
                    Models are served by the OpenCode Zen gateway (<code>opencode.ai/zen/v1</code>). Use “Fetch Models” to refresh the catalog.
                </p>
                <Button variant="outline" size="sm" onClick={logout} className="gap-2">
                    <LogOut className="size-3.5" /> Sign out
                </Button>
            </div>
        );
    }

    return (
        <div className="space-y-3">
            <p className="text-xs text-muted-foreground">
                Sign in with your OpenCode account (device-code flow). A browser window will open — approve the code shown below.
            </p>

            {userCode ? (
                <div className="space-y-2 rounded-lg border border-border/60 bg-muted/30 p-3">
                    <p className="text-xs text-muted-foreground">Enter this code in the browser to authorize:</p>
                    <div className="font-mono text-2xl font-semibold tracking-[0.3em] text-foreground">{userCode}</div>
                    {verificationUri && (
                        <a
                            href={verificationUri}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-1.5 text-xs text-primary hover:underline"
                        >
                            <ExternalLink className="size-3" /> Open the approval page
                        </a>
                    )}
                    <div className="flex items-center gap-2 pt-1 text-xs text-muted-foreground">
                        <Loader2 className="size-3.5 animate-spin" /> Waiting for approval…
                        <button type="button" onClick={cancel} className="ml-2 text-muted-foreground underline hover:text-foreground">
                            cancel
                        </button>
                    </div>
                </div>
            ) : (
                <Button size="sm" onClick={startLogin} disabled={busy} className="gap-2">
                    {busy ? <Loader2 className="size-3.5 animate-spin" /> : null}
                    Sign in with OpenCode
                </Button>
            )}

            {error && <p className="text-xs text-red-500">{error}</p>}
        </div>
    );
}

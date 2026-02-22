import { useState, useEffect, useCallback } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { AppSettings, APIServerInfo } from '@/types';
import { Copy, RefreshCw, Chrome, ChevronDown, ChevronUp, ExternalLink, Check, Loader2, MonitorSmartphone } from 'lucide-react';

interface ChromeRelaySettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface StatusResponse {
    connected: boolean;
    attachedTabs: number[];
    extensionPath: string;
}

// eslint-disable-next-line @typescript-eslint/no-unused-vars
export function ChromeRelaySettings({ settings, onUpdate }: ChromeRelaySettingsProps) {
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [copied, setCopied] = useState(false);
    const [copiedToken, setCopiedToken] = useState(false);
    const [regenerating, setRegenerating] = useState(false);
    const [launching, setLaunching] = useState(false);
    const [showManualInstall, setShowManualInstall] = useState(false);

    useEffect(() => {
        window.apiServer?.getInfo().then((info: APIServerInfo) => {
            setBaseURL(info.baseURL);
        });
    }, []);

    const fetcher = useCallback(
        async (url: string) => {
            if (!baseURL) throw new Error('No base URL');
            const res = await fetch(`${baseURL}${url}`);
            if (!res.ok) throw new Error('Failed to fetch');
            return res.json();
        },
        [baseURL]
    );

    const { data: status } = useSWR<StatusResponse>(baseURL ? '/api/chrome-relay/status' : null, fetcher, {
        refreshInterval: 3000,
        revalidateOnFocus: false,
    });

    const { data: tokenData, mutate: mutateToken } = useSWR<{ token: string }>(baseURL ? '/api/chrome-relay/token' : null, fetcher, {
        revalidateOnFocus: false,
    });

    const handleCopyToken = async () => {
        if (!tokenData?.token) return;
        try {
            await navigator.clipboard.writeText(tokenData.token);
            setCopiedToken(true);
            setTimeout(() => setCopiedToken(false), 2000);
        } catch {
            // ignore
        }
    };

    const handleRegenerateToken = async () => {
        if (!baseURL) return;
        if (!confirm('Are you sure you want to regenerate the auth token? Any connected extensions will need to be updated with the new token.')) return;
        setRegenerating(true);
        try {
            const res = await fetch(`${baseURL}/api/chrome-relay/token/regenerate`, { method: 'POST' });
            if (res.ok) {
                await mutateToken();
            }
        } catch {
            // ignore
        }
        setRegenerating(false);
    };

    const handleLaunchChrome = async () => {
        if (!baseURL) return;
        setLaunching(true);
        try {
            await fetch(`${baseURL}/api/chrome-relay/launch-chrome`, { method: 'POST' });
        } catch {
            // ignore
        }
        setLaunching(false);
    };

    const handleCopyPath = async () => {
        if (!status?.extensionPath) return;
        try {
            await navigator.clipboard.writeText(status.extensionPath);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch {
            // ignore
        }
    };

    const maskedToken = tokenData?.token ? tokenData.token.slice(0, 8) + '...' : '--------';

    return (
        <div className="space-y-6">
            {/* Connection Status */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <MonitorSmartphone size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Connection Status</h3>
                </div>
                <div className="space-y-3">
                    <div className="flex items-center justify-between">
                        <span className="text-sm text-muted-foreground">Status</span>
                        <div className="flex items-center gap-2">
                            <span className={`inline-block h-2 w-2 rounded-full ${status?.connected ? 'bg-green-500' : 'bg-red-500'}`} />
                            <span className="text-sm font-medium">{status?.connected ? 'Connected' : 'Disconnected'}</span>
                        </div>
                    </div>
                    <div className="flex items-center justify-between">
                        <span className="text-sm text-muted-foreground">Attached Tabs</span>
                        <span className="text-sm font-mono">{status?.attachedTabs?.length ?? 0}</span>
                    </div>
                </div>
            </Card>

            {/* Auth Token */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <ExternalLink size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Auth Token</h3>
                </div>
                <div className="space-y-4">
                    <div className="flex items-center gap-3">
                        <code className="flex-1 text-left rounded-md bg-muted px-3 py-2 text-sm font-mono select-all">{maskedToken}</code>
                        <Button variant="outline" size="sm" onClick={handleCopyToken} disabled={!tokenData?.token}>
                            {copiedToken ? <Check size={14} className="mr-1.5" /> : <Copy size={14} className="mr-1.5" />}
                            {copiedToken ? 'Copied' : 'Copy'}
                        </Button>
                        <Button
                            variant="outline"
                            size="sm"
                            onClick={handleRegenerateToken}
                            disabled={regenerating}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {regenerating ? <Loader2 size={14} className="animate-spin mr-1.5" /> : <RefreshCw size={14} className="mr-1.5" />}
                            Regenerate
                        </Button>
                    </div>
                    <p className="text-xs text-muted-foreground">This token is used to authenticate the Chrome extension with Alma. Keep it secret.</p>
                </div>
            </Card>

            {/* Launch Chrome */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <Chrome size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Launch Chrome</h3>
                </div>
                <div className="space-y-4">
                    <p className="text-xs text-muted-foreground">
                        Launch a Chrome instance with the relay extension pre-loaded. The extension will connect automatically.
                    </p>
                    <div className="rounded-md bg-yellow-500/10 border border-yellow-500/30 px-3 py-2">
                        <p className="text-xs text-yellow-600 dark:text-yellow-400">For best results, close all Chrome windows first.</p>
                    </div>
                    <Button variant="outline" onClick={handleLaunchChrome} disabled={launching || !baseURL}>
                        {launching ? (
                            <>
                                <Loader2 size={16} className="animate-spin mr-2" />
                                Launching...
                            </>
                        ) : (
                            <>
                                <Chrome size={16} className="mr-2" />
                                Launch Chrome with Extension
                            </>
                        )}
                    </Button>
                </div>
            </Card>

            {/* Manual Install */}
            <Card className="p-5">
                <button className="flex w-full items-center justify-between text-left" onClick={() => setShowManualInstall(!showManualInstall)}>
                    <div className="flex items-center gap-3">
                        <ExternalLink size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">Manual Install</h3>
                    </div>
                    {showManualInstall ? (
                        <ChevronUp size={18} className="text-muted-foreground" />
                    ) : (
                        <ChevronDown size={18} className="text-muted-foreground" />
                    )}
                </button>

                {showManualInstall && (
                    <div className="mt-4 space-y-4">
                        <div className="space-y-2">
                            <span className="text-sm font-medium">Extension Path</span>
                            <div className="flex items-center gap-2">
                                <code className="flex-1 text-left rounded-md bg-muted px-3 py-2 text-xs font-mono break-all select-all">
                                    {status?.extensionPath || 'Loading...'}
                                </code>
                                <Button variant="outline" size="sm" onClick={handleCopyPath} disabled={!status?.extensionPath}>
                                    {copied ? <Check size={14} className="mr-1.5" /> : <Copy size={14} className="mr-1.5" />}
                                    {copied ? 'Copied' : 'Copy'}
                                </Button>
                            </div>
                        </div>

                        <div className="space-y-2">
                            <span className="text-sm font-medium">Steps</span>
                            <ol className="text-sm text-muted-foreground space-y-2 list-decimal list-inside">
                                <li>Copy the extension path above</li>
                                <li>
                                    Open Chrome and navigate to <code className="rounded bg-muted px-1.5 py-0.5 text-xs font-mono">chrome://extensions</code>
                                </li>
                                <li>
                                    Enable <strong>Developer mode</strong> (toggle in the top-right corner)
                                </li>
                                <li>
                                    Click <strong>Load unpacked</strong> and paste the extension path
                                </li>
                                <li>Open the extension popup and enter the auth token shown above</li>
                            </ol>
                        </div>
                    </div>
                )}
            </Card>

            {/* Attached Tabs */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <MonitorSmartphone size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">Attached Tabs</h3>
                </div>
                <div className="space-y-2">
                    {status?.attachedTabs && status.attachedTabs.length > 0 ? (
                        <div className="flex flex-wrap gap-2">
                            {status.attachedTabs.map(tabId => (
                                <span key={tabId} className="inline-flex items-center px-2.5 py-1 rounded-md bg-muted text-sm font-mono">
                                    Tab {tabId}
                                </span>
                            ))}
                        </div>
                    ) : (
                        <p className="text-sm text-muted-foreground">(none)</p>
                    )}
                </div>
            </Card>
        </div>
    );
}

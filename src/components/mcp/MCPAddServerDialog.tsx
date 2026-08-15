import { useState, useEffect, useCallback } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { Switch } from '@/components/ui/switch';
import { useMCPServers, useI18n } from '@/hooks';
import { Loader2, Plus, Server, Terminal, Settings2, AlertCircle, ClipboardPaste, Globe, Shield, CheckCircle } from 'lucide-react';
import type { MCPServerConfig, MCPRemoteTransport } from '@/types/mcp';

type TransportType = 'stdio' | 'remote';

interface MCPAddServerDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function MCPAddServerDialog({ open, onOpenChange }: MCPAddServerDialogProps) {
    const { t } = useI18n();
    const { createMCPServer } = useMCPServers();

    const [transportType, setTransportType] = useState<TransportType>('stdio');
    const [name, setName] = useState('');
    const [description, setDescription] = useState('');
    // Stdio fields
    const [command, setCommand] = useState('');
    const [args, setArgs] = useState('');
    const [env, setEnv] = useState('');
    // Remote fields
    const [url, setUrl] = useState('');
    const [headers, setHeaders] = useState('');
    const [remoteTransport, setRemoteTransport] = useState<MCPRemoteTransport>('streamable-http');
    const [requiresOAuth, setRequiresOAuth] = useState(false);
    const [oauthCompleted, setOauthCompleted] = useState(false);
    const [isAuthorizing, setIsAuthorizing] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [clipboardError, setClipboardError] = useState<string | null>(null);

    // Generate a temporary server ID for OAuth (based on URL)
    const tempServerId = url.trim() ? `pending:${url.trim()}` : '';

    const resetForm = () => {
        setTransportType('stdio');
        setName('');
        setDescription('');
        setCommand('');
        setArgs('');
        setEnv('');
        setUrl('');
        setHeaders('');
        setRemoteTransport('streamable-http');
        setRequiresOAuth(false);
        setOauthCompleted(false);
        setIsAuthorizing(false);
        setError(null);
        setClipboardError(null);
    };

    // Reset OAuth state when URL changes or OAuth is disabled
    useEffect(() => {
        setOauthCompleted(false);
        setIsAuthorizing(false);
    }, [url, requiresOAuth]);

    // Listen for OAuth callback
    useEffect(() => {
        if (!tempServerId || !window.mcpOAuth) return;

        const unsubscribe = window.mcpOAuth.onAuthCallback((callbackServerId, result) => {
            if (callbackServerId === tempServerId) {
                setIsAuthorizing(false);
                if (result.success) {
                    setOauthCompleted(true);
                    setError(null);
                } else {
                    setError(result.error ?? t('settings.mcp.oauth.error'));
                }
            }
        });

        return unsubscribe;
    }, [tempServerId, t]);

    // Handle OAuth authorization
    const handleAuthorize = useCallback(async () => {
        if (!url.trim() || !window.mcpOAuth) return;

        setIsAuthorizing(true);
        setError(null);

        try {
            const result = await window.mcpOAuth.startAuth(tempServerId, url.trim());
            // Handle the result directly instead of only relying on IPC callback
            setIsAuthorizing(false);
            if (result.success) {
                setOauthCompleted(true);
                setError(null);
            } else {
                setError(result.error ?? t('settings.mcp.oauth.error'));
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : t('settings.mcp.oauth.error'));
            setIsAuthorizing(false);
        }
    }, [url, tempServerId, t]);

    const handleFromClipboard = async () => {
        try {
            if (!window.electronClipboard) {
                setClipboardError(t('settings.mcp.invalidClipboardJson'));
                return;
            }
            const clipboardText = await window.electronClipboard.readText();
            const json = JSON.parse(clipboardText);

            // Helper to apply stdio config
            const applyStdioConfig = (serverName: string, serverConfig: Record<string, unknown>) => {
                setTransportType('stdio');
                setName(serverName);
                if (serverConfig.command) setCommand(serverConfig.command as string);
                if (serverConfig.args && Array.isArray(serverConfig.args)) {
                    setArgs(serverConfig.args.join(' '));
                }
                if (serverConfig.env && typeof serverConfig.env === 'object') {
                    setEnv(
                        Object.entries(serverConfig.env as Record<string, string>)
                            .map(([k, v]) => `${k}=${v}`)
                            .join('\n')
                    );
                }
            };

            // Helper to apply remote config
            const applyRemoteConfig = (serverName: string, serverConfig: Record<string, unknown>) => {
                setTransportType('remote');
                setName(serverName);
                if (serverConfig.url) setUrl(serverConfig.url as string);
                if (serverConfig.headers && typeof serverConfig.headers === 'object') {
                    setHeaders(
                        Object.entries(serverConfig.headers as Record<string, string>)
                            .map(([k, v]) => `${k}: ${v}`)
                            .join('\n')
                    );
                }
            };

            // Handle Claude Desktop format: { "mcpServers": { "server-name": { ... } } }
            if (json.mcpServers && typeof json.mcpServers === 'object') {
                const serverNames = Object.keys(json.mcpServers);
                if (serverNames.length > 0) {
                    const serverName = serverNames[0];
                    const serverConfig = json.mcpServers[serverName];

                    if (serverConfig.url) {
                        applyRemoteConfig(serverName, serverConfig);
                    } else if (serverConfig.command) {
                        applyStdioConfig(serverName, serverConfig);
                    }
                    setClipboardError(null);
                    return;
                }
            }

            // Handle simple format: { "command": "...", ... } or { "url": "...", ... }
            if (json.url) {
                applyRemoteConfig(name || 'MCP Server', json);
                setClipboardError(null);
                return;
            }

            if (json.command) {
                applyStdioConfig(name || 'MCP Server', json);
                setClipboardError(null);
                return;
            }

            setClipboardError(t('settings.mcp.invalidClipboardJson'));
        } catch {
            setClipboardError(t('settings.mcp.invalidClipboardJson'));
        }
    };

    const handleSave = async () => {
        // Validate based on transport type
        if (!name.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        if (transportType === 'stdio' && !command.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        if (transportType === 'remote' && !url.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        setIsSaving(true);
        setError(null);

        try {
            let config: MCPServerConfig;
            const serverUrl = url.trim();

            if (transportType === 'stdio') {
                // Parse environment variables
                const envObj: Record<string, string> = {};
                if (env.trim()) {
                    env.split('\n').forEach(line => {
                        const [key, ...valueParts] = line.split('=');
                        if (key && valueParts.length > 0) {
                            envObj[key.trim()] = valueParts.join('=').trim();
                        }
                    });
                }

                config = {
                    command: command.trim(),
                    args: args.trim() ? args.trim().split(/\s+/) : undefined,
                    env: Object.keys(envObj).length > 0 ? envObj : undefined,
                };
            } else {
                // Parse headers
                const headersObj: Record<string, string> = {};
                if (headers.trim()) {
                    headers.split('\n').forEach(line => {
                        const colonIndex = line.indexOf(':');
                        if (colonIndex > 0) {
                            const key = line.slice(0, colonIndex).trim();
                            const value = line.slice(colonIndex + 1).trim();
                            if (key && value) {
                                headersObj[key] = value;
                            }
                        }
                    });
                }

                config = {
                    url: serverUrl,
                    headers: Object.keys(headersObj).length > 0 ? headersObj : undefined,
                    transport: remoteTransport,
                };
            }

            const serverName = name.trim();
            await createMCPServer({
                name: serverName,
                description: description.trim() || undefined,
                config,
                enabled: true,
            });

            resetForm();
            onOpenChange(false);
        } catch (err) {
            setError(err instanceof Error ? err.message : t('settings.mcp.failedAddServer'));
        } finally {
            setIsSaving(false);
        }
    };

    const isValid = name.trim() && (transportType === 'stdio' ? command.trim() : url.trim() && (!requiresOAuth || oauthCompleted));

    const handleOpenChange = (open: boolean) => {
        if (!open) {
            resetForm();
        }
        onOpenChange(open);
    };

    return (
        <Dialog open={open} onOpenChange={handleOpenChange}>
            <DialogContent className="max-w-md p-0 gap-0 overflow-hidden max-h-[85vh] flex flex-col">
                {/* Header */}
                <div className="bg-muted/50 px-6 py-5 border-b shrink-0">
                    <div className="flex items-start gap-4">
                        <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
                            <Server size={24} />
                        </div>
                        <div className="flex-1 min-w-0">
                            <h2 className="text-lg font-semibold">{t('settings.mcp.addServer')}</h2>
                            <p className="text-sm text-muted-foreground mt-0.5">{t('settings.mcp.addServerDesc')}</p>
                            <Button variant="outline" size="sm" className="mt-2 h-7 text-xs" onClick={handleFromClipboard}>
                                <ClipboardPaste size={12} className="mr-1.5" />
                                {t('settings.mcp.fromClipboard')}
                            </Button>
                            {clipboardError && <p className="mt-1.5 text-xs text-destructive">{clipboardError}</p>}
                        </div>
                    </div>
                </div>

                <div className="flex-1 min-h-0 overflow-y-auto">
                    <div className="px-6 py-4 space-y-5">
                        {/* Basic Info Section */}
                        <div className="space-y-4">
                            <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                <Settings2 size={14} />
                                <span>{t('settings.mcp.basicInformation')}</span>
                            </div>
                            <div className="space-y-3 pl-5 border-l-2 border-muted">
                                <div className="space-y-1.5">
                                    <Label htmlFor="name" className="text-xs">
                                        {t('settings.mcp.serverName')} <span className="text-destructive">*</span>
                                    </Label>
                                    <Input
                                        id="name"
                                        value={name}
                                        onChange={e => setName(e.target.value)}
                                        placeholder={t('settings.mcp.serverNamePlaceholder')}
                                        className="h-9"
                                    />
                                </div>

                                <div className="space-y-1.5">
                                    <Label htmlFor="description" className="text-xs text-muted-foreground">
                                        {t('settings.mcp.serverDescription')}
                                    </Label>
                                    <Input
                                        id="description"
                                        value={description}
                                        onChange={e => setDescription(e.target.value)}
                                        placeholder={t('settings.mcp.serverDescriptionPlaceholder')}
                                        className="h-9"
                                    />
                                </div>
                            </div>
                        </div>

                        {/* Transport Type Selection */}
                        <div className="space-y-3">
                            <Label className="text-xs text-muted-foreground">{t('settings.mcp.transportType')}</Label>
                            <div className="flex gap-2">
                                <Button
                                    type="button"
                                    variant={transportType === 'stdio' ? 'default' : 'outline'}
                                    size="sm"
                                    className="flex-1 h-9"
                                    onClick={() => setTransportType('stdio')}
                                >
                                    <Terminal size={14} className="mr-2" />
                                    Stdio
                                </Button>
                                <Button
                                    type="button"
                                    variant={transportType === 'remote' ? 'default' : 'outline'}
                                    size="sm"
                                    className="flex-1 h-9"
                                    onClick={() => setTransportType('remote')}
                                >
                                    <Globe size={14} className="mr-2" />
                                    Remote
                                </Button>
                            </div>
                        </div>

                        {/* Configuration Section - different for stdio vs remote */}
                        {transportType === 'stdio' ? (
                            <div className="space-y-4">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Terminal size={14} />
                                    <span>{t('settings.mcp.commandConfiguration')}</span>
                                </div>
                                <div className="space-y-3 pl-5 border-l-2 border-muted">
                                    <div className="space-y-1.5">
                                        <Label htmlFor="command" className="text-xs">
                                            {t('settings.mcp.command')} <span className="text-destructive">*</span>
                                        </Label>
                                        <Input
                                            id="command"
                                            value={command}
                                            onChange={e => setCommand(e.target.value)}
                                            placeholder="npx -y @modelcontextprotocol/server-..."
                                            className="h-9 font-mono text-xs"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.commandHint')}</p>
                                    </div>

                                    <div className="space-y-1.5">
                                        <Label htmlFor="args" className="text-xs text-muted-foreground">
                                            {t('settings.mcp.arguments')}
                                        </Label>
                                        <Input
                                            id="args"
                                            value={args}
                                            onChange={e => setArgs(e.target.value)}
                                            placeholder={t('settings.mcp.argumentsPlaceholder')}
                                            className="h-9 font-mono text-xs"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.argumentsHint')}</p>
                                    </div>

                                    <div className="space-y-1.5">
                                        <Label htmlFor="env" className="text-xs text-muted-foreground">
                                            {t('settings.mcp.envVars')}
                                        </Label>
                                        <Textarea
                                            id="env"
                                            value={env}
                                            onChange={e => setEnv(e.target.value)}
                                            placeholder={'KEY=value\nANOTHER_KEY=another_value'}
                                            className="font-mono text-xs min-h-[72px] resize-none"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.envVarsHint')}</p>
                                    </div>
                                </div>
                            </div>
                        ) : (
                            <div className="space-y-4">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Globe size={14} />
                                    <span>{t('settings.mcp.remoteConfiguration')}</span>
                                </div>
                                <div className="space-y-3 pl-5 border-l-2 border-muted">
                                    <div className="space-y-1.5">
                                        <Label htmlFor="url" className="text-xs">
                                            URL <span className="text-destructive">*</span>
                                        </Label>
                                        <Input
                                            id="url"
                                            value={url}
                                            onChange={e => setUrl(e.target.value)}
                                            placeholder="https://api.example.com/mcp/"
                                            className="h-9 font-mono text-xs"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.urlHint')}</p>
                                    </div>

                                    {/* Remote Transport Type Selection */}
                                    <div className="space-y-1.5">
                                        <Label className="text-xs text-muted-foreground">{t('settings.mcp.remoteTransportType')}</Label>
                                        <div className="flex gap-2">
                                            <Button
                                                type="button"
                                                variant={remoteTransport === 'streamable-http' ? 'default' : 'outline'}
                                                size="sm"
                                                className="flex-1 h-8 text-xs"
                                                onClick={() => setRemoteTransport('streamable-http')}
                                            >
                                                Streamable HTTP
                                            </Button>
                                            <Button
                                                type="button"
                                                variant={remoteTransport === 'sse' ? 'default' : 'outline'}
                                                size="sm"
                                                className="flex-1 h-8 text-xs"
                                                onClick={() => setRemoteTransport('sse')}
                                            >
                                                SSE
                                            </Button>
                                        </div>
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.remoteTransportHint')}</p>
                                    </div>

                                    <div className="space-y-1.5">
                                        <Label htmlFor="headers" className="text-xs text-muted-foreground">
                                            {t('settings.mcp.headers')}
                                        </Label>
                                        <Textarea
                                            id="headers"
                                            value={headers}
                                            onChange={e => setHeaders(e.target.value)}
                                            placeholder={'Authorization: Bearer your-token\nContent-Type: application/json'}
                                            className="font-mono text-xs min-h-[72px] resize-none"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.headersHint')}</p>
                                    </div>

                                    {/* OAuth Toggle */}
                                    <div className="space-y-2">
                                        <div className="flex items-center justify-between p-2.5 rounded-lg bg-muted/50 border">
                                            <div className="flex items-start gap-2">
                                                <Shield size={14} className="text-primary mt-0.5 shrink-0" />
                                                <div className="text-[11px]">
                                                    <span className="font-medium text-foreground">{t('settings.mcp.oauth.requiresOAuth')}</span>
                                                    <br />
                                                    <span className="text-muted-foreground">{t('settings.mcp.oauth.requiresOAuthHint')}</span>
                                                </div>
                                            </div>
                                            <Switch checked={requiresOAuth} onCheckedChange={setRequiresOAuth} />
                                        </div>

                                        {/* OAuth Authorize Button - shown when OAuth is required */}
                                        {requiresOAuth && (
                                            <div className="flex items-center justify-between p-2.5 rounded-lg border bg-background">
                                                {oauthCompleted ? (
                                                    <div className="flex items-center gap-2 text-emerald-600">
                                                        <CheckCircle size={14} />
                                                        <span className="text-xs font-medium">{t('settings.mcp.oauth.authorized')}</span>
                                                    </div>
                                                ) : (
                                                    <span className="text-xs text-muted-foreground">{t('settings.mcp.oauth.notAuthorizedYet')}</span>
                                                )}
                                                <Button
                                                    type="button"
                                                    variant={oauthCompleted ? 'outline' : 'default'}
                                                    size="sm"
                                                    className="h-7 text-xs"
                                                    onClick={handleAuthorize}
                                                    disabled={!url.trim() || isAuthorizing}
                                                >
                                                    {isAuthorizing ? (
                                                        <>
                                                            <Loader2 size={12} className="mr-1.5 animate-spin" />
                                                            {t('settings.mcp.oauth.authorizing')}
                                                        </>
                                                    ) : oauthCompleted ? (
                                                        <>
                                                            <Shield size={12} className="mr-1.5" />
                                                            {t('settings.mcp.oauth.reauthorize')}
                                                        </>
                                                    ) : (
                                                        <>
                                                            <Shield size={12} className="mr-1.5" />
                                                            {t('settings.mcp.oauth.authorize')}
                                                        </>
                                                    )}
                                                </Button>
                                            </div>
                                        )}
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Error Display */}
                        {error && (
                            <div className="flex items-center gap-2 text-destructive text-sm bg-destructive/10 rounded-lg px-3 py-2">
                                <AlertCircle size={16} className="shrink-0" />
                                <span>{error}</span>
                            </div>
                        )}
                    </div>
                </div>

                <DialogFooter className="px-6 py-4 border-t bg-muted/30 shrink-0">
                    <Button variant="outline" onClick={() => handleOpenChange(false)} disabled={isSaving}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleSave} disabled={isSaving || !isValid}>
                        {isSaving ? <Loader2 size={16} className="mr-2 animate-spin" /> : <Plus size={16} className="mr-2" />}
                        {t('common.add')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

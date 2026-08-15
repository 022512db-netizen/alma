import { useState } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { useMCPServers, useI18n } from '@/hooks';
import type { MCPInstalledServer, MCPServerConfig, MCPRemoteTransport } from '@/types/mcp';
import { isStdioConfig, isRemoteConfig } from '@/types/mcp';
import { Loader2, Server, Terminal, Settings2, AlertCircle, Save, Globe } from 'lucide-react';

interface MCPServerEditDialogProps {
    server: MCPInstalledServer;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function MCPServerEditDialog({ server, open, onOpenChange }: MCPServerEditDialogProps) {
    const { t } = useI18n();
    const { updateMCPServer } = useMCPServers();

    // Determine if this is a stdio or remote config
    const isStdio = isStdioConfig(server.config);

    // Get initial values based on config type
    const getStdioDefaults = () => {
        if (isStdioConfig(server.config)) {
            return {
                command: server.config.command,
                args: server.config.args?.join(' ') || '',
                env: server.config.env
                    ? Object.entries(server.config.env)
                          .map(([k, v]) => `${k}=${v}`)
                          .join('\n')
                    : '',
            };
        }
        return { command: '', args: '', env: '' };
    };

    const getRemoteDefaults = () => {
        if (isRemoteConfig(server.config)) {
            return {
                url: server.config.url,
                headers: server.config.headers
                    ? Object.entries(server.config.headers)
                          .map(([k, v]) => `${k}: ${v}`)
                          .join('\n')
                    : '',
                transport: server.config.transport || 'streamable-http',
            };
        }
        return { url: '', headers: '', transport: 'streamable-http' as MCPRemoteTransport };
    };

    const stdioDefaults = getStdioDefaults();
    const remoteDefaults = getRemoteDefaults();

    const [name, setName] = useState(server.name);
    const [description, setDescription] = useState(server.description || '');

    // Stdio config fields
    const [command, setCommand] = useState(stdioDefaults.command);
    const [args, setArgs] = useState(stdioDefaults.args);
    const [env, setEnv] = useState(stdioDefaults.env);

    // Remote config fields
    const [url, setUrl] = useState(remoteDefaults.url);
    const [headers, setHeaders] = useState(remoteDefaults.headers);
    const [remoteTransport, setRemoteTransport] = useState<MCPRemoteTransport>(remoteDefaults.transport);

    const [isSaving, setIsSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const handleSave = async () => {
        // Validate based on config type
        if (!name.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        if (isStdio && !command.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        if (!isStdio && !url.trim()) {
            setError(t('settings.mcp.requiredFieldsError'));
            return;
        }

        setIsSaving(true);
        setError(null);

        try {
            let config: MCPServerConfig;

            if (isStdio) {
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
                    url: url.trim(),
                    headers: Object.keys(headersObj).length > 0 ? headersObj : undefined,
                    transport: remoteTransport,
                };
            }

            await updateMCPServer(server.id, {
                name: name.trim(),
                description: description.trim() || undefined,
                config,
            });

            onOpenChange(false);
        } catch (err) {
            setError(err instanceof Error ? err.message : t('settings.mcp.failedSave'));
        } finally {
            setIsSaving(false);
        }
    };

    const isValid = name.trim() && (isStdio ? command.trim() : url.trim());

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-md p-0 gap-0 overflow-hidden max-h-[85vh] flex flex-col">
                {/* Header */}
                <div className="bg-muted/50 px-6 py-5 border-b shrink-0">
                    <div className="flex items-start gap-4">
                        <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
                            <Server size={24} />
                        </div>
                        <div className="flex-1 min-w-0">
                            <h2 className="text-lg font-semibold">{t('settings.mcp.editServer')}</h2>
                            <p className="text-sm text-muted-foreground mt-0.5">{t('settings.mcp.editServerDesc')}</p>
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

                        {/* Configuration Section - different for stdio vs remote */}
                        {isStdio ? (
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
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.endpointUrlDesc')}</p>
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
                                            placeholder={'Authorization: Bearer token\nContent-Type: application/json'}
                                            className="font-mono text-xs min-h-[72px] resize-none"
                                        />
                                        <p className="text-[11px] text-muted-foreground">{t('settings.mcp.headersHint')}</p>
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
                    <Button variant="outline" onClick={() => onOpenChange(false)} disabled={isSaving}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleSave} disabled={isSaving || !isValid}>
                        {isSaving ? <Loader2 size={16} className="mr-2 animate-spin" /> : <Save size={16} className="mr-2" />}
                        {t('common.save')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

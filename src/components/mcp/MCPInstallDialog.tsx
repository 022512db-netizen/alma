import { useState, useMemo, useEffect } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Badge } from '@/components/ui/badge';
import { useI18n, useMCPServers } from '@/hooks';
import type { MCPRegistryServer, MCPInstallationMethod, MCPServerConfig, MCPStdioConfig, MCPRemoteConfig } from '@/types/mcp';
import { isStdioConfig, isRemoteConfig } from '@/types/mcp';
import { Loader2, AlertCircle, Download, Server, CheckCircle, ExternalLink } from 'lucide-react';

// Helper to parse config which can be either a string or object in the registry
function parseConfig(config: string | MCPServerConfig | undefined): MCPServerConfig | null {
    if (!config) return null;
    if (typeof config === 'string') {
        try {
            return JSON.parse(config);
        } catch {
            return null;
        }
    }
    return config;
}

interface MCPInstallDialogProps {
    server: MCPRegistryServer;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function MCPInstallDialog({ server, open, onOpenChange }: MCPInstallDialogProps) {
    const { t } = useI18n();
    const { createMCPServer, mutate: mutateMCPServers } = useMCPServers();

    const [selectedMethod, setSelectedMethod] = useState<MCPInstallationMethod | null>(server.installations?.[0] || null);
    const [parameters, setParameters] = useState<Record<string, string>>({});
    const [isInstalling, setIsInstalling] = useState(false);
    const [error, setError] = useState<string | null>(null);

    // Reset state when server changes to prevent parameters from carrying over between different MCP servers
    useEffect(() => {
        setSelectedMethod(server.installations?.[0] || null);
        setParameters({});
        setError(null);
        setIsInstalling(false);
    }, [server]);

    const handleMethodChange = (methodName: string) => {
        const method = server.installations?.find(m => m.name === methodName);
        setSelectedMethod(method || null);
        setParameters({});
    };

    const handleParameterChange = (paramName: string, value: string) => {
        setParameters(prev => ({ ...prev, [paramName]: value }));
    };

    // Parse the config from the selected method (can be string or object in registry)
    const parsedConfig = useMemo(() => parseConfig(selectedMethod?.config as string | MCPServerConfig | undefined), [selectedMethod?.config]);

    // Check if config is valid (has either command for stdio or url for remote)
    const isConfigValid = parsedConfig && (isStdioConfig(parsedConfig) || isRemoteConfig(parsedConfig));

    const handleInstall = async () => {
        if (!parsedConfig || !isConfigValid) return;

        setIsInstalling(true);
        setError(null);

        try {
            let finalConfig: MCPServerConfig;

            if (isStdioConfig(parsedConfig)) {
                // Handle stdio transport (command-based)
                let command = parsedConfig.command;
                let args = parsedConfig.args ? [...parsedConfig.args] : [];
                const env = parsedConfig.env ? { ...parsedConfig.env } : undefined;

                // Replace parameters in command, args, and env
                for (const [key, value] of Object.entries(parameters)) {
                    const placeholder = `\${${key}}`;
                    command = command.replace(placeholder, value);
                    args = args.map(arg => arg.replace(placeholder, value));
                    if (env) {
                        for (const envKey of Object.keys(env)) {
                            env[envKey] = env[envKey].replace(placeholder, value);
                        }
                    }
                }

                finalConfig = {
                    command,
                    args: args.length > 0 ? args : undefined,
                    env,
                } as MCPStdioConfig;
            } else {
                // Handle remote transport (HTTP-based)
                let url = (parsedConfig as MCPRemoteConfig).url;
                const headers = (parsedConfig as MCPRemoteConfig).headers ? { ...(parsedConfig as MCPRemoteConfig).headers } : undefined;

                // Replace parameters in url and headers
                for (const [key, value] of Object.entries(parameters)) {
                    const placeholder = `\${${key}}`;
                    url = url.replace(placeholder, value);
                    if (headers) {
                        for (const headerKey of Object.keys(headers)) {
                            headers[headerKey] = headers[headerKey].replace(placeholder, value);
                        }
                    }
                }

                finalConfig = {
                    url,
                    headers,
                } as MCPRemoteConfig;
            }

            await createMCPServer({
                registryId: server.id,
                name: server.name,
                description: server.description,
                config: finalConfig,
                enabled: true,
            });

            await mutateMCPServers();
            onOpenChange(false);
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Installation failed');
        } finally {
            setIsInstalling(false);
        }
    };

    const requiredParams = selectedMethod?.parameters?.filter(p => p.required) || [];
    const optionalParams = selectedMethod?.parameters?.filter(p => !p.required) || [];
    const allParamsFilled = requiredParams.every(p => parameters[p.key || p.name]?.trim());

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-md p-0 gap-0 overflow-hidden max-h-[85vh] flex flex-col">
                {/* Header with server info */}
                <div className="bg-muted/50 px-6 py-5 border-b shrink-0">
                    <div className="flex items-start gap-4">
                        <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
                            <Server size={24} />
                        </div>
                        <div className="flex-1 min-w-0">
                            <div className="flex items-center gap-2 flex-wrap">
                                <h2 className="text-lg font-semibold truncate">{server.name}</h2>
                                {server.verified && (
                                    <Badge variant="secondary" className="text-xs gap-1 shrink-0">
                                        <CheckCircle size={10} />
                                        {t('settings.mcp.verified')}
                                    </Badge>
                                )}
                            </div>
                            <p className="text-sm text-muted-foreground mt-0.5">
                                {t('settings.mcp.by')} {server.author}
                            </p>
                            {server.description && <p className="text-sm text-muted-foreground mt-2 line-clamp-2">{server.description}</p>}
                            {server.url && (
                                <Button
                                    variant="link"
                                    size="sm"
                                    className="h-auto p-0 mt-1 text-xs"
                                    onClick={() => window.systemFile?.openExternal(server.url!)}
                                >
                                    <ExternalLink size={12} className="mr-1" />
                                    {t('settings.mcp.viewDocs')}
                                </Button>
                            )}
                        </div>
                    </div>
                </div>

                <div className="flex-1 min-h-0 overflow-y-auto">
                    <div className="px-6 py-4 space-y-5">
                        {/* Installation Method Selection */}
                        {server.installations && server.installations.length > 1 && (
                            <div className="space-y-2">
                                <Label className="text-sm font-medium">{t('settings.mcp.installationMethod')}</Label>
                                <Select value={selectedMethod?.name} onValueChange={handleMethodChange}>
                                    <SelectTrigger className="h-9">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {server.installations.map(method => (
                                            <SelectItem key={method.name} value={method.name}>
                                                {method.name}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                                {selectedMethod?.description && <p className="text-xs text-muted-foreground">{selectedMethod.description}</p>}
                            </div>
                        )}

                        {/* Prerequisites */}
                        {selectedMethod?.prerequisites && selectedMethod.prerequisites.length > 0 && (
                            <div className="space-y-2">
                                <Label className="text-sm font-medium">{t('settings.mcp.prerequisites')}</Label>
                                <div className="flex flex-wrap gap-1.5">
                                    {selectedMethod.prerequisites.map(prereq => (
                                        <Badge key={prereq} variant="outline" className="text-xs font-mono">
                                            {prereq}
                                        </Badge>
                                    ))}
                                </div>
                            </div>
                        )}

                        {/* Required Parameters */}
                        {requiredParams.length > 0 && (
                            <div className="space-y-3">
                                <Label className="text-sm font-medium">{t('settings.mcp.requiredParams')}</Label>
                                {requiredParams.map(param => {
                                    const paramKey = param.key || param.name;
                                    return (
                                        <div key={paramKey} className="space-y-1.5">
                                            <Label className="text-xs text-muted-foreground">{param.name}</Label>
                                            <Input
                                                value={parameters[paramKey] || ''}
                                                onChange={e => handleParameterChange(paramKey, e.target.value)}
                                                placeholder={param.placeholder || param.default || param.description}
                                                className="h-9"
                                            />
                                            {param.description && <p className="text-xs text-muted-foreground">{param.description}</p>}
                                        </div>
                                    );
                                })}
                            </div>
                        )}

                        {/* Optional Parameters */}
                        {optionalParams.length > 0 && (
                            <div className="space-y-3">
                                <Label className="text-xs text-muted-foreground uppercase tracking-wider">{t('settings.mcp.optionalParams')}</Label>
                                {optionalParams.map(param => {
                                    const paramKey = param.key || param.name;
                                    return (
                                        <div key={paramKey} className="space-y-1.5">
                                            <Label className="text-xs text-muted-foreground">{param.name}</Label>
                                            <Input
                                                value={parameters[paramKey] || ''}
                                                onChange={e => handleParameterChange(paramKey, e.target.value)}
                                                placeholder={param.placeholder || param.default || param.description}
                                                className="h-9"
                                            />
                                            {param.description && <p className="text-xs text-muted-foreground">{param.description}</p>}
                                        </div>
                                    );
                                })}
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
                    <Button variant="outline" onClick={() => onOpenChange(false)} disabled={isInstalling}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleInstall} disabled={isInstalling || !isConfigValid || !allParamsFilled}>
                        {isInstalling ? (
                            <>
                                <Loader2 size={16} className="mr-2 animate-spin" />
                                {t('settings.mcp.installing')}
                            </>
                        ) : (
                            <>
                                <Download size={16} className="mr-2" />
                                {t('settings.mcp.install')}
                            </>
                        )}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

import { useState } from 'react';
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Badge } from '@/components/ui/badge';
import { useI18n, useMCPMarketplace, useMCPServers } from '@/hooks';
import type { MCPRegistryServer, MCPInstallationMethod } from '@/types/mcp';
import { Loader2, AlertCircle, Terminal, Bot, Server, CheckCircle, ExternalLink } from 'lucide-react';
import { cn } from '@/lib/utils';

interface MCPInstallDialogProps {
    server: MCPRegistryServer;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function MCPInstallDialog({ server, open, onOpenChange }: MCPInstallDialogProps) {
    const { t } = useI18n();
    const { installViaAgent } = useMCPMarketplace();
    const { createMCPServer, mutate: mutateMCPServers } = useMCPServers();

    const [selectedMethod, setSelectedMethod] = useState<MCPInstallationMethod | null>(server.installations?.[0] || null);
    const [parameters, setParameters] = useState<Record<string, string>>({});
    const [installMode, setInstallMode] = useState<'manual' | 'agent'>('agent');
    const [isInstalling, setIsInstalling] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const handleMethodChange = (methodName: string) => {
        const method = server.installations?.find(m => m.name === methodName);
        setSelectedMethod(method || null);
        setParameters({});
    };

    const handleParameterChange = (paramName: string, value: string) => {
        setParameters(prev => ({ ...prev, [paramName]: value }));
    };

    const handleInstallViaAgent = async () => {
        if (!selectedMethod) return;

        setIsInstalling(true);
        setError(null);

        try {
            const result = await installViaAgent(server, selectedMethod, parameters);
            if (result.success && result.threadId) {
                onOpenChange(false);
                // Navigate to the chat thread via IPC (settings window doesn't have Router)
                window.settingsWindow?.navigateToThread(result.threadId);
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Installation failed');
        } finally {
            setIsInstalling(false);
        }
    };

    const handleManualInstall = async () => {
        if (!selectedMethod?.config) return;

        setIsInstalling(true);
        setError(null);

        try {
            // Build the final config with parameters replaced
            let command = selectedMethod.config.command || '';
            let args = selectedMethod.config.args ? [...selectedMethod.config.args] : [];

            // Replace parameters in command and args
            for (const [key, value] of Object.entries(parameters)) {
                const placeholder = `\${${key}}`;
                command = command.replace(placeholder, value);
                args = args.map(arg => arg.replace(placeholder, value));
            }

            await createMCPServer({
                registryId: server.id,
                name: server.name,
                description: server.description,
                config: {
                    command,
                    args: args.length > 0 ? args : undefined,
                    env: selectedMethod.config.env,
                },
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

    const handleInstall = () => {
        if (installMode === 'agent') {
            handleInstallViaAgent();
        } else {
            handleManualInstall();
        }
    };

    const requiredParams = selectedMethod?.parameters?.filter(p => p.required) || [];
    const optionalParams = selectedMethod?.parameters?.filter(p => !p.required) || [];
    const allParamsFilled = requiredParams.every(p => parameters[p.name]?.trim());

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-md p-0 gap-0 overflow-hidden max-h-[85vh] flex flex-col">
                {/* Header with server info */}
                <div className="bg-gradient-to-br from-primary/5 via-primary/10 to-primary/5 px-6 py-5 border-b shrink-0">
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

                        {/* Installation Mode */}
                        <div className="space-y-3">
                            <Label className="text-sm font-medium">{t('settings.mcp.installMode')}</Label>
                            <div className="grid grid-cols-2 gap-3">
                                <button
                                    type="button"
                                    onClick={() => setInstallMode('agent')}
                                    className={cn(
                                        'relative flex flex-col items-center gap-2 rounded-lg border-2 p-4 transition-all',
                                        'hover:border-primary/50 hover:bg-primary/5',
                                        installMode === 'agent' ? 'border-primary bg-primary/5 shadow-sm' : 'border-muted bg-background'
                                    )}
                                >
                                    <div
                                        className={cn(
                                            'flex h-10 w-10 items-center justify-center rounded-full',
                                            installMode === 'agent' ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground'
                                        )}
                                    >
                                        <Bot size={20} />
                                    </div>
                                    <span className={cn('text-sm font-medium', installMode === 'agent' && 'text-primary')}>
                                        {t('settings.mcp.agentInstall')}
                                    </span>
                                    {installMode === 'agent' && (
                                        <div className="absolute -top-1 -right-1 h-4 w-4 rounded-full bg-primary flex items-center justify-center">
                                            <CheckCircle size={12} className="text-primary-foreground" />
                                        </div>
                                    )}
                                </button>
                                <button
                                    type="button"
                                    onClick={() => setInstallMode('manual')}
                                    className={cn(
                                        'relative flex flex-col items-center gap-2 rounded-lg border-2 p-4 transition-all',
                                        'hover:border-primary/50 hover:bg-primary/5',
                                        installMode === 'manual' ? 'border-primary bg-primary/5 shadow-sm' : 'border-muted bg-background'
                                    )}
                                >
                                    <div
                                        className={cn(
                                            'flex h-10 w-10 items-center justify-center rounded-full',
                                            installMode === 'manual' ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground'
                                        )}
                                    >
                                        <Terminal size={20} />
                                    </div>
                                    <span className={cn('text-sm font-medium', installMode === 'manual' && 'text-primary')}>
                                        {t('settings.mcp.manualInstall')}
                                    </span>
                                    {installMode === 'manual' && (
                                        <div className="absolute -top-1 -right-1 h-4 w-4 rounded-full bg-primary flex items-center justify-center">
                                            <CheckCircle size={12} className="text-primary-foreground" />
                                        </div>
                                    )}
                                </button>
                            </div>
                            <p className="text-xs text-muted-foreground text-center">
                                {installMode === 'agent' ? t('settings.mcp.agentInstallDesc') : t('settings.mcp.manualInstallDesc')}
                            </p>
                        </div>

                        {/* Required Parameters */}
                        {requiredParams.length > 0 && (
                            <div className="space-y-3">
                                <Label className="text-sm font-medium">{t('settings.mcp.requiredParams')}</Label>
                                {requiredParams.map(param => (
                                    <div key={param.name} className="space-y-1.5">
                                        <Label className="text-xs text-muted-foreground">{param.name}</Label>
                                        <Input
                                            value={parameters[param.name] || ''}
                                            onChange={e => handleParameterChange(param.name, e.target.value)}
                                            placeholder={param.default || param.description}
                                            className="h-9"
                                        />
                                        {param.description && <p className="text-xs text-muted-foreground">{param.description}</p>}
                                    </div>
                                ))}
                            </div>
                        )}

                        {/* Optional Parameters */}
                        {optionalParams.length > 0 && (
                            <div className="space-y-3">
                                <Label className="text-xs text-muted-foreground uppercase tracking-wider">{t('settings.mcp.optionalParams')}</Label>
                                {optionalParams.map(param => (
                                    <div key={param.name} className="space-y-1.5">
                                        <Label className="text-xs text-muted-foreground">{param.name}</Label>
                                        <Input
                                            value={parameters[param.name] || ''}
                                            onChange={e => handleParameterChange(param.name, e.target.value)}
                                            placeholder={param.default || param.description}
                                            className="h-9"
                                        />
                                        {param.description && <p className="text-xs text-muted-foreground">{param.description}</p>}
                                    </div>
                                ))}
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
                    <Button onClick={handleInstall} disabled={isInstalling || !selectedMethod || !allParamsFilled}>
                        {isInstalling ? (
                            <>
                                <Loader2 size={16} className="mr-2 animate-spin" />
                                {t('settings.mcp.installing')}
                            </>
                        ) : (
                            <>
                                {installMode === 'agent' ? <Bot size={16} className="mr-2" /> : <Terminal size={16} className="mr-2" />}
                                {t('settings.mcp.install')}
                            </>
                        )}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

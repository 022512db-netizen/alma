import { useState, useEffect, useMemo, useCallback } from 'react';
import i18n from '@/lib/i18n';
import { Card } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useProviders } from '@/hooks';
import { apiClient, settingsApiService, ModelWithCapabilities } from '@/services';
import { type ProviderType } from '@/components/ui/provider-logo';
import { Bot, Cpu, Activity, FolderOpen, LogOut, RefreshCw } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { ChannelWorkspaceBindings } from './ChannelWorkspaceBindings';

interface WeixinSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface WeixinStatus {
    running: boolean;
    loggedIn: boolean;
    startedAt: number | null;
    lastEventTime: number | null;
    logFile: string;
    bridgeLogFile: string;
}

interface WeixinQRCode {
    qrcode: string | null;
    expired: boolean;
    loggedIn: boolean;
}

function formatTimeAgo(timestamp: number | null): string {
    if (!timestamp) return '—';
    const seconds = Math.floor((Date.now() - timestamp) / 1000);
    if (seconds < 60) return i18n.t('settings.weixin.secondsAgo', { seconds });
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) return i18n.t('settings.weixin.minutesAgo', { minutes });
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return i18n.t('settings.weixin.hoursMinutesAgo', { hours, minutes: minutes % 60 });
    const days = Math.floor(hours / 24);
    return i18n.t('settings.weixin.daysHoursAgo', { days, hours: hours % 24 });
}

export function WeixinSettings({ settings, onUpdate }: WeixinSettingsProps) {
    const [status, setStatus] = useState<WeixinStatus | null>(null);
    const [qrCode, setQrCode] = useState<WeixinQRCode | null>(null);
    const [qrLoading, setQrLoading] = useState(false);
    const [loggingOut, setLoggingOut] = useState(false);

    const weixin = settings.weixin || { enabled: false, defaultModel: '' };
    const { providers } = useProviders();

    // Fetch bot status
    const fetchStatus = useCallback(async () => {
        try {
            const s = await settingsApiService.getWeixinStatus();
            setStatus(s);
        } catch {
            setStatus(null);
        }
    }, []);

    useEffect(() => {
        if (!weixin.enabled) {
            setStatus(null);
            return;
        }
        fetchStatus();
        const timer = setInterval(fetchStatus, 5000);
        return () => clearInterval(timer);
    }, [weixin.enabled, fetchStatus]);

    // Fetch QR code for login
    const fetchQrCode = useCallback(async () => {
        setQrLoading(true);
        try {
            const qr = await settingsApiService.getWeixinQRCode();
            setQrCode(qr);
            if (qr.loggedIn) {
                // Already logged in, refresh status
                fetchStatus();
            }
        } catch {
            setQrCode(null);
        } finally {
            setQrLoading(false);
        }
    }, [fetchStatus]);

    // Poll QR code status while waiting for scan or QR generation
    useEffect(() => {
        if (!weixin.enabled || !qrCode || qrCode.loggedIn || qrCode.expired) return;

        const timer = setInterval(async () => {
            try {
                const qr = await settingsApiService.getWeixinQRCode();
                setQrCode(qr);
                if (qr.loggedIn) {
                    fetchStatus();
                }
            } catch {
                // ignore
            }
        }, 3000);
        return () => clearInterval(timer);
    }, [weixin.enabled, qrCode, fetchStatus]);

    // Build model options from enabled providers
    const [providerModels, setProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    useEffect(() => {
        const enabledProviders = providers.filter(p => {
            if (!p.enabled) return false;
            if (p.type === 'plugin') return p.isAuthenticated;
            return !!p.apiKey;
        });
        if (enabledProviders.length === 0) return;
        Promise.all(
            enabledProviders.map(async provider => {
                try {
                    const resp = await apiClient.getProviderModels(provider.id);
                    return { providerId: provider.id, models: resp.models || [] };
                } catch {
                    return {
                        providerId: provider.id,
                        // eslint-disable-next-line @typescript-eslint/no-explicit-any
                        models: (provider.availableModels || []).map((m: any) => ({
                            id: m.id || m,
                            name: m.name || m.id || m,
                            capabilities: {},
                        })) as ModelWithCapabilities[],
                    };
                }
            })
        ).then(results => {
            const map: Record<string, ModelWithCapabilities[]> = {};
            for (const r of results) map[r.providerId] = r.models;
            setProviderModels(map);
        });
    }, [providers]);

    const modelOptions = useMemo(() => {
        const options: ModelOption[] = [];
        for (const p of providers) {
            if (!p.enabled) continue;
            if (p.type === 'plugin' ? !p.isAuthenticated : !p.apiKey) continue;
            const models = providerModels[p.id] || [];
            for (const m of models) {
                options.push({
                    value: `${p.id}:${m.id}`,
                    label: m.name || m.id,
                    modelId: m.id,
                    providerName: p.name,
                    providerType: p.type as ProviderType,
                    providerIcon: p.icon,
                    capabilities: m.capabilities,
                });
            }
        }
        return options;
    }, [providers, providerModels]);

    const updateWeixin = (updates: Partial<typeof weixin>) => {
        onUpdate({ weixin: { ...weixin, ...updates } });
    };

    const handleLogout = async () => {
        setLoggingOut(true);
        try {
            await settingsApiService.logoutWeixin();
            setQrCode(null);
            fetchStatus();
        } catch {
            // ignore
        } finally {
            setLoggingOut(false);
        }
    };

    const openLogFile = (logPath: string) => {
        if (logPath) {
            window.systemFile?.showItemInFolder(logPath);
        }
    };

    const isLoggedIn = status?.loggedIn || qrCode?.loggedIn;

    return (
        <div className="space-y-6">
            {/* WeChat Bot Section */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <Bot size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">WeChat</h3>
                </div>

                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div>
                            <Label className="text-sm font-medium">{i18n.t('settings.weixin.enableBot')}</Label>
                            <p className="text-xs text-muted-foreground mt-0.5">{i18n.t('settings.weixin.enableBotDescription')}</p>
                        </div>
                        <Switch checked={weixin.enabled} onCheckedChange={checked => updateWeixin({ enabled: checked })} />
                    </div>

                    {weixin.enabled && (
                        <>
                            {/* QR Login / Logged-in Status */}
                            <Card className="p-4 bg-muted/30">
                                {isLoggedIn ? (
                                    <div className="flex items-center justify-between">
                                        <div className="flex items-center gap-2">
                                            <span className="inline-block h-2 w-2 rounded-full bg-green-500" />
                                            <span className="text-sm font-medium">{i18n.t('settings.weixin.loggedIn')}</span>
                                        </div>
                                        <Button
                                            variant="outline"
                                            size="sm"
                                            className="h-7 text-xs gap-1 border-destructive text-destructive hover:bg-destructive hover:text-white"
                                            onClick={handleLogout}
                                            disabled={loggingOut}
                                        >
                                            <LogOut size={12} />
                                            {loggingOut ? i18n.t('settings.weixin.loggingOut') : i18n.t('settings.weixin.logout')}
                                        </Button>
                                    </div>
                                ) : (
                                    <div className="flex flex-col items-center gap-3">
                                        <p className="text-sm text-muted-foreground">{i18n.t('settings.weixin.scanQrHint')}</p>
                                        {qrCode?.qrcode ? (
                                            <div className="flex flex-col items-center gap-2">
                                                <img
                                                    src={qrCode.qrcode.startsWith('data:') ? qrCode.qrcode : `data:image/png;base64,${qrCode.qrcode}`}
                                                    alt={i18n.t('settings.weixin.qrCodeAlt')}
                                                    className="w-48 h-48 rounded-lg border border-border"
                                                />
                                                <p className="text-xs text-muted-foreground">{i18n.t('settings.weixin.waitingForScan')}</p>
                                            </div>
                                        ) : qrCode?.expired ? (
                                            <div className="flex flex-col items-center gap-2">
                                                <p className="text-sm text-yellow-500">{i18n.t('settings.weixin.qrExpired')}</p>
                                                <Button variant="outline" size="sm" className="gap-1" onClick={fetchQrCode} disabled={qrLoading}>
                                                    <RefreshCw size={14} />
                                                    {i18n.t('settings.weixin.refresh')}
                                                </Button>
                                            </div>
                                        ) : qrCode && !qrCode.qrcode && !qrCode.expired && !qrCode.loggedIn ? (
                                            <div className="flex flex-col items-center gap-2">
                                                <p className="text-sm text-muted-foreground">{i18n.t('settings.weixin.generatingQr')}</p>
                                                <Button variant="outline" size="sm" className="gap-1" onClick={fetchQrCode} disabled={qrLoading}>
                                                    <RefreshCw size={14} />
                                                    {qrLoading ? i18n.t('settings.weixin.loading') : i18n.t('settings.weixin.retry')}
                                                </Button>
                                            </div>
                                        ) : (
                                            <Button variant="outline" size="sm" className="gap-1" onClick={fetchQrCode} disabled={qrLoading}>
                                                {qrLoading ? i18n.t('settings.weixin.loading') : i18n.t('settings.weixin.showQrCode')}
                                            </Button>
                                        )}
                                    </div>
                                )}
                            </Card>

                            {/* Default Model */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Cpu size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">{i18n.t('settings.weixin.defaultModel')}</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.weixin.defaultModelDescription')}</p>
                                <SafePromptInputModelCombobox
                                    value={weixin.defaultModel || settings.chat?.defaultModel || ''}
                                    onValueChange={value => updateWeixin({ defaultModel: value })}
                                    models={modelOptions}
                                    placeholder={i18n.t('settings.weixin.selectModelPlaceholder')}
                                    showLabel
                                    className="h-9 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent"
                                />
                            </div>
                        </>
                    )}
                </div>
            </Card>

            {/* Bot Status */}
            {weixin.enabled && status && (
                <Card className="p-5">
                    <div className="flex items-center gap-3 mb-4">
                        <Activity size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">{i18n.t('settings.weixin.status')}</h3>
                    </div>

                    <div className="space-y-3">
                        {/* Running status */}
                        <div className="flex items-center justify-between">
                            <Label className="text-sm text-muted-foreground">{i18n.t('settings.weixin.connection')}</Label>
                            <div className="flex items-center gap-2">
                                <span className={`inline-block h-2 w-2 rounded-full ${status.running ? 'bg-green-500' : 'bg-red-500'}`} />
                                <span className="text-sm font-medium">
                                    {status.running ? i18n.t('settings.weixin.running') : i18n.t('settings.weixin.stopped')}
                                </span>
                            </div>
                        </div>

                        {/* Started at */}
                        {status.startedAt && (
                            <div className="flex items-center justify-between">
                                <Label className="text-sm text-muted-foreground">{i18n.t('settings.weixin.started')}</Label>
                                <span className="text-sm font-mono">{new Date(status.startedAt).toLocaleString()}</span>
                            </div>
                        )}

                        {/* Last event time */}
                        <div className="flex items-center justify-between">
                            <Label className="text-sm text-muted-foreground">{i18n.t('settings.weixin.lastEvent')}</Label>
                            <span
                                className={`text-sm font-mono ${
                                    status.lastEventTime && Date.now() - status.lastEventTime > 30 * 60 * 1000 ? 'text-yellow-500' : ''
                                }`}
                            >
                                {status.lastEventTime
                                    ? `${new Date(status.lastEventTime).toLocaleTimeString()} (${formatTimeAgo(status.lastEventTime)})`
                                    : i18n.t('settings.weixin.noEventsYet')}
                            </span>
                        </div>

                        {/* Log files */}
                        <div className="flex items-center justify-between pt-2 border-t border-border">
                            <Label className="text-sm text-muted-foreground">{i18n.t('settings.weixin.debugLogs')}</Label>
                            <div className="flex gap-2">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="h-7 text-xs gap-1"
                                    onClick={() => openLogFile(status.logFile)}
                                    disabled={!status.logFile}
                                >
                                    <FolderOpen size={12} />
                                    {i18n.t('settings.weixin.botLog')}
                                </Button>
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="h-7 text-xs gap-1"
                                    onClick={() => openLogFile(status.bridgeLogFile)}
                                    disabled={!status.bridgeLogFile}
                                >
                                    <FolderOpen size={12} />
                                    {i18n.t('settings.weixin.bridgeLog')}
                                </Button>
                            </div>
                        </div>
                    </div>
                </Card>
            )}

            {weixin.enabled && (
                <ChannelWorkspaceBindings
                    platform="weixin"
                    bindings={weixin.channelWorkspaceMap || {}}
                    onChange={map => updateWeixin({ channelWorkspaceMap: map })}
                    channelLabel={i18n.t('settings.weixin.conversationId')}
                    channelPlaceholder={i18n.t('settings.weixin.conversationIdPlaceholder')}
                />
            )}
        </div>
    );
}

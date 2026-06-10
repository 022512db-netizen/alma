import { useState, useEffect, useMemo, useCallback } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useProviders } from '@/hooks';
import { apiClient, settingsApiService, ModelWithCapabilities } from '@/services';
import type { FeishuConnectState } from '@/services/settingsApiService';
import { type ProviderType } from '@/components/ui/provider-logo';
import { Bot, Cpu, Globe, Activity, FolderOpen, QrCode, Loader2, Unlink, RefreshCw } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { ChannelWorkspaceBindings } from './ChannelWorkspaceBindings';

interface FeishuSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface FeishuStatus {
    running: boolean;
    startedAt: number | null;
    lastEventTime: number | null;
    logFile: string;
    bridgeLogFile: string;
}

function formatTimeAgo(timestamp: number | null): string {
    if (!timestamp) return '—';
    const seconds = Math.floor((Date.now() - timestamp) / 1000);
    if (seconds < 60) return `${seconds}s ago`;
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) return `${minutes}m ago`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}h ${minutes % 60}m ago`;
    const days = Math.floor(hours / 24);
    return `${days}d ${hours % 24}h ago`;
}

const PHASE_HINTS: Record<string, string> = {
    installing: '正在准备飞书 CLI…',
    pending_scan: '请使用手机打开飞书 App，扫描二维码并确认',
    finalizing: '正在完成连接…',
};

export function FeishuSettings({ settings, onUpdate }: FeishuSettingsProps) {
    const [status, setStatus] = useState<FeishuStatus | null>(null);
    const [brand, setBrand] = useState<'feishu' | 'lark'>(settings.feishu?.brand || 'feishu');
    const [connecting, setConnecting] = useState(false);
    const [disconnecting, setDisconnecting] = useState(false);

    const feishu = settings.feishu || { enabled: false, defaultModel: '' };
    const { providers } = useProviders();

    // ── Connect state (QR flow) ──
    const { data: connectState, mutate: refreshConnectState } = useSWR<FeishuConnectState>(
        feishu.enabled ? ['feishu-connect-state'] : null,
        () => settingsApiService.getFeishuConnectState(),
        {
            revalidateOnFocus: false,
            refreshInterval: latest => {
                const phase = latest?.phase;
                // Poll fast while a connect flow is in flight, slowly otherwise
                if (phase === 'installing' || phase === 'pending_scan' || phase === 'finalizing') return 2000;
                return 15000;
            },
        }
    );

    const phase = connectState?.phase ?? 'idle';
    const isConnected = phase === 'connected';
    const inFlight = phase === 'installing' || phase === 'pending_scan' || phase === 'finalizing';

    // Fetch bot status
    const fetchStatus = useCallback(async () => {
        try {
            const s = await settingsApiService.getFeishuStatus();
            setStatus(s);
        } catch {
            setStatus(null);
        }
    }, []);

    useEffect(() => {
        if (!feishu.enabled || !isConnected) {
            setStatus(null);
            return;
        }
        fetchStatus();
        const timer = setInterval(fetchStatus, 5000);
        return () => clearInterval(timer);
    }, [feishu.enabled, isConnected, fetchStatus]);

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
                    capabilities: m.capabilities,
                });
            }
        }
        return options;
    }, [providers, providerModels]);

    const updateFeishu = (updates: Partial<typeof feishu>) => {
        onUpdate({ feishu: { ...feishu, ...updates } });
    };

    const handleStartConnect = async () => {
        setConnecting(true);
        try {
            const state = await settingsApiService.startFeishuConnect(brand);
            updateFeishu({ brand });
            refreshConnectState(state, { revalidate: false });
        } catch {
            // state poller will surface errors
        } finally {
            setConnecting(false);
        }
    };

    const handleCancelConnect = async () => {
        try {
            await settingsApiService.cancelFeishuConnect();
            refreshConnectState();
        } catch {
            // ignore
        }
    };

    const handleDisconnect = async () => {
        setDisconnecting(true);
        try {
            await settingsApiService.disconnectFeishu();
            refreshConnectState();
            setStatus(null);
        } catch {
            // ignore
        } finally {
            setDisconnecting(false);
        }
    };

    const openLogFile = (logPath: string) => {
        if (logPath) {
            window.systemFile?.showItemInFolder(logPath);
        }
    };

    const appInfo = connectState?.appInfo;
    const appId: string | undefined = appInfo?.app_id || appInfo?.appId || appInfo?.app?.app_id;
    const connectedBrand = connectState?.brand === 'lark' ? 'Lark（国际版）' : '飞书';

    return (
        <div className="space-y-6">
            {/* Feishu Bot Section */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <Bot size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">飞书机器人</h3>
                </div>

                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div>
                            <Label className="text-sm font-medium">启用飞书机器人</Label>
                            <p className="text-xs text-muted-foreground mt-0.5">连接 Alma 到飞书 / Lark 进行消息对话</p>
                        </div>
                        <Switch checked={feishu.enabled} onCheckedChange={checked => updateFeishu({ enabled: checked })} />
                    </div>

                    {feishu.enabled && (
                        <>
                            {/* Connection (QR scan via lark-cli) */}
                            <Card className="p-4 bg-muted/30">
                                {isConnected ? (
                                    <div className="flex items-center justify-between gap-3">
                                        <div className="min-w-0">
                                            <div className="flex items-center gap-2">
                                                <span className="inline-block h-2 w-2 rounded-full bg-green-500" />
                                                <span className="text-sm font-medium">已连接 · {connectedBrand}</span>
                                            </div>
                                            <p className="text-xs text-muted-foreground mt-1 truncate">
                                                {appId ? `App: ${appId}` : '通过飞书 CLI 已建立连接'}
                                                {connectState?.cliVersion ? ` · lark-cli v${connectState.cliVersion}` : ''}
                                            </p>
                                        </div>
                                        <Button
                                            variant="outline"
                                            size="sm"
                                            className="h-7 shrink-0 text-xs gap-1 border-destructive text-destructive hover:bg-destructive hover:text-white"
                                            onClick={handleDisconnect}
                                            disabled={disconnecting}
                                        >
                                            <Unlink size={12} />
                                            {disconnecting ? '正在断开…' : '断开连接'}
                                        </Button>
                                    </div>
                                ) : phase === 'pending_scan' && connectState?.qrDataUrl ? (
                                    <div className="flex flex-col items-center gap-3">
                                        <img
                                            src={connectState.qrDataUrl}
                                            alt="飞书扫码连接二维码"
                                            className="w-52 h-52 rounded-lg border border-border bg-white"
                                        />
                                        <p className="text-sm text-muted-foreground text-center">{PHASE_HINTS.pending_scan}</p>
                                        <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                            <Loader2 size={12} className="animate-spin" />
                                            等待扫码确认…
                                        </div>
                                        <Button variant="outline" size="sm" className="h-7 text-xs" onClick={handleCancelConnect}>
                                            取消
                                        </Button>
                                    </div>
                                ) : inFlight ? (
                                    <div className="flex flex-col items-center gap-3 py-4">
                                        <Loader2 size={20} className="animate-spin text-muted-foreground" />
                                        <p className="text-sm text-muted-foreground">{PHASE_HINTS[phase] || '处理中…'}</p>
                                        <Button variant="outline" size="sm" className="h-7 text-xs" onClick={handleCancelConnect}>
                                            取消
                                        </Button>
                                    </div>
                                ) : (
                                    <div className="flex flex-col items-center gap-3 py-2">
                                        <p className="text-sm text-muted-foreground text-center">扫描一个二维码即可连接，无需手动创建应用或填写任何密钥</p>
                                        {phase === 'error' && connectState?.error && (
                                            <p className="text-xs text-destructive text-center break-all max-w-full">{connectState.error}</p>
                                        )}
                                        <div className="flex rounded-md border border-input overflow-hidden">
                                            <button
                                                className={`px-3 py-1.5 text-xs transition-colors ${brand === 'feishu' ? 'bg-primary text-primary-foreground' : 'bg-transparent text-muted-foreground hover:text-foreground'}`}
                                                onClick={() => setBrand('feishu')}
                                            >
                                                飞书
                                            </button>
                                            <button
                                                className={`px-3 py-1.5 text-xs transition-colors ${brand === 'lark' ? 'bg-primary text-primary-foreground' : 'bg-transparent text-muted-foreground hover:text-foreground'}`}
                                                onClick={() => setBrand('lark')}
                                            >
                                                Lark（国际版）
                                            </button>
                                        </div>
                                        <Button size="sm" className="gap-1.5" onClick={handleStartConnect} disabled={connecting}>
                                            {connecting ? (
                                                <Loader2 size={14} className="animate-spin" />
                                            ) : phase === 'error' ? (
                                                <RefreshCw size={14} />
                                            ) : (
                                                <QrCode size={14} />
                                            )}
                                            {phase === 'error' ? '重新生成二维码' : '扫码连接'}
                                        </Button>
                                    </div>
                                )}
                            </Card>

                            {/* Default Model */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Cpu size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">默认模型</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">飞书对话使用的 AI 模型。未设置时使用全局默认模型。</p>
                                <SafePromptInputModelCombobox
                                    value={feishu.defaultModel || settings.chat?.defaultModel || ''}
                                    onValueChange={value => updateFeishu({ defaultModel: value })}
                                    models={modelOptions}
                                    placeholder="选择模型..."
                                    showLabel
                                    className="h-9 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent"
                                />
                            </div>

                            {/* Connection Mode Info */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Globe size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">连接模式</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    基于官方飞书 CLI（lark-cli）的 WebSocket 长连接，自动创建应用与管理凭证，支持飞书与国际版 Lark，无需公网 IP 或内网穿透工具。
                                </p>
                            </div>
                        </>
                    )}
                </div>
            </Card>

            {/* Bot Status */}
            {feishu.enabled && isConnected && status && (
                <Card className="p-5">
                    <div className="flex items-center gap-3 mb-4">
                        <Activity size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">运行状态</h3>
                    </div>

                    <div className="space-y-3">
                        {/* Running status */}
                        <div className="flex items-center justify-between">
                            <Label className="text-sm text-muted-foreground">连接状态</Label>
                            <div className="flex items-center gap-2">
                                <span className={`inline-block h-2 w-2 rounded-full ${status.running ? 'bg-green-500' : 'bg-red-500'}`} />
                                <span className="text-sm font-medium">{status.running ? '运行中' : '已停止'}</span>
                            </div>
                        </div>

                        {/* Started at */}
                        {status.startedAt && (
                            <div className="flex items-center justify-between">
                                <Label className="text-sm text-muted-foreground">启动时间</Label>
                                <span className="text-sm font-mono">{new Date(status.startedAt).toLocaleString()}</span>
                            </div>
                        )}

                        {/* Last event time */}
                        <div className="flex items-center justify-between">
                            <Label className="text-sm text-muted-foreground">最后事件</Label>
                            <span
                                className={`text-sm font-mono ${
                                    status.lastEventTime && Date.now() - status.lastEventTime > 30 * 60 * 1000 ? 'text-yellow-500' : ''
                                }`}
                            >
                                {status.lastEventTime
                                    ? `${new Date(status.lastEventTime).toLocaleTimeString()} (${formatTimeAgo(status.lastEventTime)})`
                                    : '暂无事件'}
                            </span>
                        </div>

                        {/* Log files */}
                        <div className="flex items-center justify-between pt-2 border-t border-border">
                            <Label className="text-sm text-muted-foreground">调试日志</Label>
                            <div className="flex gap-2">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="h-7 text-xs gap-1"
                                    onClick={() => openLogFile(status.logFile)}
                                    disabled={!status.logFile}
                                >
                                    <FolderOpen size={12} />
                                    Bot 日志
                                </Button>
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="h-7 text-xs gap-1"
                                    onClick={() => openLogFile(status.bridgeLogFile)}
                                    disabled={!status.bridgeLogFile}
                                >
                                    <FolderOpen size={12} />
                                    Bridge 日志
                                </Button>
                            </div>
                        </div>
                    </div>
                </Card>
            )}

            {feishu.enabled && (
                <ChannelWorkspaceBindings
                    platform="feishu"
                    bindings={feishu.channelWorkspaceMap || {}}
                    onChange={map => updateFeishu({ channelWorkspaceMap: map })}
                    channelLabel="Chat ID"
                    channelPlaceholder="e.g. oc_xxxxx"
                />
            )}
        </div>
    );
}

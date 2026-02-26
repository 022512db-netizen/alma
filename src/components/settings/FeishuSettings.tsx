import { useState, useEffect, useMemo, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useProviders } from '@/hooks';
import { apiClient, settingsApiService, ModelWithCapabilities } from '@/services';
import { type ProviderType } from '@/components/ui/provider-logo';
import { Eye, EyeOff, Bot, Cpu, Globe, Activity, FolderOpen } from 'lucide-react';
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

export function FeishuSettings({ settings, onUpdate }: FeishuSettingsProps) {
    const [showAppSecret, setShowAppSecret] = useState(false);
    const [status, setStatus] = useState<FeishuStatus | null>(null);

    const feishu = settings.feishu || { enabled: false, appId: '', appSecret: '', verificationToken: '', encryptKey: '', defaultModel: '' };
    const { providers } = useProviders();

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
        if (!feishu.enabled) {
            setStatus(null);
            return;
        }
        fetchStatus();
        const timer = setInterval(fetchStatus, 5000);
        return () => clearInterval(timer);
    }, [feishu.enabled, fetchStatus]);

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

    const openLogFile = (logPath: string) => {
        if (logPath) {
            window.systemFile?.showItemInFolder(logPath);
        }
    };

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
                            <p className="text-xs text-muted-foreground mt-0.5">连接 Alma 到飞书进行消息对话</p>
                        </div>
                        <Switch checked={feishu.enabled} onCheckedChange={checked => updateFeishu({ enabled: checked })} />
                    </div>

                    {feishu.enabled && (
                        <>
                            <div className="space-y-2">
                                <Label className="text-sm">App ID</Label>
                                <Input
                                    value={feishu.appId}
                                    onChange={e => updateFeishu({ appId: e.target.value })}
                                    placeholder="cli_xxxxxxxx"
                                    className="font-mono text-sm"
                                />
                            </div>

                            <div className="space-y-2">
                                <Label className="text-sm">App Secret</Label>
                                <div className="flex gap-2">
                                    <Input
                                        type={showAppSecret ? 'text' : 'password'}
                                        value={feishu.appSecret}
                                        onChange={e => updateFeishu({ appSecret: e.target.value })}
                                        placeholder="xxxxxxxxxxxxxxxx"
                                        className="font-mono text-sm"
                                    />
                                    <button className="px-2 text-muted-foreground hover:text-foreground" onClick={() => setShowAppSecret(!showAppSecret)}>
                                        {showAppSecret ? <EyeOff size={16} /> : <Eye size={16} />}
                                    </button>
                                </div>
                            </div>

                            <div className="space-y-2">
                                <Label className="text-sm">Verification Token（可选）</Label>
                                <Input
                                    value={feishu.verificationToken || ''}
                                    onChange={e => updateFeishu({ verificationToken: e.target.value })}
                                    placeholder="用于验证事件来源"
                                    className="font-mono text-sm"
                                />
                            </div>

                            <div className="space-y-2">
                                <Label className="text-sm">Encrypt Key（可选）</Label>
                                <Input
                                    value={feishu.encryptKey || ''}
                                    onChange={e => updateFeishu({ encryptKey: e.target.value })}
                                    placeholder="用于解密事件数据"
                                    className="font-mono text-sm"
                                />
                            </div>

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

                            {/* WebSocket Mode Info */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Globe size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">连接模式</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">使用 WebSocket 长连接模式，无需公网 IP 或内网穿透工具。</p>
                            </div>
                        </>
                    )}
                </div>
            </Card>

            {/* Bot Status */}
            {feishu.enabled && status && (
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

            {/* Setup Guide */}
            {feishu.enabled && (
                <Card className="p-5">
                    <div className="flex items-center gap-3 mb-4">
                        <Bot size={20} className="text-muted-foreground" />
                        <h3 className="text-lg font-medium">配置指南</h3>
                    </div>
                    <ol className="text-sm text-muted-foreground space-y-2 list-decimal list-inside">
                        <li>
                            前往{' '}
                            <a
                                href="#"
                                onClick={e => {
                                    e.preventDefault();
                                    window.systemFile?.openExternal('https://open.feishu.cn/app');
                                }}
                                className="text-blue-500 hover:underline"
                            >
                                飞书开放平台
                            </a>{' '}
                            → 创建企业自建应用
                        </li>
                        <li>在「凭证与基础信息」中获取 App ID 和 App Secret</li>
                        <li>
                            在「事件订阅」中添加事件：<strong>im.message.receive_v1</strong>（接收消息）
                        </li>
                        <li>
                            在「权限管理」中添加权限：<strong>im:message</strong>（获取与发送消息）、<strong>im:resource</strong>（获取消息中的资源文件）
                        </li>
                        <li>发布应用版本并等待审核通过</li>
                        <li>将机器人添加到群聊或直接发送私聊消息测试</li>
                    </ol>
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

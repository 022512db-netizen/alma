import { useState, useEffect, useMemo } from 'react';
import i18n from '@/lib/i18n';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useProviders } from '@/hooks';
import { apiClient, chatApiClient, settingsApiService, ModelWithCapabilities } from '@/services';
import { type ProviderType } from '@/components/ui/provider-logo';
import { Eye, EyeOff, Bot, Cpu, CheckCircle2, XCircle, Loader2, Trash2 } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { ChannelWorkspaceBindings } from './ChannelWorkspaceBindings';

interface TelegramSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function TelegramSettings({ settings, onUpdate }: TelegramSettingsProps) {
    const [showBotToken, setShowBotToken] = useState(false);
    const [userIdInput, setUserIdInput] = useState('');
    const [testStatus, setTestStatus] = useState<'idle' | 'testing' | 'success' | 'error'>('idle');
    const [testResult, setTestResult] = useState<string>('');
    const [detectStatus, setDetectStatus] = useState<'idle' | 'detecting'>('idle');
    const [detectMessage, setDetectMessage] = useState('');
    const [detectedUsers, setDetectedUsers] = useState<Array<{ id: string; firstName: string; username?: string }>>([]);
    // Session cleanup state (clear-inactive is two-step: scan → confirm)
    const [inactiveScan, setInactiveScan] = useState<{ status: 'idle' | 'scanning' | 'confirm' | 'clearing'; count: number }>({ status: 'idle', count: 0 });
    const [cleanupMessage, setCleanupMessage] = useState('');
    const [titlePattern, setTitlePattern] = useState('');
    const [patternDeleting, setPatternDeleting] = useState(false);

    const scanInactiveSessions = async () => {
        setCleanupMessage('');
        setInactiveScan({ status: 'scanning', count: 0 });
        try {
            const result = await chatApiClient.clearInactiveTelegramSessions(true);
            const count = result.count ?? 0;
            if (count === 0) {
                setInactiveScan({ status: 'idle', count: 0 });
                setCleanupMessage(i18n.t('settings.telegram.noInactiveSessions'));
            } else {
                setInactiveScan({ status: 'confirm', count });
            }
        } catch (e: unknown) {
            setInactiveScan({ status: 'idle', count: 0 });
            setCleanupMessage(e instanceof Error ? e.message : i18n.t('settings.telegram.scanFailed'));
        }
    };

    const clearInactiveSessions = async () => {
        setInactiveScan(prev => ({ ...prev, status: 'clearing' }));
        try {
            const result = await chatApiClient.clearInactiveTelegramSessions();
            setCleanupMessage(i18n.t('settings.telegram.deletedInactiveSessions', { num: result.deletedCount ?? 0 }));
        } catch (e: unknown) {
            setCleanupMessage(e instanceof Error ? e.message : i18n.t('settings.telegram.cleanupFailed'));
        }
        setInactiveScan({ status: 'idle', count: 0 });
    };

    const deleteByTitlePattern = async () => {
        const pattern = titlePattern.trim();
        if (!pattern) return;
        if (!confirm(i18n.t('settings.telegram.deleteByPatternConfirm', { pattern }))) return;
        setPatternDeleting(true);
        setCleanupMessage('');
        try {
            const result = await chatApiClient.batchDeleteThreads({ titlePattern: pattern });
            setCleanupMessage(
                result.skipped.length
                    ? i18n.t('settings.telegram.deletedThreadsWithSkipped', { num: result.deletedCount, skipped: result.skipped.length })
                    : i18n.t('settings.telegram.deletedThreads', { num: result.deletedCount })
            );
            setTitlePattern('');
        } catch (e: unknown) {
            setCleanupMessage(e instanceof Error ? e.message : i18n.t('settings.telegram.batchDeleteFailed'));
        }
        setPatternDeleting(false);
    };

    const rawTelegram = settings.telegram || { enabled: false, botToken: '', allowedUserIds: [], defaultModel: '' };
    const telegram = {
        ...rawTelegram,
        allowedUserIds: Array.isArray(rawTelegram.allowedUserIds) ? rawTelegram.allowedUserIds : [],
    };

    const testBotToken = async () => {
        if (!telegram.botToken) return;
        setTestStatus('testing');
        setTestResult('');
        try {
            const data = await settingsApiService.testTelegram(telegram.botToken, telegram.allowedUserIds?.[0], true);
            if (data.ok) {
                setTestStatus('success');
                const parts = [`@${data.bot?.username} (${data.bot?.first_name})`];
                if (data.messageSent) parts.push(i18n.t('settings.telegram.testMessageSent'));
                else if (data.sendError) parts.push(i18n.t('settings.telegram.sendFailed', { error: data.sendError }));
                setTestResult(parts.join(' — '));
            } else {
                setTestStatus('error');
                setTestResult(data.error || i18n.t('settings.telegram.testFailed'));
            }
        } catch (e: unknown) {
            setTestStatus('error');
            setTestResult(e instanceof Error ? e.message : i18n.t('settings.telegram.connectionError'));
        }
    };
    const detectUsers = async () => {
        if (!telegram.botToken) return;
        setDetectStatus('detecting');
        setDetectedUsers([]);
        setDetectMessage('');
        try {
            const data = await settingsApiService.detectTelegramUsers(telegram.botToken);
            const users = data.users ?? [];
            if (data.ok && users.length > 0) {
                setDetectedUsers(users);
                setDetectMessage(i18n.t('settings.telegram.foundUsers', { num: users.length }));
            } else {
                setDetectedUsers([]);
                setDetectMessage(i18n.t('settings.telegram.noUsersFound'));
            }
        } catch {
            setDetectMessage(i18n.t('settings.telegram.detectionFailed'));
        }
        setDetectStatus('idle');
    };

    const { providers } = useProviders();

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
                        models: (provider.availableModels || []).map(model => ({
                            id: model.id,
                            name: model.name || model.id,
                            capabilities: model.capabilities || {},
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

    const updateTelegram = (updates: Partial<typeof telegram>) => {
        onUpdate({ telegram: { ...telegram, ...updates } });
    };

    const addUserId = () => {
        const id = userIdInput.trim();
        if (id && !telegram.allowedUserIds.includes(id)) {
            updateTelegram({ allowedUserIds: [...telegram.allowedUserIds, id] });
            setUserIdInput('');
        }
    };

    const removeUserId = (id: string) => {
        updateTelegram({ allowedUserIds: telegram.allowedUserIds.filter(uid => uid !== id) });
    };

    return (
        <div className="space-y-6">
            {/* Telegram Bot Section */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <Bot size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">{i18n.t('settings.telegram.telegramBot')}</h3>
                </div>

                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div>
                            <Label className="text-sm font-medium">{i18n.t('settings.telegram.enableBot')}</Label>
                            <p className="text-xs text-muted-foreground mt-0.5">{i18n.t('settings.telegram.enableBotDescription')}</p>
                        </div>
                        <Switch checked={telegram.enabled} onCheckedChange={checked => updateTelegram({ enabled: checked })} />
                    </div>

                    {telegram.enabled && (
                        <>
                            <div className="space-y-2">
                                <Label className="text-sm">{i18n.t('settings.telegram.botToken')}</Label>
                                <div className="flex gap-2">
                                    <Input
                                        type={showBotToken ? 'text' : 'password'}
                                        value={telegram.botToken}
                                        onChange={e => updateTelegram({ botToken: e.target.value })}
                                        placeholder="123456:ABC-DEF..."
                                        className="font-mono text-sm"
                                    />
                                    <Button variant="ghost" size="icon" onClick={() => setShowBotToken(!showBotToken)}>
                                        {showBotToken ? <EyeOff size={16} /> : <Eye size={16} />}
                                    </Button>
                                </div>
                                <div className="flex items-center gap-2">
                                    <p className="text-xs text-muted-foreground">
                                        {i18n.t('settings.telegram.getTokenFrom')}{' '}
                                        <a
                                            href="#"
                                            onClick={e => {
                                                e.preventDefault();
                                                window.systemFile?.openExternal('https://t.me/BotFather');
                                            }}
                                            className="text-blue-500 hover:underline"
                                        >
                                            @BotFather
                                        </a>
                                    </p>
                                    <Button
                                        variant="outline"
                                        size="sm"
                                        onClick={testBotToken}
                                        disabled={!telegram.botToken || testStatus === 'testing'}
                                        className="h-6 px-2 text-xs"
                                    >
                                        {testStatus === 'testing' ? (
                                            <>
                                                <Loader2 size={12} className="animate-spin mr-1" />
                                                {i18n.t('settings.telegram.testing')}
                                            </>
                                        ) : (
                                            i18n.t('settings.telegram.sendTestMessage')
                                        )}
                                    </Button>
                                </div>
                                {testResult && (
                                    <div
                                        className={`flex items-center gap-1.5 text-xs mt-1 ${testStatus === 'success' ? 'text-green-500' : 'text-destructive'}`}
                                    >
                                        {testStatus === 'success' ? <CheckCircle2 size={12} /> : <XCircle size={12} />}
                                        {testResult}
                                    </div>
                                )}
                            </div>

                            <div className="space-y-2">
                                <Label className="text-sm">{i18n.t('settings.telegram.allowedUserIds')}</Label>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.telegram.allowedUserIdsDescription')}</p>
                                <div className="flex gap-2">
                                    <Input
                                        value={userIdInput}
                                        onChange={e => setUserIdInput(e.target.value)}
                                        placeholder={i18n.t('settings.telegram.userIdPlaceholder')}
                                        className="font-mono text-sm"
                                        onKeyDown={e => e.key === 'Enter' && addUserId()}
                                    />
                                    <Button variant="outline" size="sm" onClick={addUserId}>
                                        {i18n.t('settings.telegram.add')}
                                    </Button>
                                    <Button variant="outline" size="sm" disabled={!telegram.botToken || detectStatus === 'detecting'} onClick={detectUsers}>
                                        {detectStatus === 'detecting' ? (
                                            <>
                                                <Loader2 className="w-3 h-3 animate-spin mr-1" />
                                                {i18n.t('settings.telegram.detecting')}
                                            </>
                                        ) : (
                                            i18n.t('settings.telegram.detect')
                                        )}
                                    </Button>
                                </div>
                                {detectMessage && detectedUsers.length === 0 && <p className="text-xs text-muted-foreground mt-1">{detectMessage}</p>}
                                {detectedUsers.length > 0 && (
                                    <div className="space-y-1 mt-2">
                                        <p className="text-xs text-muted-foreground">{i18n.t('settings.telegram.detectedUsersHint')}</p>
                                        <div className="flex flex-wrap gap-2">
                                            {detectedUsers.map(u => (
                                                <button
                                                    key={u.id}
                                                    onClick={() => {
                                                        if (!telegram.allowedUserIds.includes(u.id)) {
                                                            updateTelegram({ allowedUserIds: [...telegram.allowedUserIds, u.id] });
                                                        }
                                                    }}
                                                    className={`inline-flex items-center gap-1 px-2 py-1 rounded-md text-sm font-mono transition-colors ${
                                                        telegram.allowedUserIds.includes(u.id)
                                                            ? 'bg-primary/20 text-primary'
                                                            : 'bg-muted hover:bg-muted/80 cursor-pointer'
                                                    }`}
                                                >
                                                    {u.firstName}
                                                    {u.username ? ` (@${u.username})` : ''} — {u.id}
                                                    {telegram.allowedUserIds.includes(u.id) && <CheckCircle2 className="w-3 h-3 ml-1" />}
                                                </button>
                                            ))}
                                        </div>
                                    </div>
                                )}
                                {telegram.allowedUserIds.length > 0 && (
                                    <div className="flex flex-wrap gap-2 mt-2">
                                        {telegram.allowedUserIds.map(id => (
                                            <span key={id} className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-muted text-sm font-mono">
                                                {id}
                                                <button onClick={() => removeUserId(id)} className="text-muted-foreground hover:text-destructive ml-1">
                                                    ×
                                                </button>
                                            </span>
                                        ))}
                                    </div>
                                )}
                            </div>

                            {/* Default Model for Telegram */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Cpu size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">{i18n.t('settings.telegram.defaultModel')}</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.telegram.defaultModelDescription')}</p>
                                <SafePromptInputModelCombobox
                                    value={telegram.defaultModel || settings.chat?.defaultModel || ''}
                                    onValueChange={value => updateTelegram({ defaultModel: value })}
                                    models={modelOptions}
                                    placeholder={i18n.t('settings.telegram.selectModelPlaceholder')}
                                    showLabel
                                    className="h-9 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent"
                                />
                            </div>
                        </>
                    )}
                </div>
            </Card>

            {telegram.enabled && (
                <ChannelWorkspaceBindings
                    platform="telegram"
                    bindings={telegram.channelWorkspaceMap || {}}
                    onChange={map => updateTelegram({ channelWorkspaceMap: map })}
                    channelLabel={i18n.t('settings.telegram.chatId')}
                    channelPlaceholder={i18n.t('settings.telegram.chatIdPlaceholder')}
                />
            )}

            {telegram.enabled && (
                <Card className="p-6">
                    <div className="space-y-4">
                        <div className="flex items-center gap-2">
                            <Trash2 size={16} className="text-muted-foreground" />
                            <Label className="text-sm font-medium">{i18n.t('settings.telegram.sessionCleanup')}</Label>
                        </div>
                        <p className="text-xs text-muted-foreground">{i18n.t('settings.telegram.sessionCleanupDescription')}</p>

                        {/* One-click clear inactive sessions */}
                        <div className="flex items-center gap-2">
                            {inactiveScan.status === 'confirm' ? (
                                <>
                                    <span className="text-sm">
                                        {i18n.t('settings.telegram.foundInactivePrefix')} <span className="font-medium">{inactiveScan.count}</span>{' '}
                                        {i18n.t('settings.telegram.foundInactiveSuffix')}
                                    </span>
                                    <Button
                                        size="sm"
                                        className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                        onClick={clearInactiveSessions}
                                    >
                                        {i18n.t('settings.telegram.delete')}
                                    </Button>
                                    <Button size="sm" variant="ghost" onClick={() => setInactiveScan({ status: 'idle', count: 0 })}>
                                        {i18n.t('settings.telegram.cancel')}
                                    </Button>
                                </>
                            ) : (
                                <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={inactiveScan.status === 'scanning' || inactiveScan.status === 'clearing'}
                                    onClick={scanInactiveSessions}
                                >
                                    {(inactiveScan.status === 'scanning' || inactiveScan.status === 'clearing') && (
                                        <Loader2 size={14} className="mr-1 animate-spin" />
                                    )}
                                    {inactiveScan.status === 'clearing'
                                        ? i18n.t('settings.telegram.clearing')
                                        : i18n.t('settings.telegram.clearInactiveSessions')}
                                </Button>
                            )}
                        </div>

                        {/* Batch delete by title match */}
                        <div className="space-y-2">
                            <Label className="text-sm font-medium">{i18n.t('settings.telegram.batchDeleteByTitle')}</Label>
                            <p className="text-xs text-muted-foreground">{i18n.t('settings.telegram.batchDeleteDescription')}</p>
                            <div className="flex items-center gap-2">
                                <Input
                                    value={titlePattern}
                                    onChange={e => setTitlePattern(e.target.value)}
                                    placeholder={i18n.t('settings.telegram.patternPlaceholder')}
                                    className="h-9 max-w-xs"
                                />
                                <Button
                                    size="sm"
                                    disabled={!titlePattern.trim() || patternDeleting}
                                    className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                                    onClick={deleteByTitlePattern}
                                >
                                    {patternDeleting && <Loader2 size={14} className="mr-1 animate-spin" />}
                                    {i18n.t('settings.telegram.deleteMatching')}
                                </Button>
                            </div>
                        </div>

                        {cleanupMessage && <p className="text-xs text-muted-foreground">{cleanupMessage}</p>}
                    </div>
                </Card>
            )}
        </div>
    );
}

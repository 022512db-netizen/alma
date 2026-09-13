import { useState, useEffect, useMemo } from 'react';
import i18n from '@/lib/i18n';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useProviders } from '@/hooks';
import { apiClient, ModelWithCapabilities } from '@/services';
import { type ProviderType } from '@/components/ui/provider-logo';
import { Eye, EyeOff, Bot, Shield, Hash, Cpu, AtSign } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { ChannelWorkspaceBindings } from './ChannelWorkspaceBindings';

interface DiscordSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function DiscordSettings({ settings, onUpdate }: DiscordSettingsProps) {
    const [showBotToken, setShowBotToken] = useState(false);
    const [guildIdInput, setGuildIdInput] = useState('');
    const [channelIdInput, setChannelIdInput] = useState('');

    const rawDiscord = settings.discord || { enabled: false, botToken: '', allowedGuildIds: [], allowedChannelIds: [], defaultModel: '' };
    // Normalize: allowedGuildIds/allowedChannelIds may be stored as JSON strings instead of arrays
    const parseArr = (v: unknown): string[] => {
        if (Array.isArray(v)) return v;
        if (typeof v === 'string') {
            try {
                const p = JSON.parse(v);
                if (Array.isArray(p)) return p;
            } catch {
                /* ignore */
            }
        }
        return [];
    };
    const discord = { ...rawDiscord, allowedGuildIds: parseArr(rawDiscord.allowedGuildIds), allowedChannelIds: parseArr(rawDiscord.allowedChannelIds) };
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

    const updateDiscord = (updates: Partial<typeof discord>) => {
        onUpdate({ discord: { ...discord, ...updates } });
    };

    const addGuildId = () => {
        const id = guildIdInput.trim();
        if (id && !(discord.allowedGuildIds || []).includes(id)) {
            updateDiscord({ allowedGuildIds: [...(discord.allowedGuildIds || []), id] });
            setGuildIdInput('');
        }
    };

    const removeGuildId = (id: string) => {
        updateDiscord({ allowedGuildIds: (discord.allowedGuildIds || []).filter(gid => gid !== id) });
    };

    const addChannelId = () => {
        const id = channelIdInput.trim();
        if (id && !(discord.allowedChannelIds || []).includes(id)) {
            updateDiscord({ allowedChannelIds: [...(discord.allowedChannelIds || []), id] });
            setChannelIdInput('');
        }
    };

    const removeChannelId = (id: string) => {
        updateDiscord({ allowedChannelIds: (discord.allowedChannelIds || []).filter(cid => cid !== id) });
    };

    return (
        <div className="space-y-6">
            {/* Discord Bot Section */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-4">
                    <Bot size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">{i18n.t('settings.discord.discordBot')}</h3>
                </div>

                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div>
                            <Label className="text-sm font-medium">{i18n.t('settings.discord.enableBot')}</Label>
                            <p className="text-xs text-muted-foreground mt-0.5">{i18n.t('settings.discord.enableBotDescription')}</p>
                        </div>
                        <Switch checked={discord.enabled} onCheckedChange={checked => updateDiscord({ enabled: checked })} />
                    </div>

                    {discord.enabled && (
                        <>
                            <div className="space-y-2">
                                <Label className="text-sm">{i18n.t('settings.discord.botToken')}</Label>
                                <div className="flex gap-2">
                                    <Input
                                        type={showBotToken ? 'text' : 'password'}
                                        value={discord.botToken}
                                        onChange={e => updateDiscord({ botToken: e.target.value })}
                                        placeholder="MTIz..."
                                        className="font-mono text-sm"
                                    />
                                    <Button variant="ghost" size="icon" onClick={() => setShowBotToken(!showBotToken)}>
                                        {showBotToken ? <EyeOff size={16} /> : <Eye size={16} />}
                                    </Button>
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    {i18n.t('settings.discord.createBotAt')}{' '}
                                    <a
                                        href="#"
                                        onClick={e => {
                                            e.preventDefault();
                                            window.systemFile?.openExternal('https://discord.com/developers/applications');
                                        }}
                                        className="text-blue-500 hover:underline"
                                    >
                                        Discord Developer Portal
                                    </a>
                                    . {i18n.t('settings.discord.enableIntentBefore')} <strong>MESSAGE CONTENT</strong>{' '}
                                    {i18n.t('settings.discord.enableIntentAfter')}
                                </p>
                            </div>

                            {/* Default Model for Discord */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Cpu size={16} className="text-muted-foreground" />
                                    <Label className="text-sm font-medium">{i18n.t('settings.discord.defaultModel')}</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.discord.defaultModelDescription')}</p>
                                <SafePromptInputModelCombobox
                                    value={discord.defaultModel || settings.chat?.defaultModel || ''}
                                    onValueChange={value => updateDiscord({ defaultModel: value })}
                                    models={modelOptions}
                                    placeholder={i18n.t('settings.discord.selectModelPlaceholder')}
                                    showLabel
                                    className="h-9 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent"
                                />
                            </div>
                        </>
                    )}
                </div>
            </Card>

            {/* Access Control */}
            {discord.enabled && (
                <>
                    <Card className="p-5">
                        <div className="flex items-center gap-3 mb-4">
                            <Shield size={20} className="text-muted-foreground" />
                            <h3 className="text-lg font-medium">{i18n.t('settings.discord.accessControl')}</h3>
                        </div>
                        <p className="text-xs text-muted-foreground mb-4">{i18n.t('settings.discord.accessControlDescription')}</p>

                        <div className="space-y-4">
                            {/* Allowed Guild IDs */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Shield size={14} className="text-muted-foreground" />
                                    <Label className="text-sm">{i18n.t('settings.discord.allowedServerIds')}</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.discord.allowedServerIdsDescription')}</p>
                                <div className="flex gap-2">
                                    <Input
                                        value={guildIdInput}
                                        onChange={e => setGuildIdInput(e.target.value)}
                                        placeholder={i18n.t('settings.discord.serverIdPlaceholder')}
                                        className="font-mono text-sm"
                                        onKeyDown={e => e.key === 'Enter' && addGuildId()}
                                    />
                                    <Button variant="outline" size="sm" onClick={addGuildId}>
                                        {i18n.t('settings.discord.add')}
                                    </Button>
                                </div>
                                {(discord.allowedGuildIds || []).length > 0 && (
                                    <div className="flex flex-wrap gap-2 mt-2">
                                        {(discord.allowedGuildIds || []).map(id => (
                                            <span key={id} className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-muted text-sm font-mono">
                                                {id}
                                                <button onClick={() => removeGuildId(id)} className="text-muted-foreground hover:text-destructive ml-1">
                                                    ×
                                                </button>
                                            </span>
                                        ))}
                                    </div>
                                )}
                            </div>

                            {/* Allowed Channel IDs */}
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <Hash size={14} className="text-muted-foreground" />
                                    <Label className="text-sm">{i18n.t('settings.discord.allowedChannelIds')}</Label>
                                </div>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.discord.allowedChannelIdsDescription')}</p>
                                <div className="flex gap-2">
                                    <Input
                                        value={channelIdInput}
                                        onChange={e => setChannelIdInput(e.target.value)}
                                        placeholder={i18n.t('settings.discord.channelIdPlaceholder')}
                                        className="font-mono text-sm"
                                        onKeyDown={e => e.key === 'Enter' && addChannelId()}
                                    />
                                    <Button variant="outline" size="sm" onClick={addChannelId}>
                                        {i18n.t('settings.discord.add')}
                                    </Button>
                                </div>
                                {(discord.allowedChannelIds || []).length > 0 && (
                                    <div className="flex flex-wrap gap-2 mt-2">
                                        {(discord.allowedChannelIds || []).map(id => (
                                            <span key={id} className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-muted text-sm font-mono">
                                                {id}
                                                <button onClick={() => removeChannelId(id)} className="text-muted-foreground hover:text-destructive ml-1">
                                                    ×
                                                </button>
                                            </span>
                                        ))}
                                    </div>
                                )}
                            </div>
                            {/* Mention-only mode */}
                            <div className="flex items-center justify-between pt-2 border-t">
                                <div>
                                    <div className="flex items-center gap-2">
                                        <AtSign size={14} className="text-muted-foreground" />
                                        <Label className="text-sm font-medium">{i18n.t('settings.discord.mentionOnlyMode')}</Label>
                                    </div>
                                    <p className="text-xs text-muted-foreground mt-0.5">{i18n.t('settings.discord.mentionOnlyDescription')}</p>
                                </div>
                                <Switch
                                    checked={discord.ignoreNonMentionMessages || false}
                                    onCheckedChange={checked => updateDiscord({ ignoreNonMentionMessages: checked })}
                                />
                            </div>
                        </div>
                    </Card>

                    {/* Setup Guide */}
                    <Card className="p-5">
                        <div className="flex items-center gap-3 mb-4">
                            <Bot size={20} className="text-muted-foreground" />
                            <h3 className="text-lg font-medium">{i18n.t('settings.discord.setupGuide')}</h3>
                        </div>
                        <ol className="text-sm text-muted-foreground space-y-2 list-decimal list-inside">
                            <li>
                                {i18n.t('settings.discord.setupStep1Before')}{' '}
                                <a
                                    href="#"
                                    onClick={e => {
                                        e.preventDefault();
                                        window.systemFile?.openExternal('https://discord.com/developers/applications');
                                    }}
                                    className="text-blue-500 hover:underline"
                                >
                                    Discord Developer Portal
                                </a>{' '}
                                {i18n.t('settings.discord.setupStep1After')}
                            </li>
                            <li>{i18n.t('settings.discord.setupStep2')}</li>
                            <li>
                                {i18n.t('settings.discord.setupStep3Before')} <strong>MESSAGE CONTENT Intent</strong>{' '}
                                {i18n.t('settings.discord.setupStep3After')}
                            </li>
                            <li>
                                {i18n.t('settings.discord.setupStep4Before')} <strong>bot</strong> {i18n.t('settings.discord.setupStep4After')}
                            </li>
                            <li>{i18n.t('settings.discord.setupStep5')}</li>
                            <li>{i18n.t('settings.discord.setupStep6')}</li>
                        </ol>
                    </Card>

                    <ChannelWorkspaceBindings
                        platform="discord"
                        bindings={discord.channelWorkspaceMap || {}}
                        onChange={map => updateDiscord({ channelWorkspaceMap: map })}
                        channelLabel={i18n.t('settings.discord.channelId')}
                        channelPlaceholder={i18n.t('settings.discord.bindingChannelPlaceholder')}
                    />
                </>
            )}
        </div>
    );
}

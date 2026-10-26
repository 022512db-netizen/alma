import { Trans } from 'react-i18next';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { NumberField } from '@/components/ui/number-field';
import { Slider } from '@/components/ui/slider';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AppSettings } from '@/types';
import { useI18n, useModels } from '@/hooks';
import { chatSynthManager, SYNTH_PRESETS } from '@/hooks/useChatSynth';
import { Play, Sparkles, X } from 'lucide-react';
import { MAX_SELECTION_ACTIONS, MAX_SELECTION_ACTION_LABEL, MAX_SELECTION_ACTION_PROMPT } from '@/lib/references/selectionActions';

interface ChatSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

const COMPACT_MODEL_DEFAULT = '__conversation__';

export function ChatSettings({ settings, onUpdate }: ChatSettingsProps) {
    const { t } = useI18n();
    const { models } = useModels();

    // Defensive default: older/migrated settings objects may lack `soundEffects`.
    // It was accessed unguarded below (e.g. soundEffects.enabled),
    // so a missing object would throw during render and blank the settings window.
    const soundEffects = settings.chat.soundEffects ?? { enabled: false, volume: 1, synthPreset: 'classic' as const };

    // Defense-in-depth: coerce any value rendered directly as a React child to a
    // finite number. Settings are normalized upstream, but a corrupted value (an
    // object where a number is expected) reaching here would otherwise crash the
    // whole tab with React error #31 ("Objects are not valid as a React child").
    const safeNum = (v: unknown, fallback: number): number => (typeof v === 'number' && Number.isFinite(v) ? v : fallback);
    const temperature = safeNum(settings.chat.temperature, 0.7);
    const soundVolume = safeNum(soundEffects.volume, 1);
    const compactThreshold = safeNum(settings.chat.autoCompact?.threshold, 80);

    const handleChatUpdate = (field: keyof AppSettings['chat'], value: string | number | boolean | object) => {
        onUpdate({
            chat: {
                ...settings.chat,
                [field]: value,
            },
        });
    };

    // Rows are kept verbatim while editing (blank ones included); the toolbar
    // normalizes on read, so a half-typed row never shows up as a button.
    const selectionActions = Array.isArray(settings.chat.selectionActions) ? settings.chat.selectionActions : [];
    const updateSelectionAction = (index: number, patch: Partial<{ label: string; prompt: string }>) => {
        handleChatUpdate(
            'selectionActions',
            selectionActions.map((action, i) => (i === index ? { ...action, ...patch } : action))
        );
    };

    const handleSoundConfigUpdate = (newConfig: Partial<AppSettings['chat']['soundEffects']>) => {
        handleChatUpdate('soundEffects', {
            ...soundEffects,
            ...newConfig,
        });
    };

    const handleAutoCompactUpdate = (newConfig: Partial<AppSettings['chat']['autoCompact']>) => {
        handleChatUpdate('autoCompact', {
            ...settings.chat.autoCompact,
            ...newConfig,
        });
    };

    const handleAutoSuggestionsUpdate = (newConfig: Partial<AppSettings['chat']['autoSuggestions']>) => {
        handleChatUpdate('autoSuggestions', {
            ...settings.chat.autoSuggestions,
            ...newConfig,
        });
    };

    const handlePlayDemo = async (preset: string) => {
        await chatSynthManager.initialize();
        chatSynthManager.setVolume(soundVolume);
        chatSynthManager.setPreset(preset);
        // Play a sequence of demo notes
        for (let i = 0; i < 5; i++) {
            setTimeout(() => {
                chatSynthManager.playNote();
            }, i * 120);
        }
    };

    return (
        <div className="space-y-6">
            {/* Chat Parameters */}
            <Card id="settings-chat-parameters" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.chat.chatParameters')}</h3>
                <div className="space-y-6">
                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.chat.temperature')}: {temperature}
                        </label>
                        <Slider
                            min={0}
                            max={2}
                            step={0.1}
                            value={[temperature]}
                            onValueChange={value => handleChatUpdate('temperature', value[0])}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-muted-foreground mt-1">
                            <span>{t('settings.chat.conservativeDesc')}</span>
                            <span>{t('settings.chat.balancedDesc')}</span>
                            <span>{t('settings.chat.creativeDesc')}</span>
                        </div>
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.chat.temperatureDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.chat.maxTokens')}</label>
                        <NumberField
                            min={1}
                            max={8192}
                            value={settings.chat.maxTokens}
                            onValueChange={v => handleChatUpdate('maxTokens', v)}
                            className="w-full"
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.chat.maxTokensDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* Response Settings */}
            <Card id="settings-chat-response" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.responseSettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.streamResponse} onCheckedChange={checked => handleChatUpdate('streamResponse', checked)} />
                        <span className="text-sm font-medium">{t('settings.enableStreamingResponse')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.streamingResponseDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.showTokenUsage} onCheckedChange={checked => handleChatUpdate('showTokenUsage', checked)} />
                        <span className="text-sm font-medium">{t('settings.chat.showTokenUsage')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.showTokenUsageDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.enableMarkdown} onCheckedChange={checked => handleChatUpdate('enableMarkdown', checked)} />
                        <span className="text-sm font-medium">{t('settings.enableMarkdownRendering')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.markdownRenderingDesc')}</p>

                    {settings.chat.enableMarkdown && (
                        <>
                            <label className="flex items-center gap-3 ml-4">
                                <Checkbox
                                    checked={settings.chat.singleDollarTextMath}
                                    onCheckedChange={checked => handleChatUpdate('singleDollarTextMath', checked)}
                                />
                                <span className="text-sm font-medium">{t('settings.chat.singleDollarTextMath')}</span>
                            </label>
                            <p className="text-xs text-muted-foreground ml-11">{t('settings.chat.singleDollarTextMathDesc')}</p>

                            <label className="flex items-center gap-3 ml-4">
                                <Checkbox
                                    checked={settings.chat.infographicEnabled ?? false}
                                    onCheckedChange={checked => handleChatUpdate('infographicEnabled', checked)}
                                />
                                <span className="text-sm font-medium">{t('settings.chat.infographicEnabled')}</span>
                            </label>
                            <p className="text-xs text-muted-foreground ml-11">{t('settings.chat.infographicEnabledDesc')}</p>
                        </>
                    )}

                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.chat.autoCollapseReasoning ?? false}
                            onCheckedChange={checked => handleChatUpdate('autoCollapseReasoning', checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.chat.autoCollapseReasoning')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.autoCollapseReasoningDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.chat.autoSuggestions?.enabled ?? true}
                            onCheckedChange={checked => handleAutoSuggestionsUpdate({ enabled: !!checked })}
                        />
                        <span className="text-sm font-medium">{t('settings.chat.autoSuggestions.enable')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.autoSuggestions.enableDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.openLinksInApp !== false} onCheckedChange={checked => handleChatUpdate('openLinksInApp', !!checked)} />
                        <span className="text-sm font-medium">{t('settings.chat.openLinksInApp')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.openLinksInAppDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.browserAutoPip !== false} onCheckedChange={checked => handleChatUpdate('browserAutoPip', !!checked)} />
                        <span className="text-sm font-medium">{t('settings.chat.browserAutoPip')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.browserAutoPipDesc')}</p>
                </div>
            </Card>

            {/* Selection actions: user-defined "@ask" buttons on selected text */}
            <Card id="settings-chat-selection-actions" className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.chat.selectionActions.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.chat.selectionActions.description')}</p>
                <div className="space-y-3">
                    {selectionActions.map((action, index) => (
                        <div key={index} className="flex items-center gap-2">
                            <Input
                                value={action.label}
                                maxLength={MAX_SELECTION_ACTION_LABEL}
                                placeholder={t('settings.chat.selectionActions.labelPlaceholder')}
                                onChange={e => updateSelectionAction(index, { label: e.target.value })}
                                className="w-44 shrink-0"
                            />
                            <Input
                                value={action.prompt}
                                maxLength={MAX_SELECTION_ACTION_PROMPT}
                                placeholder={t('settings.chat.selectionActions.promptPlaceholder')}
                                onChange={e => updateSelectionAction(index, { prompt: e.target.value })}
                                className="flex-1"
                            />
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                aria-label={t('common.delete')}
                                onClick={() =>
                                    handleChatUpdate(
                                        'selectionActions',
                                        selectionActions.filter((_, i) => i !== index)
                                    )
                                }
                            >
                                <X size={14} />
                            </Button>
                        </div>
                    ))}
                    {selectionActions.length < MAX_SELECTION_ACTIONS && (
                        <Button
                            variant="outline"
                            size="sm"
                            onClick={() => handleChatUpdate('selectionActions', [...selectionActions, { label: '', prompt: '' }])}
                        >
                            {t('settings.chat.selectionActions.add')}
                        </Button>
                    )}
                </div>
            </Card>

            {/* Default Tool Selection */}
            <Card id="settings-chat-tool-selection" className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.chat.defaultToolSelection.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.chat.defaultToolSelection.description')}</p>
                <RadioGroup
                    value={settings.chat.defaultToolSelection ?? 'auto'}
                    onValueChange={value => handleChatUpdate('defaultToolSelection', value as 'auto' | 'all' | 'none')}
                    className="space-y-3"
                >
                    <label htmlFor="tool-auto" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="auto" id="tool-auto" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultToolSelection.auto')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultToolSelection.autoDesc')}</p>
                        </div>
                    </label>
                    <label htmlFor="tool-all" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="all" id="tool-all" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultToolSelection.all')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultToolSelection.allDesc')}</p>
                        </div>
                    </label>
                    <label htmlFor="tool-none" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="none" id="tool-none" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultToolSelection.none')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultToolSelection.noneDesc')}</p>
                        </div>
                    </label>
                </RadioGroup>
            </Card>

            {/* Default Skill Selection */}
            <Card id="settings-chat-skill-selection" className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.chat.defaultSkillSelection.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.chat.defaultSkillSelection.description')}</p>
                <RadioGroup
                    value={settings.chat.defaultSkillSelection ?? 'auto'}
                    onValueChange={value => handleChatUpdate('defaultSkillSelection', value as 'auto' | 'all' | 'none')}
                    className="space-y-3"
                >
                    <label htmlFor="skill-auto" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="auto" id="skill-auto" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultSkillSelection.auto')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultSkillSelection.autoDesc')}</p>
                        </div>
                    </label>
                    <label htmlFor="skill-all" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="all" id="skill-all" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultSkillSelection.all')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultSkillSelection.allDesc')}</p>
                        </div>
                    </label>
                    <label htmlFor="skill-none" className="flex items-center p-3 border rounded-lg hover:bg-muted/50 cursor-pointer">
                        <RadioGroupItem value="none" id="skill-none" />
                        <div className="ml-3 grid gap-1.5 leading-none">
                            <span className="text-sm font-medium">{t('settings.chat.defaultSkillSelection.none')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.chat.defaultSkillSelection.noneDesc')}</p>
                        </div>
                    </label>
                </RadioGroup>
            </Card>

            {/* Sound Effects Settings */}
            <Card id="settings-chat-sound-effects" className="p-6">
                <div className="flex items-center justify-between mb-4">
                    <h3 className="text-lg font-medium">{t('settings.soundEffects')}</h3>
                    <p className="text-xs text-muted-foreground">
                        <Trans
                            i18nKey="settings.soundEffectsCredit"
                            components={{
                                author: (
                                    <a
                                        href="#"
                                        onClick={e => {
                                            e.preventDefault();
                                            window.systemFile?.openExternal('https://x.com/ryolu_');
                                        }}
                                        className="underline hover:text-foreground cursor-pointer"
                                    />
                                ),
                                project: (
                                    <a
                                        href="#"
                                        onClick={e => {
                                            e.preventDefault();
                                            window.systemFile?.openExternal('https://github.com/ryokun6/ryos');
                                        }}
                                        className="underline hover:text-foreground cursor-pointer"
                                    />
                                ),
                            }}
                        />
                    </p>
                </div>
                <div className="space-y-6">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={soundEffects.enabled} onCheckedChange={checked => handleSoundConfigUpdate({ enabled: !!checked })} />
                        <span className="text-sm font-medium">{t('settings.chatUi.enableStreamingSoundEffects')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chatUi.streamingSoundEffectsDesc')}</p>

                    {soundEffects.enabled && (
                        <div className="space-y-4 ml-7">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.chatUi.soundPreset')}</label>
                                <RadioGroup
                                    value={soundEffects.synthPreset}
                                    onValueChange={value =>
                                        handleSoundConfigUpdate({ synthPreset: value as 'classic' | 'ethereal' | 'digital' | 'retro' | 'off' })
                                    }
                                    className="space-y-3"
                                >
                                    {Object.entries(SYNTH_PRESETS)
                                        .filter(([key]) => key !== 'off')
                                        .map(([key, preset]) => (
                                            <div key={key} className="flex items-center justify-between p-3 border rounded-lg hover:bg-muted/50">
                                                <div className="flex items-center gap-3">
                                                    <RadioGroupItem value={key} id={`synth-${key}`} />
                                                    <div className="grid gap-1.5 leading-none">
                                                        <Label htmlFor={`synth-${key}`} className="text-sm font-medium cursor-pointer">
                                                            {preset.name}
                                                        </Label>
                                                        <p className="text-xs text-muted-foreground">
                                                            {key === 'classic' && t('settings.chatUi.presetClassicDesc')}
                                                            {key === 'ethereal' && t('settings.chatUi.presetEtherealDesc')}
                                                            {key === 'digital' && t('settings.chatUi.presetDigitalDesc')}
                                                            {key === 'retro' && t('settings.chatUi.presetRetroDesc')}
                                                        </p>
                                                    </div>
                                                </div>
                                                <Button
                                                    type="button"
                                                    variant="outline"
                                                    size="sm"
                                                    onClick={() => handlePlayDemo(key)}
                                                    className="flex items-center gap-1 px-3 py-1"
                                                    disabled={!soundEffects.enabled}
                                                >
                                                    <Play className="w-3 h-3" />
                                                    {t('settings.preview')}
                                                </Button>
                                            </div>
                                        ))}
                                </RadioGroup>
                                <p className="text-xs text-muted-foreground mt-2">{t('settings.chatUi.presetHint', { preview: t('settings.preview') })}</p>
                            </div>

                            <div>
                                <div className="flex items-center justify-between mb-6">
                                    <label className="text-sm font-medium">{t('settings.chatUi.volumeLabel', { volume: Math.round(soundVolume * 100) })}</label>
                                    <Button
                                        type="button"
                                        variant="outline"
                                        size="sm"
                                        onClick={() => handlePlayDemo(soundEffects.synthPreset)}
                                        className="flex items-center gap-1 px-2 py-1 text-xs"
                                        disabled={!soundEffects.enabled}
                                    >
                                        <Play className="w-3 h-3" />
                                        {t('settings.preview')}
                                    </Button>
                                </div>
                                <Slider
                                    min={0}
                                    max={1}
                                    step={0.05}
                                    value={[soundVolume]}
                                    onValueChange={value => handleSoundConfigUpdate({ volume: value[0] })}
                                    className="w-full"
                                />
                                <p className="text-xs text-muted-foreground mt-1">{t('settings.chatUi.adjustSynthVolume')}</p>
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* Auto Compact Settings */}
            <Card id="settings-chat-auto-compact" className="p-6">
                <div className="flex items-center gap-2 mb-4">
                    <Sparkles className="w-5 h-5 text-primary" />
                    <h3 className="text-lg font-medium">{t('settings.chat.autoCompact.title')}</h3>
                </div>
                <div className="space-y-6">
                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.chat.autoCompact?.enabled ?? true}
                            onCheckedChange={checked => handleAutoCompactUpdate({ enabled: !!checked })}
                        />
                        <span className="text-sm font-medium">{t('settings.chat.autoCompact.enable')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.chat.autoCompact.enableDesc')}</p>

                    {settings.chat.autoCompact?.enabled && (
                        <div className="space-y-6 ml-7">
                            <div>
                                <label className="block text-sm font-medium mb-2">
                                    {t('settings.chat.autoCompact.threshold')}: {compactThreshold}%
                                </label>
                                <Slider
                                    min={5}
                                    max={95}
                                    step={5}
                                    value={[compactThreshold]}
                                    onValueChange={value => handleAutoCompactUpdate({ threshold: value[0] })}
                                    className="w-full"
                                />
                                <div className="flex justify-between text-xs text-muted-foreground mt-1">
                                    <span>{t('settings.chat.autoCompact.thresholdEarly')}</span>
                                    <span>{t('settings.chat.autoCompact.thresholdLate')}</span>
                                </div>
                                <p className="text-xs text-muted-foreground mt-2">{t('settings.chat.autoCompact.thresholdDesc')}</p>
                            </div>

                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.chat.autoCompact.keepRecentMessages')}</label>
                                <NumberField
                                    min={2}
                                    max={20}
                                    value={settings.chat.autoCompact?.keepRecentMessages ?? 4}
                                    onValueChange={v => handleAutoCompactUpdate({ keepRecentMessages: v })}
                                    className="w-32"
                                />
                                <p className="text-xs text-muted-foreground mt-1">{t('settings.chat.autoCompact.keepRecentMessagesDesc')}</p>
                            </div>

                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.chat.autoCompact.summaryModel')}</label>
                                <Select
                                    value={settings.chat.autoCompact?.summaryModel || COMPACT_MODEL_DEFAULT}
                                    onValueChange={value => handleAutoCompactUpdate({ summaryModel: value === COMPACT_MODEL_DEFAULT ? '' : value })}
                                >
                                    <SelectTrigger className="w-full max-w-md">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value={COMPACT_MODEL_DEFAULT}>{t('settings.chat.autoCompact.summaryModelDefault')}</SelectItem>
                                        {(models ?? []).map(m => {
                                            const value = `${m.providerId}:${m.id}`;
                                            return (
                                                <SelectItem key={value} value={value}>
                                                    {typeof m.name === 'string' && m.name ? m.name : typeof m.id === 'string' ? m.id : value}
                                                </SelectItem>
                                            );
                                        })}
                                    </SelectContent>
                                </Select>
                                <p className="text-xs text-muted-foreground mt-2">{t('settings.chat.autoCompact.summaryModelDesc')}</p>
                            </div>
                        </div>
                    )}
                </div>
            </Card>
            {/* Hashline Edit Mode */}
            <Card id="settings-chat-hashline-edit" className="p-4">
                <h3 className="text-sm font-semibold mb-3">{t('settings.chat.hashlineEdit', 'Edit Tool Mode')}</h3>
                <div className="flex items-center gap-3">
                    <Checkbox
                        id="hashlineEdit"
                        checked={settings.tools?.hashlineEdit ?? false}
                        onCheckedChange={checked => {
                            onUpdate({
                                tools: {
                                    ...settings.tools,
                                    hashlineEdit: checked === true,
                                },
                            });
                        }}
                    />
                    <Label htmlFor="hashlineEdit" className="text-sm">
                        {t('settings.chat.hashlineEditLabel', 'Hashline edit mode (experimental)')}
                    </Label>
                </div>
                <p className="text-xs text-muted-foreground mt-2">
                    {t(
                        'settings.chat.hashlineEditDesc',
                        'When enabled, the Read tool outputs LINE#HASH tags and the Edit tool references them instead of exact string matching. This improves edit reliability across all models by eliminating whitespace/content reproduction errors. Based on the hashline approach from oh-my-pi.'
                    )}
                </p>
            </Card>
        </div>
    );
}

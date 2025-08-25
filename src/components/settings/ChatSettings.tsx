import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Label } from '@/components/ui/label';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { typingSoundManager } from '@/lib/typingSounds';
import { Play } from 'lucide-react';

interface ChatSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ChatSettings({ settings, onUpdate }: ChatSettingsProps) {
    const { t } = useI18n();

    const handleChatUpdate = (field: keyof AppSettings['chat'], value: string | number | boolean | object) => {
        onUpdate({
            chat: {
                ...settings.chat,
                [field]: value,
            },
        });
    };

    const handleSoundConfigUpdate = (newConfig: Partial<AppSettings['chat']['soundEffects']>) => {
        handleChatUpdate('soundEffects', {
            ...settings.chat.soundEffects,
            ...newConfig,
        });
    };

    const handlePlayDemo = async (style: AppSettings['chat']['soundEffects']['style']) => {
        await typingSoundManager.playDemoSound(style, settings.chat.soundEffects.volume, settings.chat.soundEffects.pitch);
    };

    return (
        <div className="space-y-6">
            {/* Chat Parameters */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.chat.chatParameters')}</h3>
                <div className="space-y-6">
                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.chat.temperature')}: {settings.chat.temperature}
                        </label>
                        <Slider
                            min={0}
                            max={2}
                            step={0.1}
                            value={[settings.chat.temperature]}
                            onValueChange={value => handleChatUpdate('temperature', value[0])}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-gray-500 mt-1">
                            <span>{t('settings.chat.conservativeDesc')}</span>
                            <span>{t('settings.chat.balancedDesc')}</span>
                            <span>{t('settings.chat.creativeDesc')}</span>
                        </div>
                        <p className="text-xs text-gray-500 mt-2">{t('settings.chat.temperatureDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.chat.maxTokens')}</label>
                        <Input
                            type="number"
                            min="1"
                            max="8192"
                            value={settings.chat.maxTokens}
                            onChange={e => handleChatUpdate('maxTokens', parseInt(e.target.value))}
                            className="w-full"
                        />
                        <p className="text-xs text-gray-500 mt-1">{t('settings.chat.maxTokensDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* Response Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.responseSettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.streamResponse} onCheckedChange={checked => handleChatUpdate('streamResponse', checked)} />
                        <span className="text-sm font-medium">{t('settings.enableStreamingResponse')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.streamingResponseDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.showTokenUsage} onCheckedChange={checked => handleChatUpdate('showTokenUsage', checked)} />
                        <span className="text-sm font-medium">{t('settings.chat.showTokenUsage')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.showTokenUsageDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.enableMarkdown} onCheckedChange={checked => handleChatUpdate('enableMarkdown', checked)} />
                        <span className="text-sm font-medium">{t('settings.enableMarkdownRendering')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.markdownRenderingDesc')}</p>
                </div>
            </Card>

            {/* Sound Effects Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.soundEffects')}</h3>
                <div className="space-y-6">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.soundEffects.enabled} onCheckedChange={checked => handleSoundConfigUpdate({ enabled: !!checked })} />
                        <span className="text-sm font-medium">Enable streaming sound effects</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">Play dynamic typing sounds during AI response streaming</p>

                    {settings.chat.soundEffects.enabled && (
                        <div className="space-y-4 ml-7">
                            <div>
                                <label className="block text-sm font-medium mb-2">Sound Style</label>
                                <RadioGroup
                                    value={settings.chat.soundEffects.style}
                                    onValueChange={value => handleSoundConfigUpdate({ style: value as 'animalese' | 'soft' })}
                                    className="space-y-3"
                                >
                                    {[
                                        { value: 'animalese', label: 'Animalese', description: 'Cute villager-speak inspired chirps' },
                                        { value: 'soft', label: 'Soft', description: 'Gentle, subtle typing sounds' },
                                    ].map(style => (
                                        <div
                                            key={style.value}
                                            className="flex items-center justify-between p-3 border rounded-lg hover:bg-gray-50 dark:hover:bg-gray-800"
                                        >
                                            <div className="flex items-center gap-3">
                                                <RadioGroupItem value={style.value} id={`sound-${style.value}`} />
                                                <div className="grid gap-1.5 leading-none">
                                                    <Label htmlFor={`sound-${style.value}`} className="text-sm font-medium cursor-pointer">
                                                        {style.label}
                                                    </Label>
                                                    <p className="text-xs text-gray-500">{style.description}</p>
                                                </div>
                                            </div>
                                            <Button
                                                type="button"
                                                variant="outline"
                                                size="sm"
                                                onClick={() => handlePlayDemo(style.value as 'animalese' | 'soft')}
                                                className="flex items-center gap-1 px-3 py-1"
                                                disabled={!settings.chat.soundEffects.enabled}
                                            >
                                                <Play className="w-3 h-3" />
                                                {t('settings.preview')}
                                            </Button>
                                        </div>
                                    ))}
                                </RadioGroup>
                                <p className="text-xs text-gray-500 mt-2">Choose the style of typing sound and click "{t('settings.preview')}" to preview</p>
                            </div>

                            <div>
                                <div className="flex items-center justify-between mb-2">
                                    <label className="text-sm font-medium">Volume: {Math.round(settings.chat.soundEffects.volume * 100)}%</label>
                                    <Button
                                        type="button"
                                        variant="outline"
                                        size="sm"
                                        onClick={() => handlePlayDemo(settings.chat.soundEffects.style)}
                                        className="flex items-center gap-1 px-2 py-1 text-xs"
                                        disabled={!settings.chat.soundEffects.enabled}
                                    >
                                        <Play className="w-3 h-3" />
                                        {t('settings.preview')}
                                    </Button>
                                </div>
                                <Slider
                                    min={0}
                                    max={1}
                                    step={0.1}
                                    value={[settings.chat.soundEffects.volume]}
                                    onValueChange={value => handleSoundConfigUpdate({ volume: value[0] })}
                                    className="w-full"
                                />
                                <p className="text-xs text-gray-500 mt-1">Adjust sound volume</p>
                            </div>

                            <div>
                                <label className="block text-sm font-medium mb-2">Speed: {Math.round(settings.chat.soundEffects.speed * 100)}%</label>
                                <Slider
                                    min={0.5}
                                    max={2}
                                    step={0.1}
                                    value={[settings.chat.soundEffects.speed]}
                                    onValueChange={value => handleSoundConfigUpdate({ speed: value[0] })}
                                    className="w-full"
                                />
                                <p className="text-xs text-gray-500 mt-1">Control typing sound frequency</p>
                            </div>

                            <div>
                                <div className="flex items-center justify-between mb-2">
                                    <label className="text-sm font-medium">Pitch: {Math.round(settings.chat.soundEffects.pitch * 100)}%</label>
                                    <Button
                                        type="button"
                                        variant="outline"
                                        size="sm"
                                        onClick={() => handlePlayDemo(settings.chat.soundEffects.style)}
                                        className="flex items-center gap-1 px-2 py-1 text-xs"
                                        disabled={!settings.chat.soundEffects.enabled}
                                    >
                                        <Play className="w-3 h-3" />
                                        {t('settings.preview')}
                                    </Button>
                                </div>
                                <Slider
                                    min={0.5}
                                    max={2}
                                    step={0.1}
                                    value={[settings.chat.soundEffects.pitch]}
                                    onValueChange={value => handleSoundConfigUpdate({ pitch: value[0] })}
                                    className="w-full"
                                />
                                <p className="text-xs text-gray-500 mt-1">Adjust sound pitch</p>
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* History Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.historySettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.chat.autoSaveHistory} onCheckedChange={checked => handleChatUpdate('autoSaveHistory', checked)} />
                        <span className="text-sm font-medium">{t('settings.autoSaveChatHistory')}</span>
                    </label>

                    {settings.chat.autoSaveHistory && (
                        <div>
                            <label className="block text-sm font-medium mb-2">{t('settings.chat.historyRetentionDays')}</label>
                            <Input
                                type="number"
                                min="1"
                                max="365"
                                value={settings.chat.historyRetentionDays}
                                onChange={e => handleChatUpdate('historyRetentionDays', parseInt(e.target.value))}
                                className="w-full"
                            />
                            <p className="text-xs text-gray-500 mt-1">{t('settings.chat.historyRetentionDaysDesc')}</p>
                        </div>
                    )}
                </div>
            </Card>
        </div>
    );
}

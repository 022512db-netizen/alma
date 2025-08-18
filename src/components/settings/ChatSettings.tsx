import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { AppSettings } from '@/lib/settings';
import { useI18n } from '@/lib/useI18n';

interface ChatSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ChatSettings({ settings, onUpdate }: ChatSettingsProps) {
    const { t } = useI18n();
    const handleChatUpdate = (field: keyof AppSettings['chat'], value: string | number | boolean) => {
        onUpdate({
            chat: {
                ...settings.chat,
                [field]: value,
            },
        });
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
                        <input
                            type="checkbox"
                            checked={settings.chat.streamResponse}
                            onChange={e => handleChatUpdate('streamResponse', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.enableStreamingResponse')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.streamingResponseDesc')}</p>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.chat.showTokenUsage}
                            onChange={e => handleChatUpdate('showTokenUsage', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.chat.showTokenUsage')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.showTokenUsageDesc')}</p>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.chat.enableMarkdown}
                            onChange={e => handleChatUpdate('enableMarkdown', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.enableMarkdownRendering')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.chat.markdownRenderingDesc')}</p>
                </div>
            </Card>

            {/* History Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.historySettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.chat.autoSaveHistory}
                            onChange={e => handleChatUpdate('autoSaveHistory', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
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

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { AppSettings } from '@/types';
import { TelegramSettings } from '@/components/settings/TelegramSettings';
import { DiscordSettings } from '@/components/settings/DiscordSettings';
import { FeishuSettings } from '@/components/settings/FeishuSettings';

interface ChannelsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ChannelsSettings({ settings, onUpdate }: ChannelsSettingsProps) {
    return (
        <Tabs defaultValue="telegram" className="w-full">
            <TabsList className="grid w-full grid-cols-3">
                <TabsTrigger value="telegram">Telegram</TabsTrigger>
                <TabsTrigger value="discord">Discord</TabsTrigger>
                <TabsTrigger value="feishu">飞书</TabsTrigger>
            </TabsList>
            <TabsContent value="telegram" className="mt-4">
                <TelegramSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
            <TabsContent value="discord" className="mt-4">
                <DiscordSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
            <TabsContent value="feishu" className="mt-4">
                <FeishuSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
        </Tabs>
    );
}

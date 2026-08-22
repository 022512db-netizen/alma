import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { AppSettings } from '@/types';
import { TelegramSettings } from '@/components/settings/TelegramSettings';
import { DiscordSettings } from '@/components/settings/DiscordSettings';
import { FeishuSettings } from '@/components/settings/FeishuSettings';
import { WeixinSettings } from '@/components/settings/WeixinSettings';
import { EmailChannelSettings } from '@/components/settings/EmailChannelSettings';

interface ChannelsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ChannelsSettings({ settings, onUpdate }: ChannelsSettingsProps) {
    return (
        <Tabs defaultValue="telegram" className="w-full">
            <TabsList className="grid w-full grid-cols-6">
                <TabsTrigger value="telegram">Telegram</TabsTrigger>
                <TabsTrigger value="discord">Discord</TabsTrigger>
                <TabsTrigger value="feishu">飞书</TabsTrigger>
                <TabsTrigger value="lark">Lark</TabsTrigger>
                <TabsTrigger value="weixin">WeChat</TabsTrigger>
                <TabsTrigger value="email">Email</TabsTrigger>
            </TabsList>
            <TabsContent value="telegram" className="mt-4">
                <TelegramSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
            <TabsContent value="discord" className="mt-4">
                <DiscordSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
            <TabsContent value="feishu" className="mt-4">
                <FeishuSettings settings={settings} onUpdate={onUpdate} brand="feishu" />
            </TabsContent>
            <TabsContent value="lark" className="mt-4">
                <FeishuSettings settings={settings} onUpdate={onUpdate} brand="lark" />
            </TabsContent>
            <TabsContent value="weixin" className="mt-4">
                <WeixinSettings settings={settings} onUpdate={onUpdate} />
            </TabsContent>
            <TabsContent value="email" className="mt-4">
                <EmailChannelSettings />
            </TabsContent>
        </Tabs>
    );
}

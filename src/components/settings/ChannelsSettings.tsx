import { useEffect, useState } from 'react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { AppSettings } from '@/types';
import { TelegramSettings } from '@/components/settings/TelegramSettings';
import { DiscordSettings } from '@/components/settings/DiscordSettings';
import { FeishuSettings } from '@/components/settings/FeishuSettings';
import { WeixinSettings } from '@/components/settings/WeixinSettings';
import { EmailChannelSettings } from '@/components/settings/EmailChannelSettings';
import { CHANNEL_TAB_EVENT, peekPendingChannelTab, takePendingChannelTab } from '@/lib/settingsChannelTab';

interface ChannelsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ChannelsSettings({ settings, onUpdate }: ChannelsSettingsProps) {
    // Peek during render (StrictMode calls initializers twice), consume after mount.
    const [tab, setTab] = useState(() => peekPendingChannelTab() ?? 'telegram');
    useEffect(() => {
        const pending = takePendingChannelTab();
        if (pending) setTab(pending);
        const handler = (e: Event) => {
            takePendingChannelTab();
            setTab((e as CustomEvent<string>).detail);
        };
        window.addEventListener(CHANNEL_TAB_EVENT, handler);
        return () => window.removeEventListener(CHANNEL_TAB_EVENT, handler);
    }, []);

    return (
        <Tabs value={tab} onValueChange={setTab} className="w-full">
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

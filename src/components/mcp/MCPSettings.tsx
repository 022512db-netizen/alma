import { useState } from 'react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useI18n } from '@/hooks';
import { Store, Server } from 'lucide-react';
import { MCPMarketplace } from './MCPMarketplace';
import { MCPInstalledServers } from './MCPInstalledServers';

export function MCPSettings() {
    const { t } = useI18n();
    const [activeTab, setActiveTab] = useState('marketplace');

    return (
        <div className="space-y-6">
            <div>
                <h3 className="text-lg font-medium">{t('settings.mcp.title')}</h3>
                <p className="text-sm text-muted-foreground">{t('settings.mcp.description')}</p>
            </div>

            <Tabs value={activeTab} onValueChange={setActiveTab} className="w-full">
                <TabsList className="grid w-full grid-cols-2">
                    <TabsTrigger value="marketplace" className="flex items-center gap-2">
                        <Store size={16} />
                        {t('settings.mcp.marketplace')}
                    </TabsTrigger>
                    <TabsTrigger value="installed" className="flex items-center gap-2">
                        <Server size={16} />
                        {t('settings.mcp.installed')}
                    </TabsTrigger>
                </TabsList>

                <TabsContent value="marketplace" className="mt-4">
                    <MCPMarketplace />
                </TabsContent>

                <TabsContent value="installed" className="mt-4">
                    <MCPInstalledServers />
                </TabsContent>
            </Tabs>
        </div>
    );
}

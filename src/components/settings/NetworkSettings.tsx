import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { useState } from 'react';
import { settingsApiService, type ProxyTestResult } from '@/services/settingsApiService';
import { TwemojiIcon } from '@/components/TwemojiIcon';

interface NetworkSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

/** Input shows whole seconds; the setting is stored in ms. Empty or garbage reads as 0 (off/auto). */
const secondsToMs = (raw: string): number => {
    const secs = parseInt(raw, 10);
    return Number.isFinite(secs) && secs > 0 ? secs * 1000 : 0;
};

export function NetworkSettings({ settings, onUpdate }: NetworkSettingsProps) {
    const { t } = useI18n();
    const [testingProxy, setTestingProxy] = useState(false);
    const [proxyTestResult, setProxyTestResult] = useState<ProxyTestResult | null>(null);

    const handleNetworkUpdate = (field: keyof AppSettings['network'], value: boolean | string | number | object) => {
        onUpdate({
            network: {
                ...settings.network,
                [field]: value,
            },
        });
    };

    const handleProxyUpdate = (field: keyof AppSettings['network']['proxy'], value: boolean | string | number | undefined) => {
        if (field === 'enabled' && value === false) {
            setProxyTestResult(null);
        }
        onUpdate({
            network: {
                ...settings.network,
                proxy: {
                    ...settings.network.proxy,
                    [field]: value,
                },
            },
        });
    };

    const handleTestProxy = async () => {
        setTestingProxy(true);
        setProxyTestResult(null);
        try {
            const result = await settingsApiService.testProxy(settings.network.proxy);
            setProxyTestResult(result);
        } catch (error) {
            setProxyTestResult({
                ok: false,
                error: error instanceof Error ? error.message : t('settings.network.testProxyUnknownError'),
            });
        } finally {
            setTestingProxy(false);
        }
    };

    const isSystemProxy = settings.network.proxy.type === 'system';

    return (
        <div className="space-y-6">
            {/* Proxy Settings */}
            <Card id="settings-network-proxy" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.network.proxySettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.network.proxy.enabled} onCheckedChange={checked => handleProxyUpdate('enabled', checked)} />
                        <span className="text-sm font-medium">{t('settings.network.enableProxy')}</span>
                    </label>

                    {settings.network.proxy.enabled && (
                        <div className="space-y-4 border-l-2 border-blue-200 pl-4 ml-2">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.network.proxyType')}</label>
                                <select
                                    value={settings.network.proxy.type}
                                    onChange={e => handleProxyUpdate('type', e.target.value)}
                                    className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                                >
                                    <option value="http">HTTP</option>
                                    <option value="https">HTTPS</option>
                                    <option value="socks5">SOCKS5</option>
                                    <option value="system">{t('settings.network.proxyTypeSystem')}</option>
                                </select>
                                {isSystemProxy && <p className="mt-2 text-xs text-muted-foreground">{t('settings.network.proxyTypeSystemHint')}</p>}
                            </div>

                            {!isSystemProxy && (
                                <div className="grid grid-cols-2 gap-4">
                                    <div>
                                        <label className="block text-sm font-medium mb-2">{t('settings.network.proxyServer')}</label>
                                        <Input
                                            type="text"
                                            value={settings.network.proxy.host}
                                            onChange={e => handleProxyUpdate('host', e.target.value)}
                                            placeholder={t('settings.networkUi.hostPlaceholder')}
                                        />
                                    </div>
                                    <div>
                                        <label className="block text-sm font-medium mb-2">{t('settings.network.port')}</label>
                                        <Input
                                            type="number"
                                            min="1"
                                            max="65535"
                                            value={settings.network.proxy.port}
                                            onChange={e => handleProxyUpdate('port', parseInt(e.target.value))}
                                            placeholder={t('settings.networkUi.portPlaceholder')}
                                        />
                                    </div>
                                </div>
                            )}

                            {!isSystemProxy && (
                                <div className="grid grid-cols-2 gap-4">
                                    <div>
                                        <label className="block text-sm font-medium mb-2">{t('settings.network.username')}</label>
                                        <Input
                                            type="text"
                                            value={settings.network.proxy.username || ''}
                                            onChange={e => handleProxyUpdate('username', e.target.value || undefined)}
                                            placeholder={t('settings.network.username')}
                                        />
                                    </div>
                                    <div>
                                        <label className="block text-sm font-medium mb-2">{t('settings.network.password')}</label>
                                        <Input
                                            type="password"
                                            value={settings.network.proxy.password || ''}
                                            onChange={e => handleProxyUpdate('password', e.target.value || undefined)}
                                            placeholder={t('settings.network.password')}
                                        />
                                    </div>
                                </div>
                            )}

                            <div className="flex items-center gap-3">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    onClick={handleTestProxy}
                                    disabled={testingProxy || (!isSystemProxy && (!settings.network.proxy.host || !settings.network.proxy.port))}
                                >
                                    {testingProxy ? t('settings.network.testingProxy') : t('settings.network.testProxy')}
                                </Button>
                                {proxyTestResult && (
                                    <span className={`text-sm ${proxyTestResult.ok ? 'text-green-600' : 'text-red-600'}`}>
                                        {proxyTestResult.ok ? (
                                            <>
                                                {t('settings.network.testProxySuccess', {
                                                    latency: proxyTestResult.latencyMs ?? '-',
                                                    ip: proxyTestResult.ip ?? '',
                                                })}{' '}
                                                {proxyTestResult.countryFlag && <TwemojiIcon emoji={proxyTestResult.countryFlag} className="h-4 w-4" />}
                                            </>
                                        ) : (
                                            t('settings.network.testProxyFailed', {
                                                message: proxyTestResult.error ?? t('settings.network.testProxyUnknownError'),
                                            })
                                        )}
                                    </span>
                                )}
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* IPv4 Preference */}
            <Card id="settings-network-ipv4" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.network.preferIpv4')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.network.preferIpv4 ?? false} onCheckedChange={checked => handleNetworkUpdate('preferIpv4', checked)} />
                        <div>
                            <span className="text-sm font-medium">{t('settings.network.preferIpv4')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.network.preferIpv4Desc')}</p>
                        </div>
                    </label>
                </div>
            </Card>

            {/* Network Parameters */}
            <Card id="settings-network-parameters" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.network.networkParameters')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.network.requestTimeout')}: {settings.network.timeout / 1000} {t('settings.network.seconds')}
                        </label>
                        <Slider
                            value={[settings.network.timeout]}
                            onValueChange={values => handleNetworkUpdate('timeout', values[0])}
                            min={5000}
                            max={120000}
                            step={5000}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-muted-foreground mt-1">
                            <span>5 {t('settings.network.seconds')}</span>
                            <span>60 {t('settings.network.seconds')}</span>
                            <span>120 {t('settings.network.seconds')}</span>
                        </div>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.network.retryAttempts')}</label>
                        <Input
                            type="number"
                            min="0"
                            max="10"
                            value={settings.network.retryAttempts}
                            onChange={e => handleNetworkUpdate('retryAttempts', parseInt(e.target.value))}
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.network.retryAttemptsDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.network.customUserAgent')}</label>
                        <Input
                            type="text"
                            value={settings.network.userAgent || ''}
                            onChange={e => handleNetworkUpdate('userAgent', e.target.value || '')}
                            placeholder={t('settings.network.customUserAgentPlaceholder')}
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.network.customUserAgentDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.network.caCertPath')}</label>
                        <Input
                            type="text"
                            value={settings.network.caCertPath || ''}
                            onChange={e => handleNetworkUpdate('caCertPath', e.target.value || '')}
                            placeholder={t('settings.network.caCertPathPlaceholder')}
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.network.caCertPathDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* LLM generation timeouts — separate from the general request timeout
                because a reasoning model behind a buffering gateway legitimately
                takes minutes to say its first byte. Seconds in the UI, ms in storage. */}
            <Card id="settings-network-llm" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.network.llmTimeouts')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.network.llmTimeout')}</label>
                        <Input
                            type="number"
                            min="0"
                            max="3600"
                            step="10"
                            value={Math.round((settings.network.llmTimeout ?? 300000) / 1000)}
                            onChange={e => handleNetworkUpdate('llmTimeout', secondsToMs(e.target.value))}
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.network.llmTimeoutDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.network.streamIdleTimeout')}</label>
                        <Input
                            type="number"
                            min="0"
                            max="3600"
                            step="10"
                            value={Math.round((settings.network.streamIdleTimeout ?? 0) / 1000)}
                            onChange={e => handleNetworkUpdate('streamIdleTimeout', secondsToMs(e.target.value))}
                        />
                        <p className="text-xs text-muted-foreground mt-1">{t('settings.network.streamIdleTimeoutDesc')}</p>
                    </div>

                    <div className="flex items-start gap-3">
                        <Checkbox
                            checked={settings.network.requestLog ?? false}
                            onCheckedChange={checked => handleNetworkUpdate('requestLog', checked === true)}
                        />
                        <div className="flex-1 text-left">
                            <span className="text-sm font-medium">{t('settings.network.requestLog')}</span>
                            <p className="text-xs text-muted-foreground">{t('settings.network.requestLogDesc')}</p>
                        </div>
                    </div>
                </div>
            </Card>
        </div>
    );
}

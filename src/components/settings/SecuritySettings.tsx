import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Slider } from '@/components/ui/slider';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';

interface SecuritySettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function SecuritySettings({ settings, onUpdate }: SecuritySettingsProps) {
    const { t } = useI18n();
    const handleSecurityUpdate = (field: keyof AppSettings['security'], value: boolean | string | number | undefined) => {
        onUpdate({
            security: {
                ...settings.security,
                [field]: value,
            },
        });
    };

    const handleChangePassword = () => {
        // Implement password change logic here
        const currentPassword = prompt(t('settings.security.currentPasswordPrompt'));
        if (!currentPassword) return;

        const newPassword = prompt(t('settings.security.newPasswordPrompt'));
        if (!newPassword) return;

        const confirmPassword = prompt(t('settings.security.confirmPasswordPrompt'));
        if (newPassword !== confirmPassword) {
            alert(t('settings.security.passwordsNotMatch'));
            return;
        }

        // In actual implementation, this would call secure password verification and update API
        alert(t('settings.security.passwordUpdateNotImplemented'));
    };

    const handleClearSessions = () => {
        if (confirm(t('settings.security.clearSessionConfirm'))) {
            // Implement session clearing logic
            alert(t('settings.security.clearSessionNotImplemented'));
        }
    };

    return (
        <div className="space-y-6">
            {/* Sandbox Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.sandbox')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.security.sandboxEnabled} onCheckedChange={checked => handleSecurityUpdate('sandboxEnabled', checked)} />
                        <span className="text-sm font-medium">{t('settings.security.sandboxEnabled')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.security.sandboxEnabledDesc')}</p>
                </div>
            </Card>

            {/* Data Encryption */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.dataEncryption')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.security.encryptApiKeys} onCheckedChange={checked => handleSecurityUpdate('encryptApiKeys', checked)} />
                        <span className="text-sm font-medium">{t('settings.encryptApiKeysStorage')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.security.encryptApiKeysStorageDesc')}</p>
                </div>
            </Card>

            {/* Access Control */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.accessControl')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.security.requirePassword} onCheckedChange={checked => handleSecurityUpdate('requirePassword', checked)} />
                        <span className="text-sm font-medium">{t('settings.security.enableApplicationPasswordProtection')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.security.enableApplicationPasswordProtectionDesc')}</p>

                    {settings.security.requirePassword && (
                        <div className="border-l-2 border-blue-200 pl-4 ml-2">
                            <Button variant="outline" size="sm" onClick={handleChangePassword}>
                                {t('settings.security.changePassword')}
                            </Button>
                        </div>
                    )}

                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.security.sessionTimeout')}: {settings.security.sessionTimeout} {t('settings.security.minutes')}
                        </label>
                        <Slider
                            min={5}
                            max={480}
                            step={5}
                            value={[settings.security.sessionTimeout]}
                            onValueChange={values => handleSecurityUpdate('sessionTimeout', values[0])}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-gray-500 mt-1">
                            <span>5 {t('settings.security.minutes')}</span>
                            <span>4 {t('settings.security.minutes')}</span>
                            <span>8 {t('settings.security.minutes')}</span>
                        </div>
                        <p className="text-xs text-gray-500 mt-1">{t('settings.security.sessionTimeoutDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* Logging Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.loggingAndAudit')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.security.enableLogging} onCheckedChange={checked => handleSecurityUpdate('enableLogging', checked)} />
                        <span className="text-sm font-medium">{t('settings.enableOperationLogging')}</span>
                    </label>

                    {settings.security.enableLogging && (
                        <div className="border-l-2 border-blue-200 pl-4 ml-2">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.security.logLevel')}</label>
                                <select
                                    value={settings.security.logLevel}
                                    onChange={e => handleSecurityUpdate('logLevel', e.target.value)}
                                    className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                                >
                                    <option value="error">{t('settings.security.error')}</option>
                                    <option value="warn">{t('settings.security.warn')}</option>
                                    <option value="info">{t('settings.security.info')}</option>
                                    <option value="debug">{t('settings.security.debug')}</option>
                                </select>
                                <p className="text-xs text-gray-500 mt-1">{t('settings.security.logLevelDesc')}</p>
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* Session Management */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.sessionManagement')}</h3>
                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div>
                            <p className="text-sm font-medium">{t('settings.security.currentSession')}</p>
                            <p className="text-xs text-gray-500">{t('settings.security.lastActivity')}</p>
                        </div>
                        <Button variant="outline" size="sm" onClick={handleClearSessions}>
                            {t('settings.security.clearAllSessions')}
                        </Button>
                    </div>
                </div>
            </Card>

            {/* Privacy Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.security.privacySettings')}</h3>
                <div className="space-y-4">
                    <p className="text-sm text-gray-600 mb-4">{t('settings.security.privacyCommitment')}</p>

                    <ul className="space-y-2 text-xs text-gray-600">
                        <li className="flex items-start gap-2">
                            <span className="text-green-500">✓</span>
                            <span>{t('settings.security.localDataStorage')}</span>
                        </li>
                        <li className="flex items-start gap-2">
                            <span className="text-green-500">✓</span>
                            <span>{t('settings.security.encryptedApiKeys')}</span>
                        </li>
                        <li className="flex items-start gap-2">
                            <span className="text-green-500">✓</span>
                            <span>{t('settings.security.noChatDataCollection')}</span>
                        </li>
                        <li className="flex items-start gap-2">
                            <span className="text-green-500">✓</span>
                            <span>{t('settings.security.dataExportDelete')}</span>
                        </li>
                    </ul>

                    <div className="pt-4">
                        <Button variant="outline" size="sm">
                            {t('settings.security.viewPrivacyPolicy')}
                        </Button>
                    </div>
                </div>
            </Card>
        </div>
    );
}

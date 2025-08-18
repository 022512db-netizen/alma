import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/lib/settings';
import { useI18n } from '@/lib/useI18n';

interface DataSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function DataSettings({ settings, onUpdate }: DataSettingsProps) {
    const { t } = useI18n();
    const handleDataUpdate = (field: keyof AppSettings['data'], value: boolean | string | number | undefined) => {
        onUpdate({
            data: {
                ...settings.data,
                [field]: value,
            },
        });
    };

    const handleSelectDataPath = () => {
        // Here you can call Electron's folder selection dialog
        // Temporarily simulate with prompt
        const newPath = prompt(t('settings.data.dataStorageLocation') + ':', settings.data.dataPath);
        if (newPath !== null) {
            handleDataUpdate('dataPath', newPath);
        }
    };

    const handleClearData = () => {
        if (confirm(t('settings.data.clearDataConfirm'))) {
            // Implement data clearing logic here
            alert(t('settings.data.clearDataNotImplemented'));
        }
    };

    return (
        <div className="space-y-6">
            {/* Data Storage */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.data.dataStorage')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.data.dataStorageLocation')}</label>
                        <div className="flex gap-2">
                            <Input type="text" value={settings.data.dataPath || t('settings.defaultLocation')} readOnly className="flex-1" />
                            <Button variant="outline" onClick={handleSelectDataPath}>
                                {t('settings.data.selectLocation')}
                            </Button>
                        </div>
                        <p className="text-xs text-gray-500 mt-1">{t('settings.data.dataStorageLocationDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* Backup Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.data.backupSettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.data.enableBackup}
                            onChange={e => handleDataUpdate('enableBackup', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.data.enableAutomaticBackup')}</span>
                    </label>

                    {settings.data.enableBackup && (
                        <div className="space-y-4 border-l-2 border-blue-200 pl-4 ml-2">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.data.backupFrequency')}</label>
                                <select
                                    value={settings.data.backupInterval}
                                    onChange={e => handleDataUpdate('backupInterval', e.target.value)}
                                    className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                                >
                                    <option value="daily">{t('settings.data.dailyBackup')}</option>
                                    <option value="weekly">{t('settings.data.weeklyBackup')}</option>
                                    <option value="monthly">{t('settings.data.monthlyBackup')}</option>
                                </select>
                            </div>

                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.data.maxBackups')}</label>
                                <Input
                                    type="number"
                                    min="1"
                                    max="30"
                                    value={settings.data.maxBackups}
                                    onChange={e => handleDataUpdate('maxBackups', parseInt(e.target.value))}
                                />
                                <p className="text-xs text-gray-500 mt-1">{t('settings.data.maxBackupsDesc')}</p>
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* Sync Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">
                    {t('settings.data.cloudSync')}{' '}
                    <span className="text-xs bg-blue-100 text-blue-800 px-2 py-1 rounded">{t('settings.data.experimentalFeature')}</span>
                </h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.data.enableSync}
                            onChange={e => handleDataUpdate('enableSync', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.data.enableCloudSync')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.data.enableCloudSyncDesc')}</p>

                    {settings.data.enableSync && (
                        <div className="border-l-2 border-blue-200 pl-4 ml-2">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.data.syncProvider')}</label>
                                <select
                                    value={settings.data.syncProvider || ''}
                                    onChange={e => handleDataUpdate('syncProvider', e.target.value || undefined)}
                                    className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                                >
                                    <option value="">{t('settings.data.selectSyncProvider')}</option>
                                    <option value="icloud">iCloud</option>
                                    <option value="dropbox">Dropbox</option>
                                    <option value="google-drive">Google Drive</option>
                                </select>
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* Data Management */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.data.dataManagement')}</h3>
                <div className="space-y-4">
                    <div className="grid grid-cols-2 gap-4">
                        <Button variant="outline">{t('settings.data.exportAllData')}</Button>
                        <Button variant="outline">{t('settings.data.importData')}</Button>
                    </div>

                    <div className="pt-4 border-t border-gray-200">
                        <h4 className="text-sm font-medium text-red-600 mb-2">{t('settings.data.dangerousOperations')}</h4>
                        <Button variant="outline" onClick={handleClearData} className="text-red-600 hover:text-red-700 hover:bg-red-50 border-red-200">
                            {t('settings.data.clearAllLocalData')}
                        </Button>
                        <p className="text-xs text-gray-500 mt-1">{t('settings.data.clearAllLocalDataDesc')}</p>
                    </div>
                </div>
            </Card>
        </div>
    );
}

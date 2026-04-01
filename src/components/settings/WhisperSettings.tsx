import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { Download, Check, Trash2, Loader2, AlertCircle } from 'lucide-react';

interface WhisperSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface WhisperModel {
    id: string;
    name: string;
    size: string;
    sizeBytes: number;
    description: string;
    recommended?: boolean;
}

interface ModelStatus {
    downloaded: boolean;
    downloading: boolean;
    progress: number;
    speed?: number; // bytes per second
    eta?: number; // seconds remaining
    error?: string;
}

// Format bytes to human readable string
function formatBytes(bytes: number): string {
    if (bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return `${(bytes / Math.pow(k, i)).toFixed(1)} ${sizes[i]}`;
}

// Format speed (bytes/sec) to human readable string
function formatSpeed(bytesPerSec: number): string {
    return `${formatBytes(bytesPerSec)}/s`;
}

// Format seconds to human readable time string
function formatEta(seconds: number): string {
    if (seconds <= 0 || !isFinite(seconds)) return '--';
    if (seconds < 60) return `${Math.round(seconds)}s`;
    if (seconds < 3600) {
        const mins = Math.floor(seconds / 60);
        const secs = Math.round(seconds % 60);
        return `${mins}m ${secs}s`;
    }
    const hours = Math.floor(seconds / 3600);
    const mins = Math.round((seconds % 3600) / 60);
    return `${hours}h ${mins}m`;
}

const WHISPER_MODELS: WhisperModel[] = [
    {
        id: 'large-v3-turbo',
        name: 'Large V3 Turbo',
        size: '1.6 GB',
        sizeBytes: 1600 * 1024 * 1024,
        description: 'Fast and accurate, best choice',
        recommended: true,
    },
    { id: 'tiny', name: 'Tiny', size: '75 MB', sizeBytes: 75 * 1024 * 1024, description: 'Fastest, lowest accuracy' },
    { id: 'tiny.en', name: 'Tiny (English)', size: '75 MB', sizeBytes: 75 * 1024 * 1024, description: 'English only, fastest' },
    { id: 'base', name: 'Base', size: '142 MB', sizeBytes: 142 * 1024 * 1024, description: 'Good balance for daily use' },
    { id: 'base.en', name: 'Base (English)', size: '142 MB', sizeBytes: 142 * 1024 * 1024, description: 'English only, balanced' },
    { id: 'small', name: 'Small', size: '466 MB', sizeBytes: 466 * 1024 * 1024, description: 'Good for most users' },
    { id: 'small.en', name: 'Small (English)', size: '466 MB', sizeBytes: 466 * 1024 * 1024, description: 'English only, good accuracy' },
    { id: 'medium', name: 'Medium', size: '1.5 GB', sizeBytes: 1536 * 1024 * 1024, description: 'High accuracy' },
    { id: 'medium.en', name: 'Medium (English)', size: '1.5 GB', sizeBytes: 1536 * 1024 * 1024, description: 'English only, high accuracy' },
    { id: 'large-v3', name: 'Large V3', size: '3.1 GB', sizeBytes: 3100 * 1024 * 1024, description: 'Best accuracy, slowest' },
];

const WHISPER_LANGUAGES = [
    { code: 'auto', name: 'Auto Detect' },
    { code: 'en', name: 'English' },
    { code: 'zh', name: '中文' },
    { code: 'ja', name: '日本語' },
    { code: 'ko', name: '한국어' },
    { code: 'de', name: 'Deutsch' },
    { code: 'fr', name: 'Français' },
    { code: 'es', name: 'Español' },
    { code: 'pt', name: 'Português' },
    { code: 'ru', name: 'Русский' },
    { code: 'it', name: 'Italiano' },
    { code: 'nl', name: 'Nederlands' },
    { code: 'pl', name: 'Polski' },
    { code: 'tr', name: 'Türkçe' },
    { code: 'ar', name: 'العربية' },
    { code: 'hi', name: 'हिन्दी' },
    { code: 'vi', name: 'Tiếng Việt' },
    { code: 'th', name: 'ไทย' },
];

export function WhisperSettings({ settings, onUpdate }: WhisperSettingsProps) {
    const { t } = useI18n();
    const [modelStatuses, setModelStatuses] = useState<Record<string, ModelStatus>>({});
    const [isLoading, setIsLoading] = useState(true);

    const fetchModelStatuses = useCallback(async () => {
        try {
            const info = await window.apiServer.getInfo();
            const response = await fetch(`${info.baseURL}/api/whisper/models`);
            if (response.ok) {
                const data = await response.json();
                const statuses: Record<string, ModelStatus> = {};
                for (const model of WHISPER_MODELS) {
                    const downloadInfo = data.downloadingModels?.[model.id];
                    statuses[model.id] = {
                        downloaded: data.downloadedModels?.includes(model.id) || false,
                        downloading: downloadInfo !== undefined,
                        progress: downloadInfo?.progress || 0,
                        speed: downloadInfo?.speed || 0,
                        eta: downloadInfo?.eta || 0,
                    };
                }
                setModelStatuses(statuses);
            }
        } catch (error) {
            console.error('Failed to fetch whisper model statuses:', error);
        } finally {
            setIsLoading(false);
        }
    }, []);

    useEffect(() => {
        fetchModelStatuses();

        // Poll for download progress
        const interval = setInterval(fetchModelStatuses, 1000);
        return () => clearInterval(interval);
    }, [fetchModelStatuses]);

    const handleWhisperUpdate = (field: keyof AppSettings['whisper'], value: string | boolean) => {
        onUpdate({
            whisper: {
                ...settings.whisper,
                [field]: value,
            },
        });
    };

    const handleDownloadModel = async (modelId: string) => {
        try {
            setModelStatuses(prev => ({
                ...prev,
                [modelId]: { ...prev[modelId], downloading: true, progress: 0, error: undefined },
            }));

            const info = await window.apiServer.getInfo();
            const response = await fetch(`${info.baseURL}/api/whisper/models/${modelId}/download`, {
                method: 'POST',
            });

            if (!response.ok) {
                const error = await response.json();
                throw new Error(error.message || 'Download failed');
            }
        } catch (error) {
            console.error('Failed to start download:', error);
            setModelStatuses(prev => ({
                ...prev,
                [modelId]: {
                    ...prev[modelId],
                    downloading: false,
                    error: error instanceof Error ? error.message : 'Download failed',
                },
            }));
        }
    };

    const handleDeleteModel = async (modelId: string) => {
        if (!confirm(t('settings.whisper.deleteConfirm'))) {
            return;
        }

        try {
            const info = await window.apiServer.getInfo();
            const response = await fetch(`${info.baseURL}/api/whisper/models/${modelId}`, {
                method: 'DELETE',
            });

            if (response.ok) {
                setModelStatuses(prev => ({
                    ...prev,
                    [modelId]: { downloaded: false, downloading: false, progress: 0 },
                }));

                // If deleted model was selected, reset to first available or default
                if (settings.whisper?.model === modelId) {
                    const firstDownloaded = WHISPER_MODELS.find(m => modelStatuses[m.id]?.downloaded && m.id !== modelId);
                    handleWhisperUpdate('model', firstDownloaded?.id || 'base');
                }
            }
        } catch (error) {
            console.error('Failed to delete model:', error);
        }
    };

    const downloadedModels = WHISPER_MODELS.filter(m => modelStatuses[m.id]?.downloaded);

    return (
        <div className="space-y-6">
            {/* Enable Whisper */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.whisper.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.whisper.description')}</p>

                <label className="flex items-center gap-3">
                    <Checkbox checked={settings.whisper?.enabled ?? false} onCheckedChange={checked => handleWhisperUpdate('enabled', checked as boolean)} />
                    <span className="text-sm font-medium">{t('settings.whisper.enableWhisper')}</span>
                </label>
                <p className="text-xs text-muted-foreground ml-7 mt-1">{t('settings.whisper.enableWhisperDesc')}</p>
            </Card>

            {/* Model Selection */}
            {settings.whisper?.enabled && (
                <>
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-4">{t('settings.whisper.modelSelection')}</h3>

                        <div className="space-y-4">
                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.whisper.selectedModel')}</label>
                                <Select
                                    value={settings.whisper?.model || 'base'}
                                    onValueChange={value => handleWhisperUpdate('model', value)}
                                    disabled={downloadedModels.length === 0}
                                >
                                    <SelectTrigger className="w-full">
                                        <SelectValue placeholder={t('settings.whisper.selectModel')} />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {downloadedModels.length === 0 ? (
                                            <SelectItem value="none" disabled>
                                                {t('settings.whisper.noModelsDownloaded')}
                                            </SelectItem>
                                        ) : (
                                            downloadedModels.map(model => (
                                                <SelectItem key={model.id} value={model.id}>
                                                    <span className="flex items-center gap-2">
                                                        {model.name} ({model.size})
                                                        {model.recommended && (
                                                            <span className="px-1 py-0.5 text-[10px] font-medium bg-primary/10 text-primary rounded">
                                                                Recommended
                                                            </span>
                                                        )}
                                                    </span>
                                                </SelectItem>
                                            ))
                                        )}
                                    </SelectContent>
                                </Select>
                                {downloadedModels.length === 0 && <p className="text-xs text-amber-600 mt-2">{t('settings.whisper.downloadModelFirst')}</p>}
                            </div>

                            <div>
                                <label className="block text-sm font-medium mb-2">{t('settings.whisper.language')}</label>
                                <Select value={settings.whisper?.language || 'auto'} onValueChange={value => handleWhisperUpdate('language', value)}>
                                    <SelectTrigger className="w-full">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {WHISPER_LANGUAGES.map(lang => (
                                            <SelectItem key={lang.code} value={lang.code}>
                                                {lang.name}
                                            </SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                                <p className="text-xs text-muted-foreground mt-1">{t('settings.whisper.languageDesc')}</p>
                            </div>
                        </div>
                    </Card>

                    {/* Model Downloads */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-2">{t('settings.whisper.availableModels')}</h3>
                        <p className="text-xs text-muted-foreground mb-4">{t('settings.whisper.availableModelsDesc')}</p>

                        {isLoading ? (
                            <div className="flex items-center justify-center py-8">
                                <Loader2 className="w-6 h-6 animate-spin text-gray-400" />
                            </div>
                        ) : (
                            <div className="space-y-3">
                                {WHISPER_MODELS.map(model => {
                                    const status = modelStatuses[model.id] || { downloaded: false, downloading: false, progress: 0 };

                                    return (
                                        <div key={model.id} className="flex items-center justify-between p-3 rounded-lg bg-gray-50 dark:bg-gray-800/50">
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-medium text-sm">{model.name}</span>
                                                    <span className="text-xs text-muted-foreground">({model.size})</span>
                                                    {model.recommended && (
                                                        <span className="px-1.5 py-0.5 text-[10px] font-medium bg-primary/10 text-primary rounded">
                                                            Recommended
                                                        </span>
                                                    )}
                                                    {status.downloaded && <Check className="w-4 h-4 text-green-500" />}
                                                </div>
                                                <p className="text-xs text-muted-foreground mt-0.5">{model.description}</p>

                                                {status.downloading && (
                                                    <div className="mt-2">
                                                        <Progress value={status.progress} className="h-1.5" />
                                                        <div className="flex items-center justify-between text-xs text-muted-foreground mt-1">
                                                            <span>{Math.round(status.progress)}%</span>
                                                            <span className="flex items-center gap-2">
                                                                {status.speed ? (
                                                                    <>
                                                                        <span>{formatSpeed(status.speed)}</span>
                                                                        <span className="text-gray-400">•</span>
                                                                        <span>
                                                                            {formatEta(status.eta || 0)} {t('settings.whisper.remaining')}
                                                                        </span>
                                                                    </>
                                                                ) : (
                                                                    <span>{t('settings.whisper.calculating')}</span>
                                                                )}
                                                            </span>
                                                        </div>
                                                    </div>
                                                )}

                                                {status.error && (
                                                    <div className="flex items-center gap-1 mt-1 text-xs text-red-500">
                                                        <AlertCircle className="w-3 h-3" />
                                                        {status.error}
                                                    </div>
                                                )}
                                            </div>

                                            <div className="flex items-center gap-2 ml-4">
                                                {status.downloaded ? (
                                                    <Button
                                                        variant="ghost"
                                                        size="sm"
                                                        onClick={() => handleDeleteModel(model.id)}
                                                        className="text-muted-foreground hover:text-destructive"
                                                    >
                                                        <Trash2 className="w-4 h-4" />
                                                    </Button>
                                                ) : status.downloading ? (
                                                    <Button variant="ghost" size="sm" disabled>
                                                        <Loader2 className="w-4 h-4 animate-spin" />
                                                    </Button>
                                                ) : (
                                                    <Button variant="outline" size="sm" onClick={() => handleDownloadModel(model.id)}>
                                                        <Download className="w-4 h-4 mr-1" />
                                                        {t('settings.whisper.download')}
                                                    </Button>
                                                )}
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </Card>
                </>
            )}
        </div>
    );
}

import { useEffect, useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { useI18n } from '@/hooks';
import { Loader2, Settings, Bot, MessageSquare, Sparkles, FileText, FolderOpen, Plug, Palette, Brain, Check, Download, Upload, Cloud } from 'lucide-react';
import JSZip from 'jszip';
import { cn } from '@/lib/utils';
import { disableCloudSync, enableCloudSync, getCloudSyncState, pushCloudSyncSnapshot } from '@/services/cloudSyncApiClient';
import { RearviewCard } from '@/components/settings/RearviewCard';
import { CrystalCard } from '@/components/settings/CrystalCard';
import { ThreadBriefCard } from '@/components/settings/ThreadBriefCard';

const API_BASE_URL = `http://localhost:${import.meta.env.VITE_API_PORT || 23001}`;

interface ExportOptions {
    settings: boolean;
    providers: boolean;
    threads: boolean;
    promptApps: boolean;
    prompts: boolean;
    workspaces: boolean;
    mcpServers: boolean;
    customThemes: boolean;
    memories: boolean;
}

const defaultExportOptions: ExportOptions = {
    settings: true,
    providers: true,
    threads: true,
    promptApps: true,
    prompts: true,
    workspaces: true,
    mcpServers: true,
    customThemes: true,
    memories: true,
};

interface ExportOptionItem {
    key: keyof ExportOptions;
    label: string;
    icon: React.ReactNode;
    description: string;
}

export function DataSettings() {
    const { t } = useI18n();
    const [isExporting, setIsExporting] = useState(false);
    const [isImporting, setIsImporting] = useState(false);
    const [showExportDialog, setShowExportDialog] = useState(false);
    const [exportOptions, setExportOptions] = useState<ExportOptions>(defaultExportOptions);

    const [cloudSyncLoading, setCloudSyncLoading] = useState(false);
    const [cloudSyncEnabled, setCloudSyncEnabled] = useState<boolean | null>(null);
    const [cloudSyncDir, setCloudSyncDir] = useState<string>('');

    const refreshCloudSyncState = async () => {
        try {
            const state = await getCloudSyncState();
            setCloudSyncEnabled(state.enabled);
            setCloudSyncDir(state.syncDir);
        } catch (e) {
            console.warn('Failed to load cloud sync state:', e);
            setCloudSyncEnabled(false);
        }
    };

    useEffect(() => {
        refreshCloudSyncState();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const handleExportOptionChange = (key: keyof ExportOptions) => {
        setExportOptions(prev => ({ ...prev, [key]: !prev[key] }));
    };

    const handleSelectAll = () => {
        setExportOptions(defaultExportOptions);
    };

    const handleSelectNone = () => {
        setExportOptions({
            settings: false,
            providers: false,
            threads: false,
            promptApps: false,
            prompts: false,
            workspaces: false,
            mcpServers: false,
            customThemes: false,
            memories: false,
        });
    };

    const handleExportData = async () => {
        setIsExporting(true);
        setShowExportDialog(false);
        try {
            // Build query params for selective export
            const params = new URLSearchParams();
            Object.entries(exportOptions).forEach(([key, value]) => {
                if (value) params.append('include', key);
            });

            const response = await fetch(`${API_BASE_URL}/api/data/export?${params.toString()}`);
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            // Download as ZIP file
            const blob = await response.blob();
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `alma-backup-${new Date().toISOString().slice(0, 10)}.zip`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
        } catch (error) {
            console.error('Failed to export data:', error);
            alert(t('settings.data.exportFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
        } finally {
            setIsExporting(false);
        }
    };

    const handleImportData = async () => {
        try {
            // Use Electron's native file dialog if available
            const result = await window.selectAndReadFile?.({
                filters: [{ name: 'Backup Files', extensions: ['zip', 'json'] }],
            });

            if (!result) return; // User cancelled

            setIsImporting(true);

            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            let importData: any;

            // Check if it's a ZIP file by file extension
            const isZip = result.filePath.toLowerCase().endsWith('.zip');

            if (isZip) {
                // Parse ZIP file
                // Handle base64-encoded content from IPC
                let bytes: Uint8Array;
                if (result.encoding === 'base64') {
                    // Decode base64 to binary
                    const binaryString = atob(result.content);
                    bytes = new Uint8Array(binaryString.length);
                    for (let i = 0; i < binaryString.length; i++) {
                        bytes[i] = binaryString.charCodeAt(i);
                    }
                } else {
                    // Legacy: direct binary string
                    const binaryString = result.content;
                    bytes = new Uint8Array(binaryString.length);
                    for (let i = 0; i < binaryString.length; i++) {
                        bytes[i] = binaryString.charCodeAt(i);
                    }
                }

                const zip = await JSZip.loadAsync(bytes);
                importData = { version: 1, data: {} };

                // Read manifest if exists
                const manifestFile = zip.file('manifest.json');
                if (manifestFile) {
                    const manifestContent = await manifestFile.async('string');
                    const manifest = JSON.parse(manifestContent);
                    importData.version = manifest.version;
                }

                // Read each data file
                const dataFiles = ['providers', 'threads', 'promptApps', 'prompts', 'workspaces', 'mcpServers', 'customThemes', 'memories', 'settings'];

                for (const fileName of dataFiles) {
                    const file = zip.file(`${fileName}.json`);
                    if (file) {
                        const content = await file.async('string');
                        importData.data[fileName] = JSON.parse(content);
                    }
                }
            } else {
                // Parse as JSON (legacy format)
                importData = JSON.parse(result.content);
            }

            const response = await fetch(`${API_BASE_URL}/api/data/import`, {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify(importData),
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            const responseData = await response.json();

            // Show import results
            const results = responseData.results;
            const summary = [
                `Providers: ${results.providers.imported} imported, ${results.providers.skipped} skipped`,
                `Threads: ${results.threads.imported} imported, ${results.threads.skipped} skipped`,
                `Prompt Apps: ${results.promptApps.imported} imported, ${results.promptApps.skipped} skipped`,
                `Prompts: ${results.prompts.imported} imported, ${results.prompts.skipped} skipped`,
                `Workspaces: ${results.workspaces.imported} imported, ${results.workspaces.skipped} skipped`,
                `MCP Servers: ${results.mcpServers.imported} imported, ${results.mcpServers.skipped} skipped`,
                `Custom Themes: ${results.customThemes.imported} imported, ${results.customThemes.skipped} skipped`,
                `Memories: ${results.memories.imported} imported, ${results.memories.skipped} skipped`,
                `Settings: ${results.settings.imported ? 'imported' : 'not imported'}`,
            ].join('\n');

            alert(t('settings.data.importSuccess') + '\n\n' + summary);
        } catch (error) {
            console.error('Failed to import data:', error);
            alert(t('settings.data.importFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
        } finally {
            setIsImporting(false);
        }
    };

    const exportOptionItems: ExportOptionItem[] = [
        {
            key: 'settings',
            label: t('settings.data.exportOption.settings'),
            icon: <Settings className="size-4" />,
            description: t('settings.data.exportOptionDesc.settings'),
        },
        {
            key: 'providers',
            label: t('settings.data.exportOption.providers'),
            icon: <Bot className="size-4" />,
            description: t('settings.data.exportOptionDesc.providers'),
        },
        {
            key: 'threads',
            label: t('settings.data.exportOption.threads'),
            icon: <MessageSquare className="size-4" />,
            description: t('settings.data.exportOptionDesc.threads'),
        },
        {
            key: 'promptApps',
            label: t('settings.data.exportOption.promptApps'),
            icon: <Sparkles className="size-4" />,
            description: t('settings.data.exportOptionDesc.promptApps'),
        },
        {
            key: 'prompts',
            label: t('settings.data.exportOption.prompts'),
            icon: <FileText className="size-4" />,
            description: t('settings.data.exportOptionDesc.prompts'),
        },
        {
            key: 'workspaces',
            label: t('settings.data.exportOption.workspaces'),
            icon: <FolderOpen className="size-4" />,
            description: t('settings.data.exportOptionDesc.workspaces'),
        },
        {
            key: 'mcpServers',
            label: t('settings.data.exportOption.mcpServers'),
            icon: <Plug className="size-4" />,
            description: t('settings.data.exportOptionDesc.mcpServers'),
        },
        {
            key: 'customThemes',
            label: t('settings.data.exportOption.customThemes'),
            icon: <Palette className="size-4" />,
            description: t('settings.data.exportOptionDesc.customThemes'),
        },
        {
            key: 'memories',
            label: t('settings.data.exportOption.memories'),
            icon: <Brain className="size-4" />,
            description: t('settings.data.exportOptionDesc.memories'),
        },
    ];

    const selectedCount = Object.values(exportOptions).filter(Boolean).length;
    const totalCount = Object.keys(exportOptions).length;

    return (
        <div className="space-y-6">
            {/* Export Options Dialog */}
            <Dialog open={showExportDialog} onOpenChange={setShowExportDialog}>
                <DialogContent className="sm:max-w-lg">
                    <DialogHeader>
                        <DialogTitle className="text-xl">{t('settings.data.selectExportData')}</DialogTitle>
                        <DialogDescription>{t('settings.data.selectExportDataDesc')}</DialogDescription>
                    </DialogHeader>

                    <div className="py-2 px-5">
                        {/* Quick actions */}
                        <div className="flex items-center justify-between mb-4">
                            <span className="text-sm text-muted-foreground">
                                {selectedCount} / {totalCount} {t('settings.data.selected')}
                            </span>
                            <div className="flex gap-2">
                                <Button variant="ghost" size="sm" onClick={handleSelectAll} className="h-7 text-xs">
                                    {t('settings.data.selectAll')}
                                </Button>
                                <Button variant="ghost" size="sm" onClick={handleSelectNone} className="h-7 text-xs">
                                    {t('settings.data.selectNone')}
                                </Button>
                            </div>
                        </div>

                        {/* Options grid */}
                        <div className="grid grid-cols-1 gap-2 max-h-[360px] overflow-y-auto">
                            {exportOptionItems.map(item => {
                                const isSelected = exportOptions[item.key];
                                return (
                                    <button
                                        key={item.key}
                                        type="button"
                                        onClick={() => handleExportOptionChange(item.key)}
                                        className={cn(
                                            'flex items-center gap-3 p-3 rounded-lg border text-left transition-all',
                                            'hover:bg-muted/50',
                                            isSelected ? 'border-primary bg-primary/5 dark:bg-primary/10' : 'border-border bg-background'
                                        )}
                                    >
                                        <div
                                            className={cn(
                                                'flex items-center justify-center size-8 rounded-md transition-colors',
                                                isSelected ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground'
                                            )}
                                        >
                                            {item.icon}
                                        </div>
                                        <div className="flex-1 min-w-0">
                                            <div className="font-medium text-sm">{item.label}</div>
                                            <div className="text-xs text-muted-foreground truncate">{item.description}</div>
                                        </div>
                                        <div
                                            className={cn(
                                                'flex items-center justify-center size-5 rounded-full border-2 transition-all',
                                                isSelected ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/30'
                                            )}
                                        >
                                            {isSelected && <Check className="size-3" strokeWidth={3} />}
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    </div>

                    <DialogFooter className="gap-2 sm:gap-0">
                        <Button variant="outline" onClick={() => setShowExportDialog(false)}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={handleExportData} disabled={selectedCount === 0} className="gap-2">
                            <Download className="size-4" />
                            {t('settings.data.export')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Cloud Sync (Experimental) */}
            <Card className="p-6">
                <div className="flex items-start justify-between gap-4">
                    <div>
                        <h3 className="text-lg font-medium flex items-center gap-2">
                            <Cloud className="size-5" />
                            {t('settings.data.cloudSync')}
                        </h3>
                        <p className="text-sm text-muted-foreground mt-1">{t('settings.data.enableCloudSyncDesc')}</p>
                        {cloudSyncDir ? <p className="text-xs text-muted-foreground mt-2">{cloudSyncDir}</p> : null}
                        <p className="text-xs text-muted-foreground mt-2">⚠️ {t('settings.data.experimentalFeature')}</p>
                    </div>
                    <div className="flex items-center gap-2">
                        <Button
                            variant={cloudSyncEnabled ? 'secondary' : 'default'}
                            disabled={cloudSyncLoading || cloudSyncEnabled === null}
                            onClick={async () => {
                                setCloudSyncLoading(true);
                                try {
                                    if (cloudSyncEnabled) {
                                        await disableCloudSync();
                                    } else {
                                        await enableCloudSync();
                                        await pushCloudSyncSnapshot();
                                    }
                                    await refreshCloudSyncState();
                                } catch (e) {
                                    console.error('Cloud sync toggle failed:', e);
                                    alert(String(e));
                                } finally {
                                    setCloudSyncLoading(false);
                                }
                            }}
                        >
                            {cloudSyncLoading ? <Loader2 className="size-4 animate-spin" /> : null}
                            {cloudSyncEnabled ? t('common.disable') : t('settings.data.enableCloudSync')}
                        </Button>
                        <Button
                            variant="outline"
                            disabled={cloudSyncLoading || !cloudSyncEnabled}
                            onClick={async () => {
                                setCloudSyncLoading(true);
                                try {
                                    await pushCloudSyncSnapshot();
                                    await refreshCloudSyncState();
                                } catch (e) {
                                    console.error('Cloud sync snapshot failed:', e);
                                    alert(String(e));
                                } finally {
                                    setCloudSyncLoading(false);
                                }
                            }}
                        >
                            {t('common.refresh')}
                        </Button>
                    </div>
                </div>
            </Card>

            {/* Data Management */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.data.dataManagement')}</h3>
                <div className="grid grid-cols-2 gap-4">
                    <Button variant="outline" onClick={() => setShowExportDialog(true)} disabled={isExporting} className="h-auto py-4 flex-col gap-2">
                        {isExporting ? <Loader2 className="size-5 animate-spin" /> : <Download className="size-5" />}
                        <span>{t('settings.data.exportData')}</span>
                    </Button>
                    <Button variant="outline" onClick={handleImportData} disabled={isImporting} className="h-auto py-4 flex-col gap-2">
                        {isImporting ? <Loader2 className="size-5 animate-spin" /> : <Upload className="size-5" />}
                        <span>{t('settings.data.importData')}</span>
                    </Button>
                </div>
            </Card>

            <RearviewCard />

            <CrystalCard />
            <ThreadBriefCard />
        </div>
    );
}

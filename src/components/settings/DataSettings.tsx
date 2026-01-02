import { useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { useI18n } from '@/hooks';
import { Loader2 } from 'lucide-react';
import JSZip from 'jszip';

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

export function DataSettings() {
    const { t } = useI18n();
    const [isExporting, setIsExporting] = useState(false);
    const [isImporting, setIsImporting] = useState(false);
    const [showExportDialog, setShowExportDialog] = useState(false);
    const [exportOptions, setExportOptions] = useState<ExportOptions>(defaultExportOptions);

    const handleExportOptionChange = (key: keyof ExportOptions, checked: boolean) => {
        setExportOptions(prev => ({ ...prev, [key]: checked }));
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

    const exportOptionItems: { key: keyof ExportOptions; label: string }[] = [
        { key: 'settings', label: t('settings.data.exportOption.settings') },
        { key: 'providers', label: t('settings.data.exportOption.providers') },
        { key: 'threads', label: t('settings.data.exportOption.threads') },
        { key: 'promptApps', label: t('settings.data.exportOption.promptApps') },
        { key: 'prompts', label: t('settings.data.exportOption.prompts') },
        { key: 'workspaces', label: t('settings.data.exportOption.workspaces') },
        { key: 'mcpServers', label: t('settings.data.exportOption.mcpServers') },
        { key: 'customThemes', label: t('settings.data.exportOption.customThemes') },
        { key: 'memories', label: t('settings.data.exportOption.memories') },
    ];

    const hasAnySelected = Object.values(exportOptions).some(v => v);

    return (
        <div className="space-y-6">
            {/* Export Options Dialog */}
            <Dialog open={showExportDialog} onOpenChange={setShowExportDialog}>
                <DialogContent className="sm:max-w-md">
                    <DialogHeader>
                        <DialogTitle>{t('settings.data.selectExportData')}</DialogTitle>
                    </DialogHeader>
                    <div className="py-4">
                        <div className="flex gap-2 mb-4">
                            <Button variant="outline" size="sm" onClick={handleSelectAll}>
                                {t('settings.data.selectAll')}
                            </Button>
                            <Button variant="outline" size="sm" onClick={handleSelectNone}>
                                {t('settings.data.selectNone')}
                            </Button>
                        </div>
                        <div className="space-y-3">
                            {exportOptionItems.map(item => (
                                <label key={item.key} className="flex items-center gap-3 cursor-pointer">
                                    <Checkbox checked={exportOptions[item.key]} onCheckedChange={checked => handleExportOptionChange(item.key, !!checked)} />
                                    <span className="text-sm">{item.label}</span>
                                </label>
                            ))}
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setShowExportDialog(false)}>
                            {t('common.cancel')}
                        </Button>
                        <Button onClick={handleExportData} disabled={!hasAnySelected}>
                            {t('settings.data.export')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Data Management */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.data.dataManagement')}</h3>
                <div className="grid grid-cols-2 gap-4">
                    <Button variant="outline" onClick={() => setShowExportDialog(true)} disabled={isExporting}>
                        {isExporting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                        {t('settings.data.exportData')}
                    </Button>
                    <Button variant="outline" onClick={handleImportData} disabled={isImporting}>
                        {isImporting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                        {t('settings.data.importData')}
                    </Button>
                </div>
            </Card>
        </div>
    );
}

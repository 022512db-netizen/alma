import { useCallback, useState } from 'react';
import { domToPng } from 'modern-screenshot';
import { writeImageToClipboard } from '@/lib/clipboard';

export interface ExportOptions {
    scale?: number;
    backgroundColor?: string;
}

export interface UseConversationExportResult {
    isExporting: boolean;
    exportToDataURL: (element: HTMLElement, options?: ExportOptions) => Promise<string>;
    saveToFile: (dataURL: string, filename?: string) => void;
    copyToClipboard: (dataURL: string) => Promise<boolean>;
}

export function useConversationExport(): UseConversationExportResult {
    const [isExporting, setIsExporting] = useState(false);

    const exportToDataURL = useCallback(async (element: HTMLElement, options?: ExportOptions): Promise<string> => {
        setIsExporting(true);
        try {
            const dataURL = await domToPng(element, {
                scale: options?.scale ?? 2,
                backgroundColor: options?.backgroundColor ?? '#ffffff',
                filter: node => {
                    // Skip elements with data-export-ignore attribute
                    if (node instanceof HTMLElement && node.dataset.exportIgnore === 'true') {
                        return false;
                    }
                    return true;
                },
            });
            return dataURL;
        } finally {
            setIsExporting(false);
        }
    }, []);

    const saveToFile = useCallback((dataURL: string, filename?: string) => {
        const timestamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
        const finalFilename = filename ?? `conversation-${timestamp}.png`;

        const link = document.createElement('a');
        link.download = finalFilename;
        link.href = dataURL;
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
    }, []);

    const copyToClipboard = useCallback(async (dataURL: string): Promise<boolean> => {
        return writeImageToClipboard(dataURL);
    }, []);

    return {
        isExporting,
        exportToDataURL,
        saveToFile,
        copyToClipboard,
    };
}

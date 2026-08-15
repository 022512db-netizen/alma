import { memo, useState, useEffect, useMemo } from 'react';
import i18n from '@/lib/i18n';
import { Loader2 } from 'lucide-react';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { useTheme } from '@/hooks';
import * as XLSX from 'xlsx';

interface ExcelPreviewProps {
    src: string;
    filePath: string;
}

interface SheetData {
    name: string;
    data: (string | number | boolean | null)[][];
}

export const ExcelPreview = memo(function ExcelPreview({ src }: ExcelPreviewProps) {
    const [sheets, setSheets] = useState<SheetData[]>([]);
    const [activeSheet, setActiveSheet] = useState<string>('');
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const { effectiveTheme } = useTheme();

    useEffect(() => {
        let mounted = true;

        const loadExcel = async () => {
            try {
                setIsLoading(true);
                setError(null);

                const response = await fetch(src);
                if (!response.ok) throw new Error('Failed to fetch spreadsheet');

                const arrayBuffer = await response.arrayBuffer();
                const workbook = XLSX.read(arrayBuffer, { type: 'array' });

                const parsedSheets: SheetData[] = workbook.SheetNames.map(name => {
                    const worksheet = workbook.Sheets[name];
                    const data = XLSX.utils.sheet_to_json<(string | number | boolean | null)[]>(worksheet, {
                        header: 1,
                        defval: null,
                    });
                    return { name, data };
                });

                if (mounted) {
                    setSheets(parsedSheets);
                    setActiveSheet(parsedSheets[0]?.name || '');
                    setIsLoading(false);
                }
            } catch (err) {
                if (mounted) {
                    setError(err instanceof Error ? err.message : 'Failed to load spreadsheet');
                    setIsLoading(false);
                }
            }
        };

        loadExcel();

        return () => {
            mounted = false;
        };
    }, [src]);

    const currentSheet = useMemo(() => sheets.find(s => s.name === activeSheet), [sheets, activeSheet]);

    const isDark = effectiveTheme === 'dark';
    const borderColor = isDark ? '#404040' : '#e0e0e0';
    const headerBg = isDark ? '#2a2a2a' : '#f5f5f5';

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="size-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-destructive">
                <p>
                    {i18n.t('artifactsUi.failedLoadSpreadsheet')}: {error}
                </p>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Sheet tabs */}
            {sheets.length > 1 && (
                <div className="flex items-center gap-1 p-2 border-b border-border/50 overflow-x-auto">
                    {sheets.map(sheet => (
                        <button
                            key={sheet.name}
                            type="button"
                            onClick={() => setActiveSheet(sheet.name)}
                            className={`px-3 py-1 text-xs rounded-md transition-colors ${
                                activeSheet === sheet.name ? 'bg-primary text-primary-foreground' : 'bg-muted hover:bg-muted/80 text-muted-foreground'
                            }`}
                        >
                            {sheet.name}
                        </button>
                    ))}
                </div>
            )}

            {/* Table content */}
            <OverflowContainer className="flex-1 min-h-0">
                <div className="p-4">
                    {currentSheet && currentSheet.data.length > 0 && (
                        <table className="w-full border-collapse text-sm" style={{ borderColor }}>
                            <tbody>
                                {currentSheet.data.map((row, rowIndex) => (
                                    <tr key={rowIndex}>
                                        {/* Row number */}
                                        <td
                                            className="border px-2 py-1 text-right text-muted-foreground/60 select-none"
                                            style={{
                                                borderColor,
                                                backgroundColor: headerBg,
                                                minWidth: '40px',
                                            }}
                                        >
                                            {rowIndex + 1}
                                        </td>
                                        {/* Data cells */}
                                        {row.map((cell, cellIndex) => (
                                            <td
                                                key={cellIndex}
                                                className={`border px-2 py-1 ${rowIndex === 0 ? 'font-medium' : ''}`}
                                                style={{
                                                    borderColor,
                                                    backgroundColor: rowIndex === 0 ? headerBg : undefined,
                                                }}
                                            >
                                                {cell?.toString() || ''}
                                            </td>
                                        ))}
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    )}
                    {currentSheet && currentSheet.data.length === 0 && (
                        <div className="text-center text-muted-foreground py-8">{i18n.t('artifactsUi.sheetEmpty')}</div>
                    )}
                </div>
            </OverflowContainer>
        </div>
    );
});

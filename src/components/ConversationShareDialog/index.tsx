import { memo, useCallback, useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import { TransformWrapper, TransformComponent } from 'react-zoom-pan-pinch';
import type { ChatMessage } from '@/types/chat';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Label } from '@/components/ui/label';
import { Download, Copy, Loader2, ZoomIn, ZoomOut, RotateCcw } from 'lucide-react';
import { useI18n } from '@/hooks';
import { MessageSelector } from './MessageSelector';
import { SharePreview, type SharePreviewOptions } from './SharePreview';
import { useConversationExport } from './useConversationExport';

interface ConversationShareDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    messages: ChatMessage[];
    title?: string;
}

export const ConversationShareDialog = memo(function ConversationShareDialog({ open, onOpenChange, messages, title }: ConversationShareDialogProps) {
    const { t } = useI18n();
    const previewRef = useRef<HTMLDivElement>(null);
    const { isExporting, exportToDataURL, saveToFile, copyToClipboard } = useConversationExport();

    // State for selected messages
    const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());

    // State for export options
    const [includeHeader, setIncludeHeader] = useState(true);
    const [includeTimestamp, setIncludeTimestamp] = useState(false);

    // State for preview
    const [previewDataUrl, setPreviewDataUrl] = useState<string | null>(null);
    const [isGeneratingPreview, setIsGeneratingPreview] = useState(false);

    // Initialize selection with all messages when dialog opens
    useEffect(() => {
        if (open && messages.length > 0) {
            setSelectedIds(new Set(messages.map(m => m.id)));
            setPreviewDataUrl(null);
        }
    }, [open, messages]);

    // Generate preview when selection or options change
    useEffect(() => {
        if (!open || selectedIds.size === 0) {
            setPreviewDataUrl(null);
            return;
        }

        const generatePreview = async () => {
            setIsGeneratingPreview(true);
            // Wait for the preview to render
            await new Promise(resolve => setTimeout(resolve, 100));

            if (previewRef.current) {
                try {
                    // Get computed background color for export
                    const computedStyle = getComputedStyle(document.documentElement);
                    const bgColor = computedStyle.getPropertyValue('--background').trim();
                    // Convert HSL to actual color if needed
                    const backgroundColor = bgColor.startsWith('hsl') || bgColor.includes(' ') ? `hsl(${bgColor})` : bgColor || '#ffffff';

                    const dataUrl = await exportToDataURL(previewRef.current, {
                        scale: 1, // Lower for preview
                        backgroundColor,
                    });
                    setPreviewDataUrl(dataUrl);
                } catch (error) {
                    console.error('Failed to generate preview:', error);
                }
            }
            setIsGeneratingPreview(false);
        };

        const debounceTimer = setTimeout(generatePreview, 300);
        return () => clearTimeout(debounceTimer);
    }, [open, selectedIds, includeHeader, includeTimestamp, exportToDataURL]);

    const handleSaveToFile = useCallback(async () => {
        if (!previewRef.current || selectedIds.size === 0) return;

        try {
            // Get computed background color
            const computedStyle = getComputedStyle(document.documentElement);
            const bgColor = computedStyle.getPropertyValue('--background').trim();
            const backgroundColor = bgColor.startsWith('hsl') || bgColor.includes(' ') ? `hsl(${bgColor})` : bgColor || '#ffffff';

            const dataUrl = await exportToDataURL(previewRef.current, {
                scale: 2, // Higher quality for save
                backgroundColor,
            });
            saveToFile(dataUrl);
            toast.success(t('share.savedToFile'));
        } catch (error) {
            console.error('Failed to export:', error);
            toast.error(t('share.exportFailed'));
        }
    }, [selectedIds, exportToDataURL, saveToFile, t]);

    const handleCopyToClipboard = useCallback(async () => {
        if (!previewRef.current || selectedIds.size === 0) return;

        try {
            // Get computed background color
            const computedStyle = getComputedStyle(document.documentElement);
            const bgColor = computedStyle.getPropertyValue('--background').trim();
            const backgroundColor = bgColor.startsWith('hsl') || bgColor.includes(' ') ? `hsl(${bgColor})` : bgColor || '#ffffff';

            const dataUrl = await exportToDataURL(previewRef.current, {
                scale: 2,
                backgroundColor,
            });
            const success = await copyToClipboard(dataUrl);
            if (success) {
                toast.success(t('share.copiedToClipboard'));
            } else {
                toast.error(t('share.copyFailed'));
            }
        } catch (error) {
            console.error('Failed to copy:', error);
            toast.error(t('share.copyFailed'));
        }
    }, [selectedIds, exportToDataURL, copyToClipboard, t]);

    const previewOptions: SharePreviewOptions = {
        includeHeader,
        includeTimestamp,
        title,
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-4xl max-h-[90vh] flex flex-col px-6">
                <DialogHeader>
                    <DialogTitle>{t('share.title')}</DialogTitle>
                </DialogHeader>

                <div className="flex-1 overflow-hidden flex flex-col gap-4">
                    {/* Message selector */}
                    <MessageSelector messages={messages} selectedIds={selectedIds} onSelectionChange={setSelectedIds} />

                    {/* Options */}
                    <div className="flex flex-wrap gap-4 py-2 border-t border-b">
                        <Label className="flex items-center gap-2 cursor-pointer">
                            <Checkbox checked={includeHeader} onCheckedChange={checked => setIncludeHeader(checked === true)} />
                            <span className="text-sm">{t('share.includeHeader')}</span>
                        </Label>
                        <Label className="flex items-center gap-2 cursor-pointer">
                            <Checkbox checked={includeTimestamp} onCheckedChange={checked => setIncludeTimestamp(checked === true)} />
                            <span className="text-sm">{t('share.includeTimestamp')}</span>
                        </Label>
                    </div>

                    {/* Preview */}
                    <div className="flex-1 min-h-0">
                        <div className="flex items-center justify-between mb-2">
                            <div className="text-sm font-medium">{t('share.preview')}</div>
                            <div className="text-xs text-muted-foreground">{t('share.previewHint')}</div>
                        </div>
                        <div className="relative h-[280px] rounded-md border bg-muted/30 overflow-hidden">
                            {selectedIds.size === 0 ? (
                                <div className="flex items-center justify-center h-full text-muted-foreground">{t('share.noMessagesSelected')}</div>
                            ) : isGeneratingPreview ? (
                                <div className="flex items-center justify-center h-full">
                                    <Loader2 className="size-6 animate-spin text-muted-foreground" />
                                </div>
                            ) : previewDataUrl ? (
                                <TransformWrapper initialScale={0.4} minScale={0.1} maxScale={2} centerOnInit wheel={{ step: 0.1 }}>
                                    {({ zoomIn, zoomOut, resetTransform }) => (
                                        <>
                                            <div className="absolute top-2 right-2 z-10 flex gap-1">
                                                <Button variant="secondary" size="icon" className="size-7" onClick={() => zoomIn()}>
                                                    <ZoomIn className="size-3.5" />
                                                </Button>
                                                <Button variant="secondary" size="icon" className="size-7" onClick={() => zoomOut()}>
                                                    <ZoomOut className="size-3.5" />
                                                </Button>
                                                <Button variant="secondary" size="icon" className="size-7" onClick={() => resetTransform()}>
                                                    <RotateCcw className="size-3.5" />
                                                </Button>
                                            </div>
                                            <TransformComponent wrapperClass="!w-full !h-full" contentClass="!w-full !h-full flex items-center justify-center">
                                                <img src={previewDataUrl} alt="Preview" className="shadow-lg rounded" />
                                            </TransformComponent>
                                        </>
                                    )}
                                </TransformWrapper>
                            ) : null}
                        </div>
                    </div>

                    {/* Actions */}
                    <div className="flex justify-end gap-2 pt-2">
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            {t('common.cancel')}
                        </Button>
                        <Button variant="outline" onClick={handleCopyToClipboard} disabled={selectedIds.size === 0 || isExporting}>
                            {isExporting ? <Loader2 className="size-4 mr-2 animate-spin" /> : <Copy className="size-4 mr-2" />}
                            {t('share.copyToClipboard')}
                        </Button>
                        <Button onClick={handleSaveToFile} disabled={selectedIds.size === 0 || isExporting}>
                            {isExporting ? <Loader2 className="size-4 mr-2 animate-spin" /> : <Download className="size-4 mr-2" />}
                            {t('share.saveAsPng')}
                        </Button>
                    </div>
                </div>

                {/* Hidden preview container for export */}
                <div
                    style={{
                        position: 'absolute',
                        left: '-9999px',
                        top: 0,
                        pointerEvents: 'none',
                    }}
                >
                    <SharePreview ref={previewRef} messages={messages} selectedIds={selectedIds} options={previewOptions} />
                </div>
            </DialogContent>
        </Dialog>
    );
});

// eslint-disable-next-line react-refresh/only-export-components
export { useConversationExport } from './useConversationExport';

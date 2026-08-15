import { memo } from 'react';
import i18n from '@/lib/i18n';
import { FileQuestion } from 'lucide-react';

interface UnsupportedPreviewProps {
    filePath: string;
    extension: string;
}

export const UnsupportedPreview = memo(function UnsupportedPreview({ extension }: UnsupportedPreviewProps) {
    return (
        <div className="flex flex-col items-center justify-center h-full text-muted-foreground gap-3">
            <FileQuestion className="size-12 opacity-50" />
            <div className="text-center">
                <p className="text-sm font-medium">{i18n.t('artifactsUi.previewUnavailable')}</p>
                <p className="text-xs mt-1">{i18n.t('artifactsUi.fileTypeNotSupported', { extension })}</p>
            </div>
        </div>
    );
});

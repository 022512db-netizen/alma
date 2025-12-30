import { memo } from 'react';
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
                <p className="text-sm font-medium">Preview not available</p>
                <p className="text-xs mt-1">
                    File type <code className="bg-muted px-1 rounded">.{extension}</code> is not supported
                </p>
            </div>
        </div>
    );
});

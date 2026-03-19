import { memo, useState, useEffect } from 'react';
import { Loader2 } from 'lucide-react';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { useTheme } from '@/hooks';

interface DocxPreviewProps {
    src: string;
    filePath: string;
}

export const DocxPreview = memo(function DocxPreview({ src }: DocxPreviewProps) {
    const [htmlContent, setHtmlContent] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const { effectiveTheme } = useTheme();

    useEffect(() => {
        let mounted = true;

        const loadDocx = async () => {
            try {
                setIsLoading(true);
                setError(null);

                const response = await fetch(src);
                if (!response.ok) throw new Error('Failed to fetch document');

                const arrayBuffer = await response.arrayBuffer();

                // Use mammoth via dynamic import to convert DOCX to HTML
                const mammoth = await import('mammoth');
                const result = await mammoth.convertToHtml({ arrayBuffer });

                if (mounted) {
                    setHtmlContent(result.value);
                    setIsLoading(false);
                }
            } catch (err) {
                if (mounted) {
                    setError(err instanceof Error ? err.message : 'Failed to load document');
                    setIsLoading(false);
                }
            }
        };

        loadDocx();

        return () => {
            mounted = false;
        };
    }, [src]);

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
                <p>Failed to load document: {error}</p>
            </div>
        );
    }

    const isDark = effectiveTheme === 'dark';

    return (
        <OverflowContainer className="h-full">
            <style>
                {`
                    .docx-content {
                        font-family: 'Segoe UI', Tahoma, Geneva, Verdana, sans-serif;
                        line-height: 1.6;
                        color: ${isDark ? '#e5e5e5' : '#1a1a1a'};
                        padding: 24px;
                        max-width: 800px;
                        margin: 0 auto;
                    }
                    .docx-content h1, .docx-content h2, .docx-content h3,
                    .docx-content h4, .docx-content h5, .docx-content h6 {
                        margin-top: 1.5em;
                        margin-bottom: 0.5em;
                    }
                    .docx-content p {
                        margin: 0.5em 0;
                    }
                    .docx-content table {
                        border-collapse: collapse;
                        width: 100%;
                        margin: 16px 0;
                    }
                    .docx-content th, .docx-content td {
                        border: 1px solid ${isDark ? '#404040' : '#e0e0e0'};
                        padding: 8px 12px;
                        text-align: left;
                    }
                    .docx-content th {
                        background: ${isDark ? '#2a2a2a' : '#f5f5f5'};
                    }
                    .docx-content img {
                        max-width: 100%;
                        height: auto;
                    }
                    .docx-content ul, .docx-content ol {
                        padding-left: 2em;
                        margin: 0.5em 0;
                    }
                    .docx-content li {
                        margin: 0.25em 0;
                    }
                `}
            </style>
            <div className="docx-content" dangerouslySetInnerHTML={{ __html: htmlContent || '' }} />
        </OverflowContainer>
    );
});

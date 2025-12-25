import { useRef, useEffect, useState } from 'react';
import type { Artifact } from '@/types/artifact';
import { useTheme } from '@/hooks';

interface HtmlRendererProps {
    artifact: Artifact;
}

export function HtmlRenderer({ artifact }: HtmlRendererProps) {
    const iframeRef = useRef<HTMLIFrameElement>(null);
    const { effectiveTheme } = useTheme();
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (!iframeRef.current) return;

        try {
            // Inject theme-aware styles
            const themeStyles = `
                <style>
                    :root {
                        color-scheme: ${effectiveTheme === 'dark' ? 'dark' : 'light'};
                    }
                    body {
                        font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
                        margin: 0;
                        padding: 16px;
                        background: ${effectiveTheme === 'dark' ? '#1a1a1a' : '#ffffff'};
                        color: ${effectiveTheme === 'dark' ? '#e5e5e5' : '#1a1a1a'};
                    }
                </style>
            `;

            // Wrap content with base HTML structure if needed
            let htmlContent = artifact.content;
            if (!htmlContent.includes('<html') && !htmlContent.includes('<!DOCTYPE')) {
                htmlContent = `<!DOCTYPE html>
<html>
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    ${themeStyles}
</head>
<body>
    ${artifact.content}
</body>
</html>`;
            } else {
                // Inject theme styles into existing HTML
                htmlContent = htmlContent.replace('</head>', `${themeStyles}</head>`);
            }

            iframeRef.current.srcdoc = htmlContent;
            setError(null);
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to render HTML');
        }
    }, [artifact.content, effectiveTheme]);

    if (error) {
        return (
            <div className="flex items-center justify-center h-full p-4">
                <div className="text-destructive text-sm">{error}</div>
            </div>
        );
    }

    return <iframe ref={iframeRef} className="w-full h-full border-0" sandbox="allow-scripts" title={artifact.title} />;
}

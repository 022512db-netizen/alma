import { useRef, useEffect, useState } from 'react';
import type { Artifact } from '@/types/artifact';
import { useTheme } from '@/hooks';
import { AlertCircle } from 'lucide-react';

interface ReactRendererProps {
    artifact: Artifact;
}

export function ReactRenderer({ artifact }: ReactRendererProps) {
    const iframeRef = useRef<HTMLIFrameElement>(null);
    const { effectiveTheme } = useTheme();
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (!iframeRef.current) return;

        try {
            // Create a sandboxed React environment
            const htmlContent = `<!DOCTYPE html>
<html>
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <script src="https://unpkg.com/react@18/umd/react.development.js" crossorigin></script>
    <script src="https://unpkg.com/react-dom@18/umd/react-dom.development.js" crossorigin></script>
    <script src="https://unpkg.com/@babel/standalone/babel.min.js"></script>
    <style>
        :root {
            color-scheme: ${effectiveTheme === 'dark' ? 'dark' : 'light'};
        }
        * {
            box-sizing: border-box;
        }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
            margin: 0;
            padding: 16px;
            background: ${effectiveTheme === 'dark' ? '#1a1a1a' : '#ffffff'};
            color: ${effectiveTheme === 'dark' ? '#e5e5e5' : '#1a1a1a'};
        }
        .error-boundary {
            color: #ef4444;
            padding: 16px;
            border: 1px solid #ef4444;
            border-radius: 8px;
            background: rgba(239, 68, 68, 0.1);
        }
    </style>
</head>
<body>
    <div id="root"></div>
    <script type="text/babel" data-presets="react">
        try {
            // User component code
            ${artifact.content}

            // Find the default export or the first function component
            const RenderComponent = typeof App !== 'undefined' ? App :
                             typeof Main !== 'undefined' ? Main :
                             typeof Default !== 'undefined' ? Default : null;

            if (RenderComponent) {
                const root = ReactDOM.createRoot(document.getElementById('root'));
                root.render(React.createElement(RenderComponent));
            } else {
                document.getElementById('root').innerHTML = '<div class="error-boundary">No component found. Export a component named App, Main, or Default.</div>';
            }
        } catch (error) {
            document.getElementById('root').innerHTML = '<div class="error-boundary">Error: ' + error.message + '</div>';
        }
    </script>
</body>
</html>`;

            iframeRef.current.srcdoc = htmlContent;
            setError(null);
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to render React component');
        }
    }, [artifact.content, effectiveTheme]);

    if (error) {
        return (
            <div className="flex flex-col items-center justify-center h-full p-4 gap-2">
                <AlertCircle className="size-8 text-destructive" />
                <div className="text-destructive text-sm text-center">{error}</div>
            </div>
        );
    }

    return <iframe ref={iframeRef} className="w-full h-full border-0" sandbox="allow-scripts" title={artifact.title} />;
}

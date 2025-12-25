import { memo, useEffect, useRef } from 'react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import type { Artifact } from '@/types/artifact';
import { getDisplayLanguage } from '@/lib/artifactParser';
import { ScrollArea } from '@/components/ui/scroll-area';
import { useTheme } from '@/hooks';

interface CodeRendererProps {
    artifact: Artifact;
}

export const CodeRenderer = memo(function CodeRenderer({ artifact }: CodeRendererProps) {
    const language = getDisplayLanguage(artifact);
    const { effectiveTheme } = useTheme();
    const scrollRef = useRef<HTMLDivElement>(null);
    const prevContentLengthRef = useRef<number>(0);

    // Auto-scroll to bottom when content grows (streaming)
    useEffect(() => {
        const currentLength = artifact.content.length;
        const isGrowing = currentLength > prevContentLengthRef.current;
        prevContentLengthRef.current = currentLength;

        // Only auto-scroll if content is growing (streaming)
        if (scrollRef.current && isGrowing) {
            const viewport = scrollRef.current.querySelector('[data-radix-scroll-area-viewport]');
            if (viewport) {
                viewport.scrollTop = viewport.scrollHeight;
            }
        }
    }, [artifact.content]);

    const isDark = effectiveTheme === 'dark';

    // During streaming, render plain text to avoid syntax highlighter flickering
    // SyntaxHighlighter re-parses and re-renders the entire content on each update,
    // which causes visible flickering between highlighted and unhighlighted states
    if (artifact.isStreaming) {
        return (
            <ScrollArea className="h-full" ref={scrollRef}>
                <pre
                    className="font-mono text-sm overflow-hidden"
                    style={{
                        margin: 0,
                        padding: '1rem',
                        fontSize: '0.8125rem',
                        background: 'transparent',
                        whiteSpace: 'pre-wrap',
                        wordWrap: 'break-word',
                        overflowWrap: 'break-word',
                        color: isDark ? '#abb2bf' : '#383a42',
                    }}
                >
                    {artifact.content}
                </pre>
            </ScrollArea>
        );
    }

    return (
        <ScrollArea className="h-full" ref={scrollRef}>
            <SyntaxHighlighter
                className="overflow-hidden"
                codeTagProps={{
                    className: 'font-mono text-sm',
                }}
                customStyle={{
                    margin: 0,
                    padding: '1rem',
                    fontSize: '0.8125rem',
                    background: 'transparent',
                    whiteSpace: 'pre-wrap',
                    wordWrap: 'break-word',
                    overflowWrap: 'break-word',
                }}
                language={language}
                showLineNumbers={true}
                lineNumberStyle={{
                    color: 'hsl(var(--muted-foreground))',
                    paddingRight: '1rem',
                    minWidth: '2.5rem',
                    whiteSpace: 'nowrap',
                    opacity: 0.5,
                }}
                style={isDark ? oneDark : oneLight}
            >
                {artifact.content}
            </SyntaxHighlighter>
        </ScrollArea>
    );
});

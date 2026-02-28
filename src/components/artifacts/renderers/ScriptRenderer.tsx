import { memo, useState, useCallback, useRef, useEffect, useMemo } from 'react';
import type { Artifact } from '@/types/artifact';
import type { BunExecutionResult } from '@/types/bun';
import { getDisplayLanguage } from '@/lib/artifactParser';
import { highlightCode } from '@/lib/shikiHighlighter';
import { ScrollArea, ScrollBar } from '@/components/ui/scroll-area';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/hooks';
import { bunApiClient } from '@/services/bunApiClient';
import { Play, Square, Loader2, AlertCircle, CheckCircle } from 'lucide-react';
import { cn } from '@/lib/utils';

interface ScriptRendererProps {
    artifact: Artifact;
}

type ExecutionState = 'idle' | 'running' | 'completed' | 'error';

// Parse Shiki HTML output to extract individual line HTML
function parseShikiLines(html: string): string[] {
    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    const lines: string[] = [];
    for (let i = 0; i < starts.length; i++) {
        const start = starts[i];
        const end = i + 1 < starts.length ? starts[i + 1] : codeContent.length;
        let line = codeContent.slice(start, end).trim();
        if (!line.endsWith('</span>')) {
            const lastSpanClose = line.lastIndexOf('</span>');
            if (lastSpanClose !== -1) {
                line = line.slice(0, lastSpanClose + 7);
            }
        }
        lines.push(line);
    }

    return lines;
}

export const ScriptRenderer = memo(function ScriptRenderer({ artifact }: ScriptRendererProps) {
    const language = getDisplayLanguage(artifact);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const [executionState, setExecutionState] = useState<ExecutionState>('idle');
    const [output, setOutput] = useState<string>('');
    const [result, setResult] = useState<BunExecutionResult | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);

    const outputRef = useRef<HTMLDivElement>(null);
    const executionIdRef = useRef<string | null>(null);

    const rawLines = useMemo(() => artifact.content.split('\n'), [artifact.content]);

    // Run syntax highlighting
    useEffect(() => {
        if (!artifact.content) {
            setHighlightedLines([]);
            return;
        }

        highlightCode(artifact.content, language, isDark)
            .then(result => {
                const parsedLines = parseShikiLines(result);
                setHighlightedLines(parsedLines);
            })
            .catch(() => {
                const plainLines = artifact.content.split('\n').map(line => `<span class="line">${line.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</span>`);
                setHighlightedLines(plainLines);
            });
    }, [artifact.content, language, isDark]);

    // Auto-scroll output
    useEffect(() => {
        if (outputRef.current) {
            const viewport = outputRef.current.querySelector('[data-radix-scroll-area-viewport]');
            if (viewport) {
                viewport.scrollTop = viewport.scrollHeight;
            }
        }
    }, [output]);

    const handleRun = useCallback(async () => {
        setExecutionState('running');
        setOutput('');
        setResult(null);
        setError(null);

        try {
            const session = await bunApiClient.executeWithOutput(
                {
                    code: artifact.content,
                    language: language === 'javascript' ? 'javascript' : 'typescript',
                    timeout: 30000,
                    allowNetwork: true,
                },
                (_type, data) => {
                    setOutput(prev => prev + data);
                }
            );

            executionIdRef.current = session.id;
            setResult(session.result || null);
            setExecutionState(session.result?.success ? 'completed' : 'error');

            if (!session.result?.success && session.result?.error) {
                setError(session.result.error);
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Execution failed');
            setExecutionState('error');
        }
    }, [artifact.content, language]);

    const handleStop = useCallback(async () => {
        if (executionIdRef.current) {
            try {
                await bunApiClient.cancel(executionIdRef.current);
                setExecutionState('idle');
            } catch (err) {
                console.error('Failed to cancel execution:', err);
            }
        }
    }, []);

    const renderStatusIcon = () => {
        switch (executionState) {
            case 'running':
                return <Loader2 className="h-4 w-4 animate-spin" />;
            case 'completed':
                return <CheckCircle className="h-4 w-4 text-green-500" />;
            case 'error':
                return <AlertCircle className="h-4 w-4 text-red-500" />;
            default:
                return null;
        }
    };

    const isHighlightValid = highlightedLines.length === rawLines.length;

    return (
        <div className="flex flex-col h-full">
            {/* Toolbar */}
            <div className="flex items-center gap-2 p-2 border-b border-border bg-muted/30">
                {executionState === 'running' ? (
                    <Button size="sm" variant="destructive" onClick={handleStop}>
                        <Square className="h-4 w-4 mr-1" />
                        Stop
                    </Button>
                ) : (
                    <Button size="sm" onClick={handleRun}>
                        <Play className="h-4 w-4 mr-1" />
                        Run
                    </Button>
                )}

                <div className="flex items-center gap-2 ml-auto text-xs text-muted-foreground">
                    {renderStatusIcon()}
                    {result && (
                        <span>
                            {result.duration}ms
                            {result.exitCode !== 0 && ` (exit: ${result.exitCode})`}
                        </span>
                    )}
                </div>
            </div>

            {/* Code Section */}
            <div className="flex-1 min-h-0 overflow-hidden">
                <ScrollArea className="h-full">
                    <div className="w-max min-w-full">
                        {rawLines.map((rawLine, lineIndex) => {
                            const hasHighlight = isHighlightValid && lineIndex < highlightedLines.length;

                            return (
                                <div key={lineIndex} className="flex font-mono text-[0.8125rem] leading-[1.5] whitespace-pre">
                                    <span className="sticky left-0 z-10 flex-shrink-0 min-w-[3rem] pr-4 pl-3 text-right text-muted-foreground/40 bg-zinc-100 dark:bg-zinc-800 select-none">
                                        {lineIndex + 1}
                                    </span>
                                    <span className="flex-1 pr-4">
                                        {hasHighlight ? (
                                            <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
                                        ) : (
                                            <span style={{ color: isDark ? '#abb2bf' : '#383a42' }}>{rawLine}</span>
                                        )}
                                    </span>
                                </div>
                            );
                        })}
                    </div>
                    <ScrollBar orientation="horizontal" />
                </ScrollArea>
            </div>

            {/* Output Section */}
            {(output || error) && (
                <div className="border-t border-border">
                    <div className="px-3 py-1.5 text-xs font-medium text-muted-foreground bg-muted/30 border-b border-border">Output</div>
                    <ScrollArea className="h-32" ref={outputRef}>
                        <pre className={cn('p-3 font-mono text-xs whitespace-pre-wrap', error && 'text-red-500')}>
                            {output}
                            {error && !output && error}
                            {result?.stderr && <span className="text-red-500">{result.stderr}</span>}
                        </pre>
                    </ScrollArea>
                </div>
            )}
        </div>
    );
});

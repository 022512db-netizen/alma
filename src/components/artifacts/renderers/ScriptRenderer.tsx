import { memo, useState, useCallback, useRef, useEffect, useMemo } from 'react';
import { codeToHtml } from 'shiki';
import type { Artifact } from '@/types/artifact';
import type { BunRuntimeStatus, BunExecutionResult } from '@/types/bun';
import { getDisplayLanguage } from '@/lib/artifactParser';
import { ScrollArea, ScrollBar } from '@/components/ui/scroll-area';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/hooks';
import { bunApiClient } from '@/services/bunApiClient';
import { Play, Square, Loader2, Download, AlertCircle, CheckCircle } from 'lucide-react';
import { cn } from '@/lib/utils';

interface ScriptRendererProps {
    artifact: Artifact;
}

type ExecutionState = 'idle' | 'checking' | 'running' | 'completed' | 'error';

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

    const [bunStatus, setBunStatus] = useState<BunRuntimeStatus | null>(null);
    const [executionState, setExecutionState] = useState<ExecutionState>('idle');
    const [output, setOutput] = useState<string>('');
    const [result, setResult] = useState<BunExecutionResult | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);

    const outputRef = useRef<HTMLDivElement>(null);
    const executionIdRef = useRef<string | null>(null);

    const rawLines = useMemo(() => artifact.content.split('\n'), [artifact.content]);

    // Check Bun status on mount
    useEffect(() => {
        bunApiClient.getStatus().then(setBunStatus).catch(console.error);
    }, []);

    // Run syntax highlighting
    useEffect(() => {
        if (!artifact.content) {
            setHighlightedLines([]);
            return;
        }

        codeToHtml(artifact.content, {
            lang: language,
            theme: isDark ? 'one-dark-pro' : 'one-light',
        })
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

    const handleInstallBun = useCallback(async () => {
        try {
            setExecutionState('checking');
            await bunApiClient.install();
            // Poll for installation completion
            const checkInstall = async () => {
                const status = await bunApiClient.getStatus();
                setBunStatus(status);
                if (status.installing) {
                    setTimeout(checkInstall, 1000);
                } else {
                    setExecutionState('idle');
                }
            };
            checkInstall();
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to install Bun');
            setExecutionState('error');
        }
    }, []);

    const handleRun = useCallback(async () => {
        if (!bunStatus?.installed) {
            setError('Bun is not installed. Please install Bun first.');
            return;
        }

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
    }, [bunStatus, artifact.content, language]);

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
            case 'checking':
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
                {!bunStatus?.installed && !bunStatus?.installing ? (
                    <Button size="sm" variant="outline" onClick={handleInstallBun} disabled={executionState === 'checking'}>
                        <Download className="h-4 w-4 mr-1" />
                        Install Bun
                    </Button>
                ) : executionState === 'running' ? (
                    <Button size="sm" variant="destructive" onClick={handleStop}>
                        <Square className="h-4 w-4 mr-1" />
                        Stop
                    </Button>
                ) : (
                    <Button size="sm" onClick={handleRun} disabled={!bunStatus?.installed || executionState === 'checking'}>
                        <Play className="h-4 w-4 mr-1" />
                        Run
                    </Button>
                )}

                <div className="flex items-center gap-2 ml-auto text-xs text-muted-foreground">
                    {renderStatusIcon()}
                    {bunStatus?.installing && <span>Installing Bun...</span>}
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
                                    <span className="sticky left-0 z-10 flex-shrink-0 min-w-[3rem] pr-4 pl-3 text-right text-muted-foreground/50 bg-background select-none">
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

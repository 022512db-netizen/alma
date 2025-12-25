import { memo, useState, useCallback, useRef, useEffect } from 'react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import type { Artifact } from '@/types/artifact';
import type { BunRuntimeStatus, BunExecutionResult } from '@/types/bun';
import { getDisplayLanguage } from '@/lib/artifactParser';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Button } from '@/components/ui/button';
import { useTheme } from '@/hooks';
import { bunApiClient } from '@/services/bunApiClient';
import { Play, Square, Loader2, Download, AlertCircle, CheckCircle } from 'lucide-react';
import { cn } from '@/lib/utils';

interface ScriptRendererProps {
    artifact: Artifact;
}

type ExecutionState = 'idle' | 'checking' | 'running' | 'completed' | 'error';

export const ScriptRenderer = memo(function ScriptRenderer({ artifact }: ScriptRendererProps) {
    const language = getDisplayLanguage(artifact);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const [bunStatus, setBunStatus] = useState<BunRuntimeStatus | null>(null);
    const [executionState, setExecutionState] = useState<ExecutionState>('idle');
    const [output, setOutput] = useState<string>('');
    const [result, setResult] = useState<BunExecutionResult | null>(null);
    const [error, setError] = useState<string | null>(null);

    const outputRef = useRef<HTMLDivElement>(null);
    const executionIdRef = useRef<string | null>(null);

    // Check Bun status on mount
    useEffect(() => {
        bunApiClient.getStatus().then(setBunStatus).catch(console.error);
    }, []);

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

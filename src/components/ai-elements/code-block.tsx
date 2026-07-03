'use client';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { writeTextToClipboard } from '@/lib/clipboard';
import { highlightCode } from '@/lib/shikiHighlighter';
import { CheckIcon, CopyIcon } from 'lucide-react';
import type { ComponentProps, HTMLAttributes, ReactNode } from 'react';
import { createContext, useContext, useState, useEffect, useMemo } from 'react';
import { useTheme } from '@/hooks';

type CodeBlockContextType = {
    code: string;
};

const CodeBlockContext = createContext<CodeBlockContextType>({
    code: '',
});

export type CodeBlockProps = HTMLAttributes<HTMLDivElement> & {
    code: string;
    language: string;
    showLineNumbers?: boolean;
    children?: ReactNode;
};

export const CodeBlock = ({ code, language, showLineNumbers = false, className, children, ...props }: CodeBlockProps) => {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [highlightedHtml, setHighlightedHtml] = useState<string>('');

    const lines = useMemo(() => code.split('\n'), [code]);

    useEffect(() => {
        // Queue handles idle scheduling to prevent UI blocking
        highlightCode(code, language, isDark)
            .then(html => {
                setHighlightedHtml(html);
            })
            .catch(() => {
                setHighlightedHtml('');
            });
    }, [code, language, isDark]);

    // Parse the highlighted HTML to extract line content
    const highlightedLines = useMemo(() => {
        if (!highlightedHtml) return [];

        const codeMatch = highlightedHtml.match(/<code[^>]*>([\s\S]*?)<\/code>/);
        if (!codeMatch) return [];

        const codeContent = codeMatch[1];
        const lineStartRegex = /<span class="line"[^>]*>/g;
        let match;
        const starts: number[] = [];

        while ((match = lineStartRegex.exec(codeContent)) !== null) {
            starts.push(match.index);
        }

        const result: string[] = [];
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
            result.push(line);
        }

        return result;
    }, [highlightedHtml]);

    return (
        <CodeBlockContext.Provider value={{ code }}>
            <div className={cn('relative w-full overflow-hidden rounded-md border bg-background text-foreground', className)} {...props}>
                <div className="overflow-auto">
                    <div className="p-4 w-max min-w-full">
                        {lines.map((rawLine, lineIndex) => {
                            const hasHighlight = lineIndex < highlightedLines.length;

                            return (
                                <div key={lineIndex} className="flex font-mono text-sm leading-[1.5] whitespace-pre">
                                    {showLineNumbers && (
                                        <span className="sticky left-0 z-10 flex-shrink-0 min-w-[2.5rem] pr-4 text-right text-muted-foreground select-none bg-background">
                                            {lineIndex + 1}
                                        </span>
                                    )}
                                    <span className="flex-1">
                                        {hasHighlight ? (
                                            <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
                                        ) : (
                                            <span>{rawLine}</span>
                                        )}
                                    </span>
                                </div>
                            );
                        })}
                    </div>
                </div>
                {/* Floating actions (copy): anchored to the OUTER, non-scrolling wrapper so
                    they stay pinned at the visible right edge instead of scrolling away with
                    horizontally-overflowing code. The translucent backdrop keeps overlapped
                    code readable underneath. */}
                {children && <div className="absolute top-2 right-2 flex items-center gap-2 rounded-md bg-background/80 backdrop-blur-[2px]">{children}</div>}
            </div>
        </CodeBlockContext.Provider>
    );
};

export type CodeBlockCopyButtonProps = ComponentProps<typeof Button> & {
    onCopy?: () => void;
    onError?: (error: Error) => void;
    timeout?: number;
};

export const CodeBlockCopyButton = ({ onCopy, onError, timeout = 2000, children, className, ...props }: CodeBlockCopyButtonProps) => {
    const [isCopied, setIsCopied] = useState(false);
    const { code } = useContext(CodeBlockContext);

    const copyToClipboard = async () => {
        if (typeof window === 'undefined') {
            onError?.(new Error('Clipboard API not available'));
            return;
        }

        try {
            await writeTextToClipboard(code);
            setIsCopied(true);
            onCopy?.();
            setTimeout(() => setIsCopied(false), timeout);
        } catch (error) {
            onError?.(error as Error);
        }
    };

    const Icon = isCopied ? CheckIcon : CopyIcon;

    return (
        <Button className={cn('shrink-0', className)} onClick={copyToClipboard} size="icon" variant="ghost" {...props}>
            {children ?? <Icon size={14} />}
        </Button>
    );
};

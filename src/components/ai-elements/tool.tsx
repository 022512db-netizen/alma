'use client';

import { Badge } from '@/components/ui/badge';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, CircleIcon, ClockIcon, WrenchIcon, XCircleIcon, ShieldAlert } from 'lucide-react';
import { CodeBlock } from '@/components/ai-elements/code-block';
import { useEffect, useMemo, useState } from 'react';
import type { ComponentProps } from 'react';

const isPlainObject = (value: unknown): value is Record<string, unknown> => Object.prototype.toString.call(value) === '[object Object]';

const formatPrimitive = (value: unknown): string => {
    if (typeof value === 'string') {
        return `"${value}"`;
    }

    if (typeof value === 'number' || typeof value === 'boolean' || typeof value === 'bigint') {
        return String(value);
    }

    if (value === null) {
        return 'null';
    }

    if (value === undefined) {
        return 'undefined';
    }

    if (value instanceof Date) {
        return value.toISOString();
    }

    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
};

const formatArguments = (input: unknown): string => {
    if (input === null || input === undefined) {
        return '()';
    }

    if (Array.isArray(input)) {
        if (input.length === 0) {
            return '()';
        }
        const entries = input.map((value, index) => `${index}=${formatPrimitive(value)}`);
        return `(${entries.join(', ')})`;
    }

    if (isPlainObject(input)) {
        const entries = Object.entries(input);
        if (entries.length === 0) {
            return '()';
        }
        return `(${entries.map(([key, value]) => `${key}=${formatPrimitive(value)}`).join(', ')})`;
    }

    return `(${formatPrimitive(input)})`;
};

export type ToolProps = ComponentProps<typeof Collapsible>;

export const Tool = ({ className, ...props }: ToolProps) => (
    <Collapsible className={cn('not-prose my-3 w-full max-w-xl rounded-md border', className)} {...props} />
);

// Extended state type that includes permission-requested and permission-denied
export type ToolState = ToolUIPart['state'] | 'permission-requested' | 'permission-denied';

export type ToolHeaderProps = {
    type: string;
    state: ToolState;
    className?: string;
    durationLabel?: string;
};

const LoadingDots = () => (
    <span className="inline-flex items-center gap-0.5 ml-0.5">
        <span className="size-1 rounded-full bg-current animate-bounce [animation-delay:-0.3s]" />
        <span className="size-1 rounded-full bg-current animate-bounce [animation-delay:-0.15s]" />
        <span className="size-1 rounded-full bg-current animate-bounce" />
    </span>
);

const getStatusBadge = (status: ToolState) => {
    const labels: Record<ToolState, string> = {
        'input-streaming': 'Pending',
        'input-available': 'Running',
        'output-available': 'Completed',
        'output-error': 'Error',
        'permission-requested': 'Requesting Permission',
        'permission-denied': 'Rejected',
    };

    const icons: Record<ToolState, React.ReactNode> = {
        'input-streaming': <CircleIcon className="size-4" />,
        'input-available': <ClockIcon className="size-4 animate-pulse" />,
        'output-available': <CheckCircleIcon className="size-4 text-green-600" />,
        'output-error': <XCircleIcon className="size-4 text-red-600" />,
        'permission-requested': <ShieldAlert className="size-4" />,
        'permission-denied': <XCircleIcon className="size-4" />,
    };

    const badgeClassNames: Partial<Record<ToolState, string>> = {
        'permission-requested': 'bg-amber-500/10 text-amber-600/80 dark:bg-amber-500/10 dark:text-amber-400/80 border-0',
        'permission-denied': 'bg-red-500/10 text-red-600/80 dark:bg-red-500/10 dark:text-red-400/80 border-0',
    };

    return (
        <Badge className={cn('rounded-full text-xs flex items-center gap-1', badgeClassNames[status])} variant="secondary">
            {icons[status]}
            {labels[status]}
            {status === 'permission-requested' && <LoadingDots />}
        </Badge>
    );
};

export const ToolHeader = ({ className, type, state, durationLabel, ...props }: ToolHeaderProps) => (
    <CollapsibleTrigger className={cn('flex w-full items-center justify-between gap-4 p-3', className)} {...props}>
        <div className="flex items-center gap-3">
            <div className="flex items-center gap-2">
                <WrenchIcon className="size-4 text-muted-foreground" />
                <span className="font-medium text-sm">{type}</span>
                {getStatusBadge(state)}
            </div>
            {durationLabel ? (
                <div className="flex items-center gap-1 text-xs text-muted-foreground font-mono">
                    <ClockIcon className="size-3.5" />
                    <span>{durationLabel}</span>
                </div>
            ) : null}
        </div>
        <ChevronDownIcon className="size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-180" />
    </CollapsibleTrigger>
);

export type ToolContentProps = ComponentProps<typeof CollapsibleContent>;

export const ToolContent = ({ className, ...props }: ToolContentProps) => (
    <CollapsibleContent
        className={cn(
            'data-[state=closed]:fade-out-0 data-[state=closed]:slide-out-to-top-2 data-[state=open]:slide-in-from-top-2 text-popover-foreground outline-none data-[state=closed]:animate-out data-[state=open]:animate-in',
            className
        )}
        {...props}
    />
);

export type ToolInputProps = ComponentProps<'div'> & {
    input?: ToolUIPart['input'] | unknown;
};

export const ToolInput = ({ className, input, ...props }: ToolInputProps) => {
    const formatted = formatArguments(input);

    return (
        <div className={cn('space-y-2 overflow-hidden p-4', className)} {...props}>
            <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Arguments</h4>
            <div className="rounded-md border border-dashed border-border/60 bg-muted/40 p-4 text-sm">
                <code className="block whitespace-pre-wrap font-mono text-sm text-foreground">{formatted}</code>
            </div>
        </div>
    );
};

export type ToolOutputProps = ComponentProps<'div'> & {
    output?: unknown;
    errorText?: ToolUIPart['errorText'];
};

const LARGE_OUTPUT_CHAR_THRESHOLD = 12_000;
const LARGE_OUTPUT_PREVIEW_LENGTH = 3_000;

const formatBytes = (size: number) => {
    if (!Number.isFinite(size)) return '0 B';
    if (size < 1024) return `${size} B`;
    const kb = size / 1024;
    if (kb < 1024) return `${kb.toFixed(kb >= 100 ? 0 : 1)} KB`;
    const mb = kb / 1024;
    return `${mb.toFixed(mb >= 100 ? 0 : 1)} MB`;
};

export const ToolOutput = ({ className, output, errorText, ...props }: ToolOutputProps) => {
    const hasOutput = output !== undefined && output !== null;

    const formattedOutput = useMemo(() => {
        if (!hasOutput) return '';
        if (typeof output === 'string') {
            return output;
        }
        try {
            return JSON.stringify(output, null, 2);
        } catch {
            return String(output);
        }
    }, [hasOutput, output]);

    const isLargeOutput = formattedOutput.length > LARGE_OUTPUT_CHAR_THRESHOLD;
    const [showFullOutput, setShowFullOutput] = useState(false);
    useEffect(() => {
        setShowFullOutput(false);
    }, [formattedOutput]);
    const outputSizeBytes = useMemo(() => {
        try {
            return new Blob([formattedOutput]).size;
        } catch {
            return formattedOutput.length;
        }
    }, [formattedOutput]);
    const previewText = isLargeOutput ? formattedOutput.slice(0, LARGE_OUTPUT_PREVIEW_LENGTH) : formattedOutput;
    const displayText = !isLargeOutput || showFullOutput ? formattedOutput : previewText;
    const isTruncated = isLargeOutput && !showFullOutput && formattedOutput.length > previewText.length;

    if (!(hasOutput || errorText)) {
        return null;
    }

    return (
        <div className={cn('space-y-2 p-4', className)} {...props}>
            <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{errorText ? 'Error' : 'Result'}</h4>
            <div
                className={cn(
                    'rounded-md border px-4 py-3 text-sm [&_table]:w-full',
                    errorText ? 'border-destructive/40 bg-destructive/10 text-destructive' : 'border-muted bg-muted/40 text-foreground'
                )}
            >
                {errorText ? (
                    <p>{errorText}</p>
                ) : isLargeOutput ? (
                    <div className="space-y-2">
                        <div
                            className={cn(
                                'relative rounded border border-border/60 bg-background/60 p-3',
                                showFullOutput ? 'max-h-[60vh] overflow-auto' : 'max-h-64 overflow-hidden'
                            )}
                        >
                            <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed">{displayText}</pre>
                            {isTruncated && (
                                <div className="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-background to-transparent" />
                            )}
                        </div>
                        <div className="flex items-center justify-between text-xs text-muted-foreground">
                            <span>{formatBytes(outputSizeBytes)} total</span>
                            <button className="font-medium text-primary hover:underline" type="button" onClick={() => setShowFullOutput(prev => !prev)}>
                                {showFullOutput ? 'Collapse full output' : 'Show full output'}
                            </button>
                        </div>
                    </div>
                ) : (
                    <CodeBlock code={formattedOutput} language="json" className="border-none bg-transparent p-0" />
                )}
            </div>
        </div>
    );
};

'use client';

import { cn } from '@/lib/utils';
import { diffLines as computeDiffLines, type Change } from 'diff';
import { useMemo } from 'react';
import type { ComponentProps, CSSProperties } from 'react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';

export type EditToolDiffProps = ComponentProps<'div'> & {
    oldString: string;
    newString: string;
    filePath?: string;
    startLine?: number;
};

// Map file extensions to Prism language identifiers
const getLanguageFromPath = (filePath: string): string => {
    const ext = filePath.split('.').pop()?.toLowerCase();
    const languageMap: Record<string, string> = {
        js: 'javascript',
        jsx: 'jsx',
        ts: 'typescript',
        tsx: 'tsx',
        py: 'python',
        rb: 'ruby',
        go: 'go',
        rs: 'rust',
        java: 'java',
        kt: 'kotlin',
        swift: 'swift',
        c: 'c',
        cpp: 'cpp',
        h: 'c',
        hpp: 'cpp',
        cs: 'csharp',
        php: 'php',
        html: 'html',
        css: 'css',
        scss: 'scss',
        sass: 'sass',
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        xml: 'xml',
        md: 'markdown',
        sql: 'sql',
        sh: 'bash',
        bash: 'bash',
        zsh: 'bash',
        ps1: 'powershell',
        dockerfile: 'docker',
        toml: 'toml',
        ini: 'ini',
        vim: 'vim',
        lua: 'lua',
        r: 'r',
        scala: 'scala',
        clj: 'clojure',
        ex: 'elixir',
        exs: 'elixir',
        erl: 'erlang',
        hs: 'haskell',
        ml: 'ocaml',
        fs: 'fsharp',
        graphql: 'graphql',
        gql: 'graphql',
        vue: 'vue',
        svelte: 'svelte',
    };
    return languageMap[ext || ''] || 'text';
};

type DiffLineType = 'added' | 'removed' | 'unchanged';

interface DiffLine {
    content: string;
    type: DiffLineType;
    prefix: string;
    lineNumber: number; // The line number to display
}

export const EditToolDiff = ({ className, oldString, newString, filePath, startLine = 1, ...props }: EditToolDiffProps) => {
    const language = useMemo(() => (filePath ? getLanguageFromPath(filePath) : 'text'), [filePath]);

    const { lines, code } = useMemo(() => {
        const diffResult = computeDiffLines(oldString, newString);
        const resultLines: DiffLine[] = [];

        // Track line numbers for old and new files
        let oldLineNum = startLine;
        let newLineNum = startLine;

        diffResult.forEach((change: Change) => {
            const changeLines = change.value.split('\n');
            // Remove the last empty line if the value ends with \n
            if (changeLines[changeLines.length - 1] === '') {
                changeLines.pop();
            }

            changeLines.forEach(line => {
                if (change.added) {
                    // Added lines show the new file line number
                    resultLines.push({ content: line, type: 'added', prefix: '+', lineNumber: newLineNum });
                    newLineNum++;
                } else if (change.removed) {
                    // Removed lines show the old file line number
                    resultLines.push({ content: line, type: 'removed', prefix: '-', lineNumber: oldLineNum });
                    oldLineNum++;
                } else {
                    // Unchanged lines - both line numbers advance
                    resultLines.push({ content: line, type: 'unchanged', prefix: ' ', lineNumber: oldLineNum });
                    oldLineNum++;
                    newLineNum++;
                }
            });
        });

        // Build the code string for syntax highlighting (without prefixes)
        const codeStr = resultLines.map(l => l.content).join('\n');

        return { lines: resultLines, code: codeStr };
    }, [oldString, newString, startLine]);

    const getLineProps = (lineNumber: number): { style: CSSProperties } => {
        const line = lines[lineNumber - 1];
        if (!line) return { style: {} };

        const baseStyle: CSSProperties = {
            display: 'block',
            width: '100%',
        };

        if (line.type === 'added') {
            return {
                style: {
                    ...baseStyle,
                    backgroundColor: 'rgba(34, 197, 94, 0.15)',
                },
            };
        }
        if (line.type === 'removed') {
            return {
                style: {
                    ...baseStyle,
                    backgroundColor: 'rgba(239, 68, 68, 0.15)',
                },
            };
        }
        return { style: baseStyle };
    };

    const lineNumberRenderer = ({ lineNumber }: { lineNumber: number }) => {
        const line = lines[lineNumber - 1];
        if (!line) return <span>&nbsp;</span>;

        const colorClass =
            line.type === 'added' ? 'text-green-600 dark:text-green-400' : line.type === 'removed' ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground';

        return (
            <span className={colorClass}>
                {line.lineNumber}
                <span className="ml-1">{line.prefix}</span>
            </span>
        );
    };

    const customStyle: CSSProperties = {
        margin: 0,
        padding: '0.75rem',
        fontSize: '0.75rem',
        lineHeight: '1.5',
        background: 'transparent',
    };

    return (
        <div className={cn('rounded-md border border-border/60 bg-muted/40 overflow-hidden', className)} {...props}>
            {filePath && <div className="px-3 py-1.5 bg-muted/60 border-b border-border/60 text-xs text-muted-foreground font-mono truncate">{filePath}</div>}
            <div className="overflow-x-auto">
                {/* Light mode */}
                <SyntaxHighlighter
                    className="dark:hidden"
                    language={language}
                    style={oneLight}
                    customStyle={customStyle}
                    wrapLines
                    lineProps={lineNumber => getLineProps(lineNumber)}
                    renderer={({ rows, stylesheet, useInlineStyles }) => (
                        <>
                            {rows.map((row, i) => {
                                const lineStyle = getLineProps(i + 1).style;
                                return (
                                    <div key={i} style={lineStyle} className="flex">
                                        <span className="select-none min-w-[3.5rem] flex-shrink-0 text-right pr-2">
                                            {lineNumberRenderer({ lineNumber: i + 1 })}
                                        </span>
                                        <span className="flex-1">
                                            {row.children?.map((token, j) => {
                                                if (token.type === 'text') {
                                                    return token.value;
                                                }
                                                const tokenStyle = useInlineStyles
                                                    ? token.properties?.className
                                                          ?.map((c: string) => stylesheet[c])
                                                          .reduce((acc: CSSProperties, s: CSSProperties) => ({ ...acc, ...s }), {})
                                                    : {};
                                                return (
                                                    <span key={j} style={tokenStyle}>
                                                        {token.children?.map(child => String(child.value ?? '')).join('') || ''}
                                                    </span>
                                                );
                                            })}
                                        </span>
                                    </div>
                                );
                            })}
                        </>
                    )}
                >
                    {code}
                </SyntaxHighlighter>
                {/* Dark mode */}
                <SyntaxHighlighter
                    className="hidden dark:block"
                    language={language}
                    style={oneDark}
                    customStyle={customStyle}
                    wrapLines
                    lineProps={lineNumber => getLineProps(lineNumber)}
                    renderer={({ rows, stylesheet, useInlineStyles }) => (
                        <>
                            {rows.map((row, i) => {
                                const lineStyle = getLineProps(i + 1).style;
                                return (
                                    <div key={i} style={lineStyle} className="flex">
                                        <span className="select-none min-w-[3.5rem] flex-shrink-0 text-right pr-2">
                                            {lineNumberRenderer({ lineNumber: i + 1 })}
                                        </span>
                                        <span className="flex-1">
                                            {row.children?.map((token, j) => {
                                                if (token.type === 'text') {
                                                    return token.value;
                                                }
                                                const tokenStyle = useInlineStyles
                                                    ? token.properties?.className
                                                          ?.map((c: string) => stylesheet[c])
                                                          .reduce((acc: CSSProperties, s: CSSProperties) => ({ ...acc, ...s }), {})
                                                    : {};
                                                return (
                                                    <span key={j} style={tokenStyle}>
                                                        {token.children?.map(child => String(child.value ?? '')).join('') || ''}
                                                    </span>
                                                );
                                            })}
                                        </span>
                                    </div>
                                );
                            })}
                        </>
                    )}
                >
                    {code}
                </SyntaxHighlighter>
            </div>
        </div>
    );
};

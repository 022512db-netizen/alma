'use client';

import { cn } from '@/lib/utils';
import { useTheme } from '@/hooks/useTheme';
import { MultiFileDiff } from '@pierre/diffs/react';
import type { FileContents } from '@pierre/diffs/react';
import type { FileDiffOptions } from '@pierre/diffs';
import { useMemo } from 'react';
import type { ComponentProps } from 'react';

export type EditToolDiffProps = ComponentProps<'div'> & {
    oldString: string;
    newString: string;
    filePath?: string;
    startLine?: number;
    maxVisibleLines?: number;
};

// Map file extensions to language identifiers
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

const LINE_HEIGHT = 18;
const DEFAULT_MAX_VISIBLE_LINES = 20;

export const EditToolDiff = ({ className, oldString, newString, filePath, maxVisibleLines = DEFAULT_MAX_VISIBLE_LINES, ...props }: EditToolDiffProps) => {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const language = useMemo(() => (filePath ? getLanguageFromPath(filePath) : 'text'), [filePath]);

    const oldFile: FileContents = useMemo(
        () => ({
            name: filePath || 'file',
            contents: oldString,
            lang: language as FileContents['lang'],
        }),
        [filePath, oldString, language]
    );

    const newFile: FileContents = useMemo(
        () => ({
            name: filePath || 'file',
            contents: newString,
            lang: language as FileContents['lang'],
        }),
        [filePath, newString, language]
    );

    // Custom CSS to make colors more subtle and header sticky
    const customCSS = `
        /* Make file header sticky */
        [data-diffs-header] {
            position: sticky;
            top: 0;
            z-index: 10;
        }
        /* Hide the change icon */
        [data-change-icon] {
            display: none;
        }
        /* Style the separator/expand bar */
        [data-separator] {
            background-color: transparent !important;
            min-height: 28px !important;
        }
        [data-separator-wrapper] {
            background-color: transparent !important;
            opacity: 0.5;
            font-size: 11px;
        }
        [data-separator-content] {
            background-color: transparent !important;
            height: 28px !important;
        }
        [data-expand-button] {
            background-color: transparent !important;
            width: 24px !important;
            height: 24px !important;
            opacity: 0.4;
        }
        [data-expand-button]:hover {
            opacity: 0.8;
        }
        /* Override color variables for more subtle colors */
        :host {
            /* Muted text colors for +/- indicators */
            --diffs-addition-color-override: rgba(74, 222, 128, 0.7);
            --diffs-deletion-color-override: rgba(248, 113, 113, 0.7);
            /* Muted line number colors */
            --diffs-fg-number-addition-override: rgba(74, 222, 128, 0.6);
            --diffs-fg-number-deletion-override: rgba(248, 113, 113, 0.6);
            /* Subtle background colors */
            --diffs-bg-addition-override: rgba(34, 197, 94, 0.08);
            --diffs-bg-addition-number-override: rgba(34, 197, 94, 0.12);
            --diffs-bg-addition-hover-override: rgba(34, 197, 94, 0.15);
            --diffs-bg-addition-emphasis-override: rgba(34, 197, 94, 0.2);
            --diffs-bg-deletion-override: rgba(239, 68, 68, 0.08);
            --diffs-bg-deletion-number-override: rgba(239, 68, 68, 0.12);
            --diffs-bg-deletion-hover-override: rgba(239, 68, 68, 0.15);
            --diffs-bg-deletion-emphasis-override: rgba(239, 68, 68, 0.2);
        }
    `;

    const diffOptions: FileDiffOptions<undefined> = useMemo(
        () => ({
            theme: {
                dark: 'github-dark',
                light: 'github-light',
            },
            themeType: isDark ? 'dark' : 'light',
            diffStyle: 'unified',
            diffIndicators: 'classic',
            disableFileHeader: !filePath,
            overflow: 'scroll',
            lineDiffType: 'word',
            unsafeCSS: customCSS,
        }),
        [isDark, filePath, customCSS]
    );

    const maxHeight = maxVisibleLines * LINE_HEIGHT;

    return (
        <div className={cn('rounded-md border border-border/60 bg-muted/40 overflow-hidden', className)} {...props}>
            <div className="overflow-auto font-mono text-xs leading-[18px] [&_pre]:!m-0 [&_pre]:!rounded-none" style={{ maxHeight: `${maxHeight}px` }}>
                <MultiFileDiff oldFile={oldFile} newFile={newFile} options={diffOptions} />
            </div>
        </div>
    );
};

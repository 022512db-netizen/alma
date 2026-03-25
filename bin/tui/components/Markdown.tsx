/**
 * Terminal Markdown Renderer - Beautiful ANSI rendering of markdown
 */
import React from 'react';
import { Text } from 'ink';
import chalk from 'chalk';
import { highlight } from 'cli-highlight';
import stringWidth from 'string-width';
import type { Theme } from '../themes/index.js';
import { renderMermaidAscii } from './mermaid-ascii.js';

interface MarkdownProps {
    text: string;
    theme: Theme;
    width?: number;
}

// Box drawing characters for code blocks
const BOX = {
    topLeft: '┌',
    topRight: '┐',
    bottomLeft: '└',
    bottomRight: '┘',
    horizontal: '─',
    vertical: '│',
};

function renderCodeBlock(code: string, lang: string, theme: Theme, width: number): string {
    const innerWidth = Math.max(width - 4, 20);
    let highlighted: string;
    try {
        highlighted = highlight(code, { language: lang || 'text', ignoreIllegals: true });
    } catch {
        highlighted = code;
    }

    const lines = highlighted.split('\n');
    // Remove trailing empty lines
    while (lines.length > 0 && lines[lines.length - 1].trim() === '') lines.pop();

    const langLabel = lang ? ` ${lang} ` : '';
    const topBorder =
        theme.codeBorder(BOX.topLeft) +
        theme.codeLang(langLabel) +
        theme.codeBorder(BOX.horizontal.repeat(Math.max(0, innerWidth - langLabel.length))) +
        theme.codeBorder(BOX.topRight);

    const bottomBorder = theme.codeBorder(BOX.bottomLeft) + theme.codeBorder(BOX.horizontal.repeat(innerWidth)) + theme.codeBorder(BOX.bottomRight);

    const codeLines = lines.map(line => {
        // Pad the line - note: we can't easily measure ANSI width, so just pad
        return theme.codeBorder(BOX.vertical) + ' ' + line + theme.codeBorder('');
    });

    return [topBorder, ...codeLines, bottomBorder].join('\n');
}

function renderInlineMarkdown(text: string, theme: Theme): string {
    // Normalize fullwidth backticks ｀ → `
    let result = text.replace(/\uFF40/g, '`');

    // Bold
    result = result.replace(/\*\*(.+?)\*\*/g, (_, t) => chalk.bold(t));
    result = result.replace(/__(.+?)__/g, (_, t) => chalk.bold(t));

    // Italic
    result = result.replace(/(?<!\*)\*(?!\*)(.+?)(?<!\*)\*(?!\*)/g, (_, t) => chalk.italic(t));
    result = result.replace(/(?<!_)_(?!_)(.+?)(?<!_)_(?!_)/g, (_, t) => chalk.italic(t));

    // Strikethrough
    result = result.replace(/~~(.+?)~~/g, (_, t) => chalk.strikethrough(t));

    // Inline code
    result = result.replace(/`([^`]+)`/g, (_, t) => theme.inlineCode(` ${t} `));

    // Links
    result = result.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, label, url) => theme.info(chalk.underline(label)) + theme.dim(` (${url})`));

    return result;
}

// ── CJK-aware string width ──────────────────────────────────────

/** Visible display width — delegates to string-width for accurate
 *  CJK, emoji and fullwidth character handling. */
function displayWidth(s: string): number {
    return stringWidth(s);
}

function padCell(s: string, targetWidth: number): string {
    const diff = targetWidth - displayWidth(s);
    return diff > 0 ? s + ' '.repeat(diff) : s;
}

// ── Markdown Table Renderer ─────────────────────────────────────

function renderTable(tableLines: string[], theme: Theme): string {
    // Parse cells from each line: | cell1 | cell2 | → ['cell1', 'cell2']
    const parseLine = (line: string): string[] =>
        line
            .slice(1, -1)
            .split('|')
            .map(c => c.trim());

    // Detect separator row (|---|---|)
    const isSeparator = (line: string): boolean => /^\|[\s\-:|]+\|$/.test(line);

    // Parse rows, skip separator
    const rows: string[][] = [];
    let headerIndex = -1;
    for (let j = 0; j < tableLines.length; j++) {
        if (isSeparator(tableLines[j])) {
            if (j > 0) headerIndex = j - 1;
            continue;
        }
        rows.push(parseLine(tableLines[j]));
    }

    if (rows.length === 0) return tableLines.join('\n');

    // Normalise column count
    const colCount = Math.max(...rows.map(r => r.length));
    for (const row of rows) {
        while (row.length < colCount) row.push('');
    }

    // Calculate column widths (CJK-aware)
    const colWidths = Array(colCount).fill(0);
    for (const row of rows) {
        for (let c = 0; c < colCount; c++) {
            colWidths[c] = Math.max(colWidths[c], displayWidth(row[c]), 2);
        }
    }

    const b = theme.border;
    const accentText = chalk.hex(theme.lavender);

    // ── Borders ──
    const topBorder = b('┌') + colWidths.map(w => b('─'.repeat(w + 2))).join(b('┬')) + b('┐');
    const midBorder = b('├') + colWidths.map(w => b('─'.repeat(w + 2))).join(b('┼')) + b('┤');
    const botBorder = b('└') + colWidths.map(w => b('─'.repeat(w + 2))).join(b('┴')) + b('┘');

    // ── Rows ──
    const result: string[] = [topBorder];

    // If we have a header (row index 0 when headerIndex was detected)
    const headerRow = headerIndex >= 0 ? 0 : -1;

    for (let r = 0; r < rows.length; r++) {
        const cells = rows[r].map((cell, c) => {
            const padded = padCell(cell, colWidths[c]);
            return r === headerRow ? accentText(padded) : chalk.hex(theme.text)(padded);
        });
        result.push(b('│') + cells.map(c => ` ${c} `).join(b('│')) + b('│'));

        // Add separator after header
        if (r === headerRow) {
            result.push(midBorder);
        }
    }

    result.push(botBorder);
    return result.join('\n');
}

// eslint-disable-next-line react-refresh/only-export-components
export function renderMarkdown(text: string, theme: Theme, width: number = 80): string {
    const lines: string[] = [];
    const rawLines = text.split('\n');
    let i = 0;
    let inCodeBlock = false;
    let codeBlockLang = '';
    let codeBlockContent: string[] = [];

    while (i < rawLines.length) {
        const line = rawLines[i];

        // Code block start/end (normalize fullwidth backticks ｀ → `)
        const normalizedLine = line.replace(/\uFF40/g, '`');
        if (normalizedLine.trimStart().startsWith('```')) {
            if (!inCodeBlock) {
                inCodeBlock = true;
                codeBlockLang = normalizedLine.trimStart().slice(3).trim();
                codeBlockContent = [];
                i++;
                continue;
            } else {
                // End code block
                inCodeBlock = false;
                const codeText = codeBlockContent.join('\n');
                if (codeBlockLang === 'mermaid') {
                    const ascii = renderMermaidAscii(codeText, theme, width);
                    lines.push(ascii ?? renderCodeBlock(codeText, codeBlockLang, theme, width));
                } else {
                    lines.push(renderCodeBlock(codeText, codeBlockLang, theme, width));
                }
                i++;
                continue;
            }
        }

        if (inCodeBlock) {
            codeBlockContent.push(line);
            i++;
            continue;
        }

        // Empty line
        if (line.trim() === '') {
            lines.push('');
            i++;
            continue;
        }

        // Headers
        const headerMatch = line.match(/^(#{1,6})\s+(.+)/);
        if (headerMatch) {
            const level = headerMatch[1].length;
            const content = headerMatch[2];
            if (level === 1) {
                lines.push(chalk.bold.underline(content));
            } else if (level === 2) {
                lines.push(chalk.bold(content));
            } else {
                lines.push(chalk.bold(theme.secondary(content)));
            }
            i++;
            continue;
        }

        // Horizontal rule
        if (/^(-{3,}|_{3,}|\*{3,})$/.test(line.trim())) {
            lines.push(theme.border('─'.repeat(Math.min(width - 2, 60))));
            i++;
            continue;
        }

        // Table: collect consecutive |..| lines and render as box-drawn table
        if (line.trimStart().startsWith('|') && line.trimEnd().endsWith('|')) {
            const tableLines: string[] = [];
            while (i < rawLines.length) {
                const tl = rawLines[i].trim();
                if (tl.startsWith('|') && tl.endsWith('|')) {
                    tableLines.push(tl);
                    i++;
                } else {
                    break;
                }
            }
            lines.push(renderTable(tableLines, theme));
            continue;
        }

        // Blockquote
        if (line.trimStart().startsWith('>')) {
            const content = line.replace(/^\s*>\s?/, '');
            lines.push(theme.border('│ ') + theme.dim(renderInlineMarkdown(content, theme)));
            i++;
            continue;
        }

        // Unordered list
        const ulMatch = line.match(/^(\s*)([-*+])\s+(.+)/);
        if (ulMatch) {
            const indent = ulMatch[1];
            const content = ulMatch[3];
            const depth = Math.floor(indent.length / 2);
            const bullet = depth === 0 ? '-' : depth === 1 ? '-' : '-';
            lines.push('  '.repeat(depth) + theme.accent(bullet) + ' ' + renderInlineMarkdown(content, theme));
            i++;
            continue;
        }

        // Ordered list
        const olMatch = line.match(/^(\s*)(\d+)\.\s+(.+)/);
        if (olMatch) {
            const indent = olMatch[1];
            const num = olMatch[2];
            const content = olMatch[3];
            const depth = Math.floor(indent.length / 2);
            lines.push('  '.repeat(depth) + theme.accent(num + '.') + ' ' + renderInlineMarkdown(content, theme));
            i++;
            continue;
        }

        // Regular text
        lines.push(renderInlineMarkdown(line, theme));
        i++;
    }

    // Handle unclosed code block
    if (inCodeBlock && codeBlockContent.length > 0) {
        const codeText = codeBlockContent.join('\n');
        if (codeBlockLang === 'mermaid') {
            const ascii = renderMermaidAscii(codeText, theme, width);
            lines.push(ascii ?? renderCodeBlock(codeText, codeBlockLang, theme, width));
        } else {
            lines.push(renderCodeBlock(codeText, codeBlockLang, theme, width));
        }
    }

    return lines.join('\n');
}

export const Markdown: React.FC<MarkdownProps> = ({ text, theme, width = 80 }) => {
    const rendered = renderMarkdown(text, theme, width);
    return <Text>{rendered}</Text>;
};

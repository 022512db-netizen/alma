import { describe, test, expect } from 'vitest';
import { assembleDocument, assembleShellDocument } from '../assemble-document';

describe('assembleDocument (non-streaming fallback)', () => {
    test('wraps html content in a full document', () => {
        const result = assembleDocument('<p>Hello</p>', false);
        expect(result).toContain('<!DOCTYPE html>');
        expect(result).toContain('<div id="content">');
        expect(result).toContain('<p>Hello</p>');
    });

    test('sets light theme attributes when isDark=false', () => {
        const result = assembleDocument('<p>test</p>', false);
        expect(result).toMatch(/<html\s+data-theme="light"/);
    });

    test('sets dark theme attributes when isDark=true', () => {
        const result = assembleDocument('<p>test</p>', true);
        expect(result).toContain('data-theme="dark"');
        expect(result).toContain('class="dark"');
    });

    test('includes auto-resize observer', () => {
        const result = assembleDocument('<p>test</p>', false);
        expect(result).toContain('ResizeObserver');
        expect(result).toContain('widget-resize');
    });

    test('includes Alma shadcn/ui CSS variables', () => {
        const result = assembleDocument('<p>test</p>', false);
        expect(result).toContain('--background');
        expect(result).toContain('--foreground');
        expect(result).toContain('--primary');
        expect(result).toContain('--muted');
        expect(result).toContain('--border');
        expect(result).toContain('--card');
        expect(result).toContain('--radius');
    });

    test('includes Alma dark mode colors', () => {
        const result = assembleDocument('<p>test</p>', false);
        expect(result).toContain('#282c34'); // dark --background
        expect(result).toContain('#61afef'); // dark --primary
    });

    test('includes pre-styled form elements', () => {
        const result = assembleDocument('<p>test</p>', false);
        expect(result).toContain('button {');
        expect(result).toContain('input[type="text"]');
        expect(result).toContain('.card {');
        expect(result).toContain('.badge');
    });
});

describe('assembleShellDocument (streaming mode)', () => {
    test('creates document with empty #content div', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('<div id="content"></div>');
    });

    test('includes morphdom CDN script', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('morphdom@2.7.4');
    });

    test('includes _setContent function for morphdom updates', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('window._setContent');
        expect(result).toContain('morphdom(root, target');
    });

    test('includes _runScripts function', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('window._runScripts');
    });

    test('includes morphdom ready gate', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('window._morphReady = false');
        expect(result).toContain('window._morphReady=true');
    });

    test('includes postMessage listener for content updates', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain("d.type === 'set-content'");
        expect(result).toContain("d.type === 'run-scripts'");
    });

    test('includes Alma theme variables', () => {
        const result = assembleShellDocument(false);
        expect(result).toContain('--primary: #7299a0'); // light
        expect(result).toContain('--primary: #61afef'); // dark
        expect(result).toContain('--background: #ffffff');
    });

    test('uses same CSS variables as full document', () => {
        const shell = assembleShellDocument(false);
        const full = assembleDocument('<p>test</p>', false);
        // Both should have the same theme variables
        expect(shell).toContain('--foreground');
        expect(full).toContain('--foreground');
        expect(shell).toContain('--muted-foreground');
        expect(full).toContain('--muted-foreground');
    });
});

describe('streaming vs non-streaming', () => {
    test('shell has morphdom CDN, full does not', () => {
        expect(assembleShellDocument(false)).toContain('morphdom@');
        expect(assembleDocument('<p>test</p>', false)).not.toContain('morphdom@');
    });

    test('both report height via postMessage', () => {
        expect(assembleShellDocument(false)).toContain('widget-resize');
        expect(assembleDocument('<p>test</p>', false)).toContain('widget-resize');
    });

    test('shell has empty content, full has user content', () => {
        expect(assembleShellDocument(false)).toContain('<div id="content"></div>');
        expect(assembleDocument('<p>hello</p>', false)).toContain('<p>hello</p>');
    });
});

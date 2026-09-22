import { describe, expect, test } from 'vitest';
import { ensureReadableStyleText, normalizeStyleColorFunctions, normalizeSubgraphIds, renderBeautifulMermaid } from './mermaidRender';

describe('normalizeStyleColorFunctions', () => {
    test('rewrites comma color functions on classDef/style/linkStyle lines', () => {
        const src = [
            'flowchart TD',
            '    classDef done fill:rgba(20,184,166,0.15),stroke:#14b8a6',
            '    style B fill:hsl(25, 95%, 53%),stroke:rgb(1,2,3)',
            '    linkStyle 0 stroke:rgba(0, 0, 0, .4)',
            '    A["rgba(1,2,3) in a label"] --> B',
        ].join('\n');
        expect(normalizeStyleColorFunctions(src).split('\n')).toEqual([
            'flowchart TD',
            '    classDef done fill:rgba(20 184 166 / 0.15),stroke:#14b8a6',
            '    style B fill:hsl(25 95% 53%),stroke:rgb(1 2 3)',
            '    linkStyle 0 stroke:rgba(0 0 0 / .4)',
            '    A["rgba(1,2,3) in a label"] --> B',
        ]);
    });

    test('an rgba classDef fill reaches the SVG intact instead of a truncated (black) paint', () => {
        const svg = renderBeautifulMermaid('flowchart TD\n    classDef done fill:rgba(20,184,166,0.15)\n    A[Home]:::done --> B[Next]');
        expect(svg).toContain('rgba(20 184 166 / 0.15)');
        expect(svg).not.toContain('"rgba(20"');
    });
});

describe('normalizeSubgraphIds', () => {
    test('gives non-ASCII titled subgraphs distinct ids, leaves the rest alone', () => {
        const src = [
            'flowchart TB',
            '    subgraph 前端',
            '    end',
            '    subgraph 后端',
            '    end',
            '    subgraph api [API]',
            '    end',
            '    subgraph Data Layer',
            '    end',
        ].join('\n');
        expect(normalizeSubgraphIds(src).split('\n')).toEqual([
            'flowchart TB',
            '    subgraph subgraph_0[前端]',
            '    end',
            '    subgraph subgraph_1[后端]',
            '    end',
            '    subgraph api [API]',
            '    end',
            '    subgraph Data Layer',
            '    end',
        ]);
    });

    test('both Chinese subgraph titles reach the SVG', () => {
        const svg = renderBeautifulMermaid(
            'flowchart TB\n    subgraph 前端\n      UI[界面] --> WS[WebSocket]\n    end\n    subgraph 后端\n      API[API Server] --> DB[(SQLite)]\n    end\n    WS --> API'
        );
        expect(svg).toContain('前端');
        expect(svg).toContain('后端');
    });
});

describe('ensureReadableStyleText', () => {
    test('opaque fills without a text color get a contrasting one', () => {
        const src = [
            'flowchart TD',
            '    style A fill:#ccfbf1,stroke:#14b8a6',
            '    style B fill:#1e3a5f',
            '    classDef c fill:rgb(255 237 213);',
            '    style D fill:#333,color:#fff',
            '    classDef faint fill:rgba(20 184 166 / 0.15)',
            '    classDef faintHex fill:#14b8a622',
            '    style E stroke:#f00',
        ].join('\n');
        expect(ensureReadableStyleText(src).split('\n')).toEqual([
            'flowchart TD',
            '    style A fill:#ccfbf1,stroke:#14b8a6,color:#1f2328',
            '    style B fill:#1e3a5f,color:#f6f8fa',
            '    classDef c fill:rgb(255 237 213),color:#1f2328;',
            '    style D fill:#333,color:#fff',
            '    classDef faint fill:rgba(20 184 166 / 0.15)',
            '    classDef faintHex fill:#14b8a622',
            '    style E stroke:#f00',
        ]);
    });
});

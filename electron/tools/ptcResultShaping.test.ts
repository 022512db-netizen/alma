import { describe, expect, it } from 'vitest';
import { serializeForUiPreview, stripPtcInnerCallDetailForModel } from './ptcResultShaping';

describe('serializeForUiPreview', () => {
    it('passes short strings through', () => {
        expect(serializeForUiPreview('hello', 100)).toBe('hello');
    });

    it('JSON-stringifies objects', () => {
        expect(serializeForUiPreview({ a: 1, b: 'x' }, 100)).toBe('{"a":1,"b":"x"}');
    });

    it('truncates with an ellipsis when over max', () => {
        const out = serializeForUiPreview('abcdefghij', 4);
        expect(out).toBe('abcd…');
        expect(out.length).toBe(5); // 4 chars + ellipsis
    });

    it('handles circular structures without throwing', () => {
        const a: Record<string, unknown> = {};
        a.self = a;
        expect(() => serializeForUiPreview(a, 100)).not.toThrow();
    });
});

describe('stripPtcInnerCallDetailForModel (no-bloat guarantee)', () => {
    it('removes args and resultPreview from each inner call, keeps the lean summary', () => {
        const richOutput = {
            success: true,
            stdout: 'done',
            savedTokens: 4200,
            toolCalls: [
                { name: 'Read', ok: true, durationMs: 12, args: '{"file":"/a/b.ts"}', resultPreview: 'a very long file body...', resultTokens: 3000 },
                { name: 'Bash', ok: false, durationMs: 80, error: 'boom', args: '{"command":"ls"}', resultPreview: 'partial', resultTokens: 50 },
            ],
        };

        const stripped = stripPtcInnerCallDetailForModel(richOutput) as typeof richOutput;

        // Top-level fields preserved
        expect(stripped.stdout).toBe('done');
        expect(stripped.savedTokens).toBe(4200);

        // Inner calls keep only the lean fields; args/resultPreview/resultTokens are gone
        expect(stripped.toolCalls).toEqual([
            { name: 'Read', ok: true, durationMs: 12, error: undefined },
            { name: 'Bash', ok: false, durationMs: 80, error: 'boom' },
        ]);
        for (const c of stripped.toolCalls) {
            expect('args' in c).toBe(false);
            expect('resultPreview' in c).toBe(false);
            expect('resultTokens' in c).toBe(false);
        }

        // Crucially, the heavy inner-result text must not survive into the model output.
        expect(JSON.stringify(stripped)).not.toContain('a very long file body');
        expect(JSON.stringify(stripped)).not.toContain('/a/b.ts');
    });

    it('is a no-op for outputs without toolCalls', () => {
        const out = { stdout: 'x', exitCode: 0 };
        expect(stripPtcInnerCallDetailForModel(out)).toBe(out);
    });

    it('passes through non-object outputs', () => {
        expect(stripPtcInnerCallDetailForModel('plain')).toBe('plain');
        expect(stripPtcInnerCallDetailForModel(undefined)).toBe(undefined);
    });
});

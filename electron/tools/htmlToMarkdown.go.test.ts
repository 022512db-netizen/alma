import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { htmlToMarkdown } from './htmlToMarkdown';

// server-go/internal/htmlmd ports this Turndown setup; its tests check the
// port against these fixtures, and this test checks the fixtures against the
// real Turndown, so neither side can drift alone.
const dir = path.join(__dirname, '../../server-go/internal/htmlmd/testdata');

describe('htmlToMarkdown (Go fixtures)', () => {
    for (const name of ['turndown_fixtures.json', 'pages_fixtures.json']) {
        const fixtures = JSON.parse(readFileSync(path.join(dir, name), 'utf8')) as { html: string; md?: string; err?: string }[];
        it(`matches ${name} (${fixtures.length} cases)`, () => {
            for (const fx of fixtures) {
                let got: string;
                try {
                    got = htmlToMarkdown(fx.html);
                } catch (error) {
                    got = `throw: ${(error as Error).message}`;
                }
                expect(got, fx.html.slice(0, 120)).toBe(fx.err ? `throw: ${fx.err}` : fx.md);
            }
        });
    }
});

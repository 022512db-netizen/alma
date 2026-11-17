import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { AVAILABLE_MODULES, CORE, MODULE_SECTIONS, getGuidelines } from './generativeUIGuidelines';

// The Go turn answers widgetReadme itself (server-go/internal/turns/genui.go)
// from a copy of these guidelines. UPDATE_GENUI_GUIDELINES=1 rewrites it.
const file = path.join(__dirname, '../../server-go/internal/turns/genui_guidelines.json');
const cases = [[], ['chart'], ['diagram', 'art', 'mockup'], ['interactive', 'chart', 'interactive'], ['art', 'diagram', 'chart', 'mockup', 'interactive']];

describe('widgetReadme guidelines (Go copy)', () => {
    it('matches the Go copy', () => {
        const want =
            JSON.stringify(
                {
                    core: CORE,
                    order: AVAILABLE_MODULES,
                    modules: MODULE_SECTIONS,
                    cases: cases.map(modules => ({ modules, output: getGuidelines(modules) })),
                },
                null,
                1
            ) + '\n';
        if (process.env.UPDATE_GENUI_GUIDELINES === '1') writeFileSync(file, want);
        expect(readFileSync(file, 'utf8')).toBe(want);
    });
});

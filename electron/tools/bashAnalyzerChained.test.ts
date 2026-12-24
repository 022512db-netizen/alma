import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { quickLocalAnalysis } from './bash-analyzer';

// What runs without a card, what asks, and what the tool model decides, for a
// line of several commands as for one. TestBashGateCases reads the same file.
const cases: { cmd: string; want: 'run' | 'ask' | 'model' }[] = JSON.parse(
    readFileSync(path.join(__dirname, '../../server-go/internal/turns/testdata/bash_gate_cases.json'), 'utf8')
);

describe('quickLocalAnalysis', () => {
    it.each(cases)('$want: $cmd', ({ cmd, want }) => {
        const r = quickLocalAnalysis(cmd, '/work/proj');
        expect(r === null ? 'model' : r.needsPermission ? 'ask' : 'run').toBe(want);
    });
});

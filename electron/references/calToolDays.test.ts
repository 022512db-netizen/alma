import { expect, it } from 'vitest';
import { execFileSync } from 'node:child_process';
import path from 'node:path';

// The helper itself needs calendar permission; its days are plain functions.
it.runIf(process.platform === 'darwin')(
    'CalTool writes an all-day event of the 22nd as the 22nd in UTC+8',
    () => {
        const out = execFileSync('bash', [path.join(__dirname, '..', '..', 'caltool', 'test.sh')], { encoding: 'utf8' });
        expect(out.trim()).toBe('ok');
    },
    180_000
);

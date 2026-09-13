import { readFileSync } from 'node:fs';
import { parse } from 'yaml';
import { z } from 'zod';
import { expect, it } from 'vitest';

const resources = z.array(z.object({ from: z.string(), to: z.string(), filter: z.array(z.string()).optional() }));
const configuration = z
    .object({
        extraResources: resources,
        mac: z.object({ extraResources: resources }),
        win: z.object({ extraResources: resources }),
        linux: z.object({ extraResources: resources }),
    })
    .parse(parse(readFileSync(new URL('../electron-builder.yml', import.meta.url), 'utf8')));

it.each([
    ['mac', 'darwin'],
    ['win', 'win32'],
    ['linux', 'linux'],
] as const)('includes every bundled vendor binary on %s, never a null/empty filter', (platform, directory) => {
    for (const vendor of ['bun', 'uv', 'rtk', 'lark-cli']) {
        const entry = configuration[platform].extraResources.find(resource => resource.to === vendor);
        expect(entry?.from).toBe(`vendor/${vendor}/${directory}-\${arch}`);
        expect(entry?.filter).toContain('**/*');
    }
});

it('retains actual desktop CLI and skill resources rather than just a green renderer build', () => {
    for (const [from, to] of [
        ['bin/alma', 'cli/alma'],
        ['bin/tui.mjs', 'cli/tui.mjs'],
        ['bin/server.mjs', 'cli/server.mjs'],
        ['bin/alma-computer-use-mcp.mjs', 'cli/alma-computer-use-mcp.mjs'],
        ['electron/skills/bundled', 'bundled-skills'],
    ])
        expect(configuration.extraResources).toContainEqual(expect.objectContaining({ from, to }));
});

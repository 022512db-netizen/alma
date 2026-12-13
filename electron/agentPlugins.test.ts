import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import {
    agentPluginDataDir,
    agentPluginMcpServers,
    agentPluginSkillDirs,
    agentPluginsDir,
    isValidPluginName,
    listAgentPlugins,
    withAgentPluginServers,
} from './agentPlugins';

const homes: string[] = [];
const mkHome = () => {
    const h = fs.mkdtempSync(path.join(os.tmpdir(), 'agentplugins-'));
    homes.push(h);
    return h;
};
afterEach(() => {
    for (const h of homes.splice(0)) fs.rmSync(h, { recursive: true, force: true });
});

const write = (p: string, body: string) => {
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, body);
};
const plugin = (home: string, dir: string, name: string) => {
    const root = path.join(agentPluginsDir(home), dir);
    write(path.join(root, 'plugin.json'), JSON.stringify({ $schema: 'https://agent-plugins.org/schemas/1.0.0/plugin.schema.json', name }));
    return root;
};

describe('agentPlugins', () => {
    it('lists valid plugins and their skills folders', () => {
        const home = mkHome();
        const a = plugin(home, 'a', 'acme-tools');
        write(path.join(a, 'skills', 'x', 'SKILL.md'), '---\nname: x\ndescription: d\n---\nbody');
        plugin(home, 'b', 'Bad--Name');
        write(path.join(agentPluginsDir(home), 'c', 'plugin.json'), '{"name":"no-schema"}');
        plugin(home, 'd', 'no-skills');
        expect(listAgentPlugins(home).map(p => p.name)).toEqual(['acme-tools', 'no-skills']);
        expect(agentPluginSkillDirs(home)).toEqual([path.join(a, 'skills')]);
    });

    it('checks names as the spec does', () => {
        for (const [s, want] of [
            ['a', true],
            ['acme.tools-1', true],
            ['-a', false],
            ['a-', false],
            ['a--b', false],
            ['a..b', false],
            ['A', false],
            ['', false],
        ] as const) {
            expect(isValidPluginName(s)).toBe(want);
        }
    });

    it('turns mcp.json into Alma servers and keeps the user entry on a name clash', () => {
        const home = mkHome();
        const root = plugin(home, 'acme', 'acme');
        write(
            path.join(root, 'mcp.json'),
            JSON.stringify({
                $schema: 'https://agent-plugins.org/schemas/1.0.0/mcp.schema.json',
                mcpServers: {
                    acme: {
                        type: 'stdio',
                        command: './bin/srv',
                        args: ['--root', '${PLUGIN_ROOT}/x', '--data=${PLUGIN_DATA}'],
                        env: { K: '${PLUGIN_DATA}/k' },
                    },
                    web: { type: 'streamable-http', url: 'https://example.com/mcp', headers: { A: 'b' } },
                    bad: { type: 'stdio', command: 'x', env: { PLUGIN_ROOT: '/tmp' } },
                    old: { type: 'sse', url: 'https://example.com/sse' },
                    none: { command: 'x' },
                },
            })
        );
        const data = agentPluginDataDir(home, 'acme');
        const got = agentPluginMcpServers(home);
        expect(Object.keys(got)).toEqual(['acme', 'acme-old', 'acme-web']);
        expect(got.acme).toEqual({
            command: path.join(root, 'bin', 'srv'),
            args: ['--root', `${root}/x`, `--data=${data}`],
            env: { K: `${data}/k`, PLUGIN_ROOT: root, PLUGIN_DATA: data },
            cwd: root,
        });
        expect(fs.statSync(data).isDirectory()).toBe(true);
        expect(got['acme-web']).toEqual({ url: 'https://example.com/mcp', headers: { A: 'b' }, transport: 'streamable-http' });
        expect(got['acme-old']).toEqual({ url: 'https://example.com/sse', transport: 'sse' });

        const merged = withAgentPluginServers({ acme: { command: 'mine' } }, home);
        expect(Object.keys(merged)).toEqual(['acme', 'acme-old', 'acme-web']);
        expect(merged.acme).toEqual({ command: 'mine' });
        const user = { a: { command: 'a' } };
        expect(withAgentPluginServers(user, mkHome())).toBe(user);
    });
});

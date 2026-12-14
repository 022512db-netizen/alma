import { describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { agentCurrent, agentLaunch, agyListedModels, codexCatalogModels, grokCatalogModels, ompListedModels, piListedModels, tomlStrings } from './agent-models';

describe('agent models', () => {
    it("lists the models Codex's catalog shows, not the hidden ones, with their levels", () => {
        const text = JSON.stringify({
            models: [
                {
                    slug: 'gpt-6.2-sol',
                    display_name: 'GPT-6.2-Sol',
                    visibility: 'list',
                    description: 'Fast, go-to model.',
                    default_reasoning_level: 'low',
                    supported_reasoning_levels: [{ effort: 'low' }, { effort: 'high' }, null],
                },
                { slug: 'gpt-reserve', display_name: 'GPT-Reserve', visibility: 'hide' },
                { slug: 'gpt-6-luna', display_name: 'gpt-6-luna', visibility: 'list' },
            ],
        });
        expect(codexCatalogModels(text)).toEqual([
            { id: 'gpt-6.2-sol', label: 'GPT-6.2-Sol', description: 'Fast, go-to model.', efforts: ['low', 'high'], defaultEffort: 'low' },
            { id: 'gpt-6-luna' },
        ]);
        expect(codexCatalogModels('not json')).toEqual([]);
    });

    it("reads pi's model table as provider/model, and the ones that don't think", () => {
        const text = [
            'provider      model                 context  max-out  thinking  images',
            'anthropic     claude-opus-5-5       1M       128K     yes       yes',
            'openrouter    z-ai/glm-5            200K     64K      no        no',
            '',
        ].join('\n');
        expect(piListedModels(text)).toEqual([
            { id: 'anthropic/claude-opus-5-5', label: 'claude-opus-5-5', group: 'anthropic' },
            { id: 'openrouter/z-ai/glm-5', label: 'z-ai/glm-5', group: 'openrouter', efforts: [] },
        ]);
    });

    it("reads omp's JSON list by selector", () => {
        const text = JSON.stringify({
            models: [
                { provider: 'magpie', kind: 'chat', id: 'agy-tui/opus', selector: 'magpie/agy-tui/opus', name: 'Opus', reasoning: true, thinking: ['low', 'high'] },
                { provider: 'magpie', kind: 'chat', id: 'orch', selector: 'magpie/orch', name: 'Orchestrator', reasoning: false, thinking: [] },
                { provider: 'magpie', kind: 'image', id: 'img', selector: 'magpie/img' },
            ],
        });
        expect(ompListedModels(text)).toEqual([
            { id: 'magpie/agy-tui/opus', label: 'Opus', group: 'magpie', efforts: ['low', 'high'] },
            { id: 'magpie/orch', label: 'Orchestrator', group: 'magpie', efforts: [] },
        ]);
        expect(ompListedModels('nope')).toEqual([]);
    });

    it("reads agy's id<TAB>name lines", () => {
        expect(agyListedModels('Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nbad line\nx\tx\n')).toEqual([
            { id: 'gemini-4-neon-high', label: 'Gemini 4 Neon (High)' },
            { id: 'x' },
        ]);
    });

    it("reads Grok Build's catalog in its order, without hidden models", () => {
        const text = JSON.stringify({
            models: {
                'grok-4.7': {
                    info: {
                        id: 'grok-4.7',
                        name: 'Grok 4.7',
                        description: 'Latest',
                        supports_reasoning_effort: true,
                        reasoning_efforts: [
                            { value: 'high', default: true },
                            { value: 'low', default: false },
                        ],
                    },
                },
                hidden: { info: { id: 'hidden', hidden: true } },
                fast: { info: { id: 'grok-fast', name: 'grok-fast', supports_reasoning_effort: false } },
            },
        });
        expect(grokCatalogModels(text)).toEqual([
            { id: 'grok-4.7', label: 'Grok 4.7', description: 'Latest', efforts: ['low', 'high'], defaultEffort: 'high' },
            { id: 'grok-fast', efforts: [] },
        ]);
    });

    it('says how each agent starts on a model and a level', async () => {
        const claude = await agentLaunch('claude');
        expect(claude.models[0]).toEqual({ id: 'opus', label: 'Opus' });
        expect(claude.efforts).toEqual(['low', 'medium', 'high', 'xhigh', 'max']);
        expect(claude.launch).toEqual({ model: ['--model', '{model}'], effort: ['--effort', '{effort}'] });
        expect((await agentLaunch('devin')).launch).toBeUndefined();
        expect((await agentLaunch('opencode')).launch).toBeUndefined();
    });

    it('names what an agent starts on with no flags, from its own config', async () => {
        const home = fs.mkdtempSync(path.join(os.tmpdir(), 'agent-current-'));
        const project = path.join(home, 'proj');
        const write = (f: string, s: string) => {
            fs.mkdirSync(path.dirname(f), { recursive: true });
            fs.writeFileSync(f, s);
        };
        const roots = { env: {}, home, managed: null };
        // Nothing set: nothing named, and the answer has no current.
        expect(agentCurrent('claude', roots)).toEqual({});
        expect(agentCurrent('codex', roots)).toEqual({});
        expect((await agentLaunch('claude', roots)).current).toBeUndefined();

        write(path.join(home, '.claude', 'settings.json'), JSON.stringify({ model: 'opus', effortLevel: 'High' }));
        expect(agentCurrent('claude', roots)).toEqual({ model: 'opus', effort: 'high' });
        expect((await agentLaunch('claude', roots)).current).toEqual({ model: 'opus', effort: 'high' });
        // The folder's settings over the user's; the environment over both; an alias mapped elsewhere is that model.
        write(path.join(project, '.claude', 'settings.local.json'), JSON.stringify({ model: 'sonnet' }));
        expect(agentCurrent('claude', { ...roots, cwd: project })).toEqual({ model: 'sonnet', effort: 'high' });
        expect(agentCurrent('claude', { ...roots, cwd: project, env: { ANTHROPIC_DEFAULT_SONNET_MODEL: 'glm-4.6', CLAUDE_CODE_EFFORT_LEVEL: 'low' } })).toEqual({
            model: 'glm-4.6',
            effort: 'low',
        });
        expect(agentCurrent('claude', { ...roots, env: { ANTHROPIC_MODEL: 'default', CLAUDE_CODE_EFFORT_LEVEL: 'unset' } })).toEqual({ effort: 'high' });

        write(
            path.join(home, '.codex', 'config.toml'),
            ['# Codex', 'model = "gpt-5.5-codex"', "model_reasoning_effort = 'High'", '', '[profiles.fast]', 'model = "gpt-5.5-mini"', '[mcp_servers.x]', 'model = "nope"'].join('\n')
        );
        expect(agentCurrent('codex', roots)).toEqual({ model: 'gpt-5.5-codex', effort: 'high' });
        // A profile picks its own; the folder's file over the user's; CODEX_HOME moves it.
        write(path.join(project, '.codex', 'config.toml'), 'profile = "fast"\n');
        expect(agentCurrent('codex', { ...roots, cwd: project })).toEqual({ model: 'gpt-5.5-mini', effort: 'high' });
        expect(agentCurrent('codex', { ...roots, env: { CODEX_HOME: path.join(home, 'none') } })).toEqual({});

        // pi: ~/.pi/agent/settings.json, then <cwd>/.pi/settings.json; modelThinkingLevels["provider/model"] wins over defaultThinkingLevel; PI_CODING_AGENT_DIR moves global settings.
        expect(agentCurrent('pi', roots)).toEqual({});
        write(
            path.join(home, '.pi', 'agent', 'settings.json'),
            '\uFEFF' + JSON.stringify({ defaultProvider: 'magpie', defaultModel: 'auto/gemini-4-neon', defaultThinkingLevel: 'XHigh' })
        );
        expect(agentCurrent('pi', roots)).toEqual({ model: 'magpie/auto/gemini-4-neon', effort: 'xhigh' });
        expect((await agentLaunch('pi', roots)).current).toEqual({ model: 'magpie/auto/gemini-4-neon', effort: 'xhigh' });
        write(
            path.join(project, '.pi', 'settings.json'),
            JSON.stringify({ defaultModel: 'auto/claude-opus-5-5', modelThinkingLevels: { 'magpie/auto/claude-opus-5-5': 'Low' } })
        );
        expect(agentCurrent('pi', { ...roots, cwd: project })).toEqual({ model: 'magpie/auto/claude-opus-5-5', effort: 'low' });
        // Per-model thinking maps deep-merge across global and project settings; a broken project file leaves global intact.
        write(
            path.join(home, '.pi', 'agent', 'settings.json'),
            JSON.stringify({
                defaultProvider: 'magpie',
                defaultModel: 'auto/gemini-4-neon',
                defaultThinkingLevel: 'medium',
                modelThinkingLevels: { 'magpie/auto/gemini-4-neon': 'high', 'magpie/auto/claude-opus-5-5': 'max' },
            })
        );
        write(path.join(project, '.pi', 'settings.json'), JSON.stringify({ defaultModel: 'auto/claude-opus-5-5', modelThinkingLevels: { 'magpie/auto/gemini-4-neon': 'off' } }));
        expect(agentCurrent('pi', { ...roots, cwd: project })).toEqual({ model: 'magpie/auto/claude-opus-5-5', effort: 'max' });
        write(path.join(project, '.pi', 'settings.json'), '{not json');
        expect(agentCurrent('pi', { ...roots, cwd: project })).toEqual({ model: 'magpie/auto/gemini-4-neon', effort: 'high' });
        // PI_CODING_AGENT_DIR (including leading ~) moves global settings; defaultModel without defaultProvider names no model.
        write(path.join(home, 'custom-pi', 'settings.json'), JSON.stringify({ defaultModel: 'auto/gemini-4-neon', defaultThinkingLevel: 'off' }));
        expect(agentCurrent('pi', { ...roots, env: { PI_CODING_AGENT_DIR: '~/custom-pi' } })).toEqual({ effort: 'off' });
        expect(agentCurrent('pi', { ...roots, env: { PI_CODING_AGENT_DIR: path.join(home, 'none') } })).toEqual({});
        expect(agentCurrent('devin', roots)).toEqual({});
    });

    it('reads the strings of a TOML file by table', () => {
        const t = tomlStrings('a = "x" # c\n[t]\nb = \'y\'\n[[arr]]\nc = "z"\n["q"]\nd = "w\\"v"');
        expect(t.get('')!.get('a')).toBe('x');
        expect(t.get('t')!.get('b')).toBe('y');
        expect([...t.keys()]).toEqual(['', 't', 'q']);
        expect(t.get('q')!.get('d')).toBe('w"v');
    });
});

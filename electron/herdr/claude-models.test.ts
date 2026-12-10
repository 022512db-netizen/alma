import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { ClaudeModelConfigReader, claudeModelConfig, claudeSettingsLayers, configDirOfTranscript, parseProcessLine, parseProcFiles } from './claude-models';

describe('Claude Code model config for the picker (Discord: caleas_)', () => {
    it('is null for a session on Claude’s own models, so the phone shows what it always has', () => {
        expect(claudeModelConfig({}, [])).toBeNull();
        expect(claudeModelConfig({}, [{ model: 'default', effortLevel: 'unset' }])).toBeNull();
    });

    it('names the model and effort a session starts on, for before its first reply says', () => {
        // An alias nobody pointed anywhere is still what the chat names until then.
        expect(claudeModelConfig({ ANTHROPIC_MODEL: 'opus' }, [{ model: 'sonnet' }])).toEqual({
            aliases: {},
            configured: [],
            default: null,
            start: 'opus',
            effort: null,
        });
        expect(claudeModelConfig({ ANTHROPIC_DEFAULT_OPUS_MODEL: 'glm-4.6' }, [{ model: 'opus' }])?.start).toBe('glm-4.6');
        // --effort, then CLAUDE_CODE_EFFORT_LEVEL, then settings effortLevel, the later file winning.
        const layers = [{ effortLevel: 'medium' }, { effortLevel: 'High' }];
        expect(claudeModelConfig({}, layers)?.effort).toBe('high');
        expect(claudeModelConfig({ CLAUDE_CODE_EFFORT_LEVEL: 'max' }, layers)?.effort).toBe('max');
        expect(claudeModelConfig({ CLAUDE_CODE_EFFORT_LEVEL: 'unset' }, layers)?.effort).toBe('high');
        expect(claudeModelConfig({ CLAUDE_CODE_EFFORT_LEVEL: 'max' }, layers, null, 'low')?.effort).toBe('low');
    });

    it('names what each alias runs, from the environment', () => {
        const c = claudeModelConfig(
            { ANTHROPIC_DEFAULT_SONNET_MODEL: 'glm-4.6', ANTHROPIC_DEFAULT_HAIKU_MODEL: 'glm-4.5-air', ANTHROPIC_DEFAULT_FABLE_MODEL: '' },
            []
        );
        expect(c).toEqual({ aliases: { sonnet: 'glm-4.6', haiku: 'glm-4.5-air' }, configured: [], default: null, start: null, effort: null });
    });

    it('lays the settings files’ env over the process’s, the later file winning', () => {
        const c = claudeModelConfig({ ANTHROPIC_DEFAULT_SONNET_MODEL: 'kimi-k2', ANTHROPIC_DEFAULT_OPUS_MODEL: 'kimi-k2-thinking' }, [
            { env: { ANTHROPIC_DEFAULT_SONNET_MODEL: 'glm-4.6' } },
            { env: { ANTHROPIC_DEFAULT_SONNET_MODEL: 'deepseek-chat' } },
        ]);
        expect(c?.aliases).toEqual({ opus: 'kimi-k2-thinking', sonnet: 'deepseek-chat' });
    });

    it('lists the other models configured, without aliases, alias models or repeats', () => {
        const c = claudeModelConfig(
            { ANTHROPIC_MODEL: 'kimi-k2', ANTHROPIC_SMALL_FAST_MODEL: 'glm-4.5-air', ANTHROPIC_CUSTOM_MODEL_OPTION: 'qwen3-coder' },
            [{ model: 'deepseek-chat', availableModels: ['opus', 'KIMI-K2', 'glm-4.6', 'sonnet[1m]'], env: { ANTHROPIC_DEFAULT_SONNET_MODEL: 'glm-4.6' } }],
            'minimax-m2'
        );
        expect(c?.configured).toEqual(['minimax-m2', 'kimi-k2', 'deepseek-chat', 'qwen3-coder', 'glm-4.5-air']);
        expect(c?.default).toBe('minimax-m2');
    });

    it('takes the start model from --model, then ANTHROPIC_MODEL, then settings, an alias as what it maps to', () => {
        const env = { ANTHROPIC_DEFAULT_OPUS_MODEL: 'glm-4.6' };
        expect(claudeModelConfig(env, [{ model: 'opus' }])?.default).toBe('glm-4.6');
        expect(claudeModelConfig(env, [{ model: 'opus[1m]' }])?.default).toBe('glm-4.6');
        expect(claudeModelConfig({ ...env, ANTHROPIC_MODEL: 'kimi-k2' }, [{ model: 'opus' }])?.default).toBe('kimi-k2');
        // An alias nobody pointed anywhere says nothing the phone doesn't know.
        expect(claudeModelConfig(env, [{ model: 'sonnet' }])?.default).toBeNull();
    });

    it('reads a Claude process’s variables and --model from ps -E', () => {
        // As ps printed it for a sandboxed Claude Code 2.1.316; the token stays behind.
        const line =
            'claude --model kimi-k2 TERM=xterm-256color ANTHROPIC_BASE_URL=http://127.0.0.1:18765 ANTHROPIC_AUTH_TOKEN=dummy ANTHROPIC_DEFAULT_HAIKU_MODEL=glm-4.5-air HOME=/Users/a';
        expect(parseProcessLine(line)).toEqual({ env: { ANTHROPIC_DEFAULT_HAIKU_MODEL: 'glm-4.5-air' }, model: 'kimi-k2' });
        expect(parseProcessLine('claude --effort xhigh CLAUDE_CODE_EFFORT_LEVEL=max HOME=/h')).toEqual({
            env: { CLAUDE_CODE_EFFORT_LEVEL: 'max' },
            model: null,
            effort: 'xhigh',
        });
        // A --model in the environment is not the command's.
        expect(parseProcessLine('claude FOO=--model x').model).toBeNull();
    });

    it('reads them from /proc on Linux', () => {
        expect(parseProcFiles('HOME=/h\0ANTHROPIC_API_KEY=sk\0ANTHROPIC_MODEL=kimi-k2\0', 'node\0/bin/claude\0--model=glm-4.6\0')).toEqual({
            env: { ANTHROPIC_MODEL: 'kimi-k2' },
            model: 'glm-4.6',
        });
        expect(parseProcFiles('CLAUDE_CODE_EFFORT_LEVEL=low\0', 'claude\0--effort\0max\0')).toEqual({ env: { CLAUDE_CODE_EFFORT_LEVEL: 'low' }, model: null, effort: 'max' });
    });

    it('finds the config folder from a transcript path', () => {
        expect(configDirOfTranscript('/u/.claude/projects/-u-app/abc.jsonl')).toBe('/u/.claude');
        expect(configDirOfTranscript('/u/elsewhere/abc.jsonl')).toBeNull();
    });

    it('reads a session’s settings files and its process, once per pid', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-models-'));
        try {
            const config = path.join(root, 'cfg');
            const project = path.join(root, 'proj');
            fs.mkdirSync(path.join(config, 'projects', 'p'), { recursive: true });
            fs.mkdirSync(path.join(config, 'sessions'), { recursive: true });
            fs.mkdirSync(path.join(project, '.claude'), { recursive: true });
            fs.writeFileSync(path.join(config, 'settings.json'), JSON.stringify({ model: 'kimi-k2', env: { ANTHROPIC_DEFAULT_OPUS_MODEL: 'glm-4.6' } }));
            fs.writeFileSync(path.join(project, '.claude', 'settings.local.json'), JSON.stringify({ env: { ANTHROPIC_DEFAULT_OPUS_MODEL: 'glm-4.6-x' } }));
            fs.writeFileSync(path.join(project, '.claude', 'settings.json'), '{ broken');
            expect(claudeSettingsLayers(config, project, null)).toHaveLength(2);
            fs.writeFileSync(path.join(config, 'sessions', `${process.pid}.json`), JSON.stringify({ sessionId: 'sess-1234abcd', cwd: project }));
            let reads = 0;
            const reader = new ClaudeModelConfigReader(async () => {
                reads++;
                return { env: { ANTHROPIC_DEFAULT_HAIKU_MODEL: 'glm-4.5-air' }, model: null };
            });
            const file = path.join(config, 'projects', 'p', 'sess-1234abcd.jsonl');
            const c = await reader.get(file, 'sess-1234abcd', null);
            expect(c?.aliases).toEqual({ opus: 'glm-4.6-x', haiku: 'glm-4.5-air' });
            expect(c?.configured).toEqual(['kimi-k2']);
            await reader.get(file, 'sess-1234abcd', null);
            expect(reads).toBe(1);
            // After a /clear the session file still names the first session: the one Claude in the folder is the one.
            const cleared = await reader.get(path.join(config, 'projects', 'p', 'sess-after-clear.jsonl'), 'sess-after-clear', project);
            expect(cleared?.aliases.haiku).toBe('glm-4.5-air');
            expect(reads).toBe(1);
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
    });
});

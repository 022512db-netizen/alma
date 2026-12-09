import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { agentSkillDirs, agentSkillsOn, herdrEnabledOn, installSendSkill, recapsOn, removeManagedSkill, SEND_SKILL, SEND_SKILL_NAME } from './send-skill';

describe('send skill', () => {
    const home = () => fs.mkdtempSync(path.join(os.tmpdir(), 'send-skill-'));

    it('goes to the skills folder of each agent installed', () => {
        const h = home();
        fs.mkdirSync(path.join(h, '.claude'));
        fs.mkdirSync(path.join(h, '.codex'));
        expect(agentSkillDirs(h, {})).toEqual([path.join(h, '.claude', 'skills'), path.join(h, '.codex', 'skills')]);
    });

    it('is written, kept up to date, and left alone once the user changed it', () => {
        const h = home();
        fs.mkdirSync(path.join(h, '.claude'));
        const dirs = agentSkillDirs(h, {});
        const file = path.join(h, '.claude', 'skills', SEND_SKILL_NAME, 'SKILL.md');
        expect(installSendSkill(dirs)).toEqual([file]);
        expect(fs.readFileSync(file, 'utf8')).toBe(SEND_SKILL);
        expect(installSendSkill(dirs)).toEqual([]);

        fs.writeFileSync(file, SEND_SKILL.replace('optional caption', 'old'));
        expect(installSendSkill(dirs)).toEqual([file]);

        fs.writeFileSync(file, '---\nname: alma-send-file\n---\nmine');
        expect(installSendSkill(dirs)).toEqual([]);
        expect(fs.readFileSync(file, 'utf8')).toContain('mine');
    });

    it('is on unless Settings → General turned it off', () => {
        expect(agentSkillsOn({})).toBe(true);
        expect(agentSkillsOn(undefined)).toBe(true);
        expect(agentSkillsOn({ general: {} })).toBe(true);
        expect(agentSkillsOn({ general: { installAgentSkills: true } })).toBe(true);
        expect(agentSkillsOn({ general: { installAgentSkills: false } })).toBe(false);
    });

    it('Use Herdr is on unless Settings → General turned it off (Discord: OverStep)', () => {
        expect(herdrEnabledOn({})).toBe(true);
        expect(herdrEnabledOn(undefined)).toBe(true);
        expect(herdrEnabledOn({ general: { herdrEnabled: true } })).toBe(true);
        expect(herdrEnabledOn({ general: { herdrEnabled: false } })).toBe(false);
    });

    it('chat recaps are on unless Settings → General turned them off (Discord: Ian)', () => {
        expect(recapsOn({})).toBe(true);
        expect(recapsOn(undefined)).toBe(true);
        expect(recapsOn({ general: { herdrRecaps: true } })).toBe(true);
        expect(recapsOn({ general: { herdrRecaps: false } })).toBe(false);
    });

    it("turned off, takes away the copies Alma wrote and leaves the user's own", () => {
        const h = home();
        fs.mkdirSync(path.join(h, '.claude'));
        fs.mkdirSync(path.join(h, '.codex'));
        const dirs = agentSkillDirs(h, {});
        const [claude, codex] = installSendSkill(dirs);
        fs.writeFileSync(codex, '---\nname: alma-send-file\n---\nmine');
        fs.writeFileSync(path.join(path.dirname(claude), 'notes.txt'), 'kept');

        expect(removeManagedSkill(SEND_SKILL_NAME, dirs)).toEqual([claude]);
        expect(fs.existsSync(claude)).toBe(false);
        expect(fs.existsSync(path.join(path.dirname(claude), 'notes.txt'))).toBe(true);
        expect(fs.readFileSync(codex, 'utf8')).toContain('mine');
        expect(removeManagedSkill(SEND_SKILL_NAME, dirs)).toEqual([]);

        fs.rmSync(path.join(path.dirname(claude), 'notes.txt'));
        installSendSkill(dirs);
        removeManagedSkill(SEND_SKILL_NAME, dirs);
        expect(fs.existsSync(path.dirname(claude))).toBe(false);
    });
});

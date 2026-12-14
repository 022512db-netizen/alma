import { databaseService } from '../database-sqlite';

type Named = { id: string; name: string };

/**
 * Whether the user's message names the skill: picked in the composer's
 * /skills: list (slashSelectedSkills, and its <name> token) or typed as
 * Claude Code's /name.
 */
export function messageNamesSkill(text: string, picked: readonly Named[] | undefined, skill: Named): boolean {
    if (picked?.some(p => p.id === skill.id || p.name === skill.name)) return true;
    const name = skill.name.toLowerCase();
    const lower = text.toLowerCase();
    if (lower.includes(`<${name}>`)) return true;
    const esc = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    return new RegExp(`(^|\\s)/(skills:)?${esc}(?=\\s|$)`).test(lower);
}

/**
 * A manual-only skill (disable-model-invocation) loads only when the latest
 * user message of the thread names it (Discord: cgyy). Mirrored for Go's
 * Skill by goNativeSkillsConfig's manualOnly.
 */
export function userNamedSkill(threadId: string | undefined, skill: Named): boolean {
    if (!threadId) return false;
    const last = databaseService.getActivePathMessages(threadId).findLast(m => m.message?.role === 'user' && !m.parentToolCallId);
    if (!last) return false;
    const text = (last.message.parts ?? []).map(p => (p.type === 'text' ? p.text : '')).join('\n');
    return messageNamesSkill(text, last.metadata?.slashSelectedSkills, skill);
}

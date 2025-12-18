import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { skillsManager } from '../skills/skillsManager';

const skillInputSchema = z.object({
    skill: z.string().min(1).describe('The skill name (no arguments). E.g., "test-skill" or "code-review"'),
});

export const skillTool = tool({
    description:
        'Execute a skill within the conversation. When users ask you to perform tasks, check if any available skills can help. When a skill is relevant, invoke this tool IMMEDIATELY as your first action. NEVER just mention a skill without calling this tool.',
    inputSchema: zodSchema(skillInputSchema),
    execute: async ({ skill }) => {
        const normalized = skill.trim().toLowerCase();

        // Try to find the skill by name
        let skillData = skillsManager.getSkillByName(normalized);

        // Also try to find by ID if not found by name
        if (!skillData) {
            skillData = skillsManager.getSkillById(skill);
        }

        if (!skillData) {
            const availableSkills =
                skillsManager
                    .getEnabledSkills()
                    .map(s => s.name)
                    .join(', ') || 'none';
            return `Skill "${skill}" not found. Available skills: ${availableSkills}`;
        }

        if (!skillData.enabled) {
            return `Skill "${skillData.name}" exists but is currently disabled.`;
        }

        // Return the skill content directly - this is what Claude Code does
        return `# Skill: ${skillData.name}

${skillData.content}

---
Follow the instructions above for your response.`;
    },
});

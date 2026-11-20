import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { skillsManager } from '../skills/skillsManager';
import { checkSkillAgainstBoundary } from '../projectCard';
import { tagNativeTool } from './nativeTool';
import { toolHooksContext } from './toolHooks';

const skillInputSchema = z.object({
    skill: z.string().min(1).describe('The skill name (no arguments). E.g., "test-skill" or "code-review"'),
});

export const skillTool = tool({
    description: `Execute a skill within the main conversation

<skills_instructions>
This tool uses progressive disclosure: the <available_skills> section in the system prompt only contains skill names and brief descriptions (metadata). The full skill content (detailed instructions, templates, workflows) is loaded on-demand only when you invoke this tool. This keeps the prompt compact while allowing rich, detailed skill definitions.

When users ask you to perform tasks, check if any of the available skills below can help complete the task more effectively. Skills provide specialized capabilities and domain knowledge.

How to invoke:
- Use this tool with the skill name only (no arguments)
- Examples:
  - skill: "pdf" - invoke the pdf skill
  - skill: "code-review" - invoke the code-review skill

Important:
- When a skill is relevant, you must invoke this tool IMMEDIATELY as your first action
- NEVER just announce or mention a skill in your text response without actually calling this tool
- This is a BLOCKING REQUIREMENT: invoke the relevant Skill tool BEFORE generating any other response about the task
- Only use skills listed in <available_skills> below
- Do not invoke a skill that is already running
</skills_instructions>
`,
    inputSchema: zodSchema(skillInputSchema),
    execute: async ({ skill }) => {
        const normalized = skill.trim().toLowerCase();

        // Project boundary ("仅限使用"): a restricted project only runs its
        // allow-listed skills — enforced at execution, not just in the catalog.
        {
            const boundaryError = checkSkillAgainstBoundary(toolHooksContext.getContext()?.threadId, normalized);
            if (boundaryError) return boundaryError;
        }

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

        // A chat that chose its skills (a list, cleared, or the "none" default)
        // loads only the turn's own — never another enabled skill by name.
        const skillAllow = toolHooksContext.getContext()?.skillAllow;
        if (skillAllow && !skillAllow.includes(skillData.id)) {
            const inTurn = skillAllow.map(id => skillsManager.getSkillById(id)?.name ?? id).join(', ') || 'none';
            return `Skill "${skillData.name}" is not available in this chat: the user turned it off. Available skills: ${inTurn}`;
        }

        if (!skillData.enabled) {
            return `Skill "${skillData.name}" exists but is currently disabled.`;
        }

        // Return the skill content with the skill directory path
        // This allows the LLM to access files in the skill directory using absolute paths
        return `# Skill: ${skillData.name}

**Skill Directory:** \`${skillData.path}\`

> **IMPORTANT:** When this skill references any files (templates, scripts, resources, etc.), you MUST use absolute paths based on the skill directory above. For example, if the skill mentions "templates/viewer.html", read it as "${skillData.path}/templates/viewer.html".

---

${skillData.content}

---
Follow the instructions above for your response. Remember to use absolute paths when accessing files in the skill directory.`;
    },
});
tagNativeTool(skillTool, 'Skill'); // go-bridge(turns): native_skill.go

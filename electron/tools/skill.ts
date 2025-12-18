import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { skillsManager } from '../skills/skillsManager';

const skillInputSchema = z.object({
    skill: z.string().min(1).describe('The name of the skill to invoke'),
});

const skillOutputSchema = z.object({
    skill: z.string(),
    available: z.boolean(),
    name: z.string().optional(),
    description: z.string().optional(),
    content: z.string().optional(),
    message: z.string(),
});

export const skillTool = tool<z.infer<typeof skillInputSchema>, z.infer<typeof skillOutputSchema>>({
    description:
        'Invoke a named skill to load its specialized instructions. Skills provide detailed guidance for specific tasks like document creation, code generation, or domain-specific operations. Use this when a task matches a skill description from the available-skills list.',
    inputSchema: zodSchema(skillInputSchema),
    outputSchema: zodSchema(skillOutputSchema),
    execute: async ({ skill }) => {
        const normalized = skill.trim().toLowerCase();

        // Try to find the skill by name
        const skillData = skillsManager.getSkillByName(normalized);

        if (!skillData) {
            // Also try to find by ID (in case the skill name contains special characters)
            const skillById = skillsManager.getSkillById(skill);
            if (skillById) {
                return {
                    skill,
                    available: true,
                    name: skillById.name,
                    description: skillById.description,
                    content: skillById.content,
                    message: `Skill "${skillById.name}" loaded successfully. Follow the instructions below.`,
                };
            }

            return {
                skill,
                available: false,
                message: `Skill "${skill}" is not registered in this environment. Available skills: ${
                    skillsManager
                        .getEnabledSkills()
                        .map(s => s.name)
                        .join(', ') || 'none'
                }`,
            };
        }

        if (!skillData.enabled) {
            return {
                skill,
                available: false,
                name: skillData.name,
                description: skillData.description,
                message: `Skill "${skillData.name}" exists but is currently disabled.`,
            };
        }

        return {
            skill,
            available: true,
            name: skillData.name,
            description: skillData.description,
            content: skillData.content,
            message: `Skill "${skillData.name}" loaded successfully. Follow the instructions below.`,
        };
    },
});

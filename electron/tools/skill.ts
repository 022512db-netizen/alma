import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const skillInputSchema = z.object({
    skill: z.string().min(1),
});

const skillOutputSchema = z.object({
    skill: z.string(),
    available: z.boolean(),
    message: z.string(),
});

const availableSkills = new Map<string, string>([
    ['pdf', 'PDF tooling is not yet integrated; use `Read` after converting the file to text.'],
    ['xlsx', 'Spreadsheet tooling not available; consider exporting as CSV and using `Read`.'],
]);

export const skillTool = tool<z.infer<typeof skillInputSchema>, z.infer<typeof skillOutputSchema>>({
    description: 'Invoke a named skill (e.g., pdf, xlsx). Currently acts as a registry lookup.',
    inputSchema: zodSchema(skillInputSchema),
    outputSchema: zodSchema(skillOutputSchema),
    execute: async ({ skill }) => {
        const normalized = skill.trim().toLowerCase();
        const message = availableSkills.get(normalized);
        if (!message) {
            return {
                skill,
                available: false,
                message: `Skill "${skill}" is not registered in this environment.`,
            };
        }
        return {
            skill,
            available: true,
            message,
        };
    },
});

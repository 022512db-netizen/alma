import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { tagNativeTool } from './nativeTool';

/**
 * AttemptCompletion tool - helps prevent Gemini models from stopping prematurely.
 *
 * Gemini models have a tendency to stop generation before fully completing tasks.
 * This tool provides a structured way for the model to signal task completion,
 * encouraging it to continue working until all steps are finished.
 *
 * Reference: avante.nvim implementation of attempt_completion tool
 */

const attemptCompletionInputSchema = z.object({
    result: z
        .string()
        .describe(
            "The result of the task. Formulate this result in a way that is final and does not require further input from the user. Don't end your result with questions or offers for further assistance."
        ),
    command: z
        .string()
        .optional()
        .describe(
            "A CLI command to execute to show a live demo of the result to the user. For a web page or app, open it in Alma's sidebar browser: `alma iab goto http://localhost:3000` for a running dev server, or `alma preview start` to serve a created html website (then `alma iab goto` its URL); with the sidebar closed it floats as a picture-in-picture. Never use the OS browser (`open index.html`). DO NOT use commands like `echo` or `cat` that merely print text. This command should be valid for the current operating system. Ensure the command is properly formatted and does not contain any harmful instructions."
        ),
});

const attemptCompletionOutputSchema = z.object({
    success: z.boolean().describe('Whether the task was completed successfully'),
    result: z.string().describe('The completion result message'),
});

export const attemptCompletionTool = tool({
    description: `Present the final result when the requested task is complete. Tool results are returned automatically: inspect them yourself and continue working when needed. Do not wait for the user to say "continue" or confirm successful tool results. Do not claim completion when a tool failed or work remains. Ask the user only when their input or permission is genuinely required. Put the actual answer or deliverable summary in result. While you work, keep the user informed: before each tool call, write one short sentence saying what you are about to do and why, in the user's language — they only see your text and the tool calls, so silent tool calls leave them guessing.`,
    inputSchema: zodSchema(attemptCompletionInputSchema),
    outputSchema: zodSchema(attemptCompletionOutputSchema),
    execute: async ({ result }) => {
        // This tool simply signals completion - the result is passed through
        // The model should only call this after confirming all previous tool uses succeeded
        return {
            success: true,
            result: result,
        };
    },
});
tagNativeTool(attemptCompletionTool, 'AttemptCompletion'); // go-bridge(turns): genui.go

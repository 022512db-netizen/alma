import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

export function cn(...inputs: ClassValue[]) {
    return twMerge(clsx(inputs));
}

/**
 * Extract just the model ID from a model string, handling colons in the model name.
 * Only splits on the first colon to preserve any colons in the model ID itself.
 *
 * @example
 * extractModelId("openai:gpt-4") => "gpt-4"
 * extractModelId("custom:my-model:v2") => "my-model:v2"
 * extractModelId("invalid") => "invalid" (returns as-is if no colon)
 */
export function extractModelId(modelString: string): string {
    if (!modelString) {
        return modelString;
    }

    const colonIndex = modelString.indexOf(':');
    if (colonIndex === -1) {
        return modelString;
    }

    return modelString.substring(colonIndex + 1) || modelString;
}

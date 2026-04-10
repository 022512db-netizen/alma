/* eslint-disable @typescript-eslint/no-explicit-any, @typescript-eslint/ban-types, @typescript-eslint/no-this-alias */
import { z } from 'zod/v4';
import { createJsonErrorResponseHandler } from '@ai-sdk/provider-utils';

export const openaiErrorDataSchema = z.object({
    error: z.object({
        message: z.string(),

        // The additional information below is handled loosely to support
        // OpenAI-compatible providers that have slightly different error
        // responses:
        type: z.string().nullish(),
        param: z.any().nullish(),
        code: z.union([z.string(), z.number()]).nullish(),
    }),
});

export type OpenAIErrorData = z.infer<typeof openaiErrorDataSchema>;

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const openaiFailedResponseHandler: any = createJsonErrorResponseHandler({
    errorSchema: openaiErrorDataSchema,
    errorToMessage: data => data.error.message,
});

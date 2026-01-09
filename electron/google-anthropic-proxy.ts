/**
 * Google Anthropic Proxy
 *
 * This module provides proxy functionality to convert Anthropic Messages API requests
 * to Google Gemini API format for plugin providers using the Google SDK.
 */

import { createGoogleGenerativeAI } from '@ai-sdk/google';
import { streamText, generateText } from 'ai';
import type { Request, Response as ExpressResponse } from 'express';
import type { ProxyOptions } from './responses-api';
import { anthropicMessagesRequestSchema, type AnthropicMessagesRequestInput } from './anthropic-api';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AIMessage = any;
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AITool = any;

// ============================================================================
// Types
// ============================================================================

interface AnthropicTextBlock {
    type: 'text';
    text: string;
}

interface AnthropicImageBlock {
    type: 'image';
    source: {
        type: 'base64';
        media_type: 'image/jpeg' | 'image/png' | 'image/gif' | 'image/webp';
        data: string;
    };
}

interface AnthropicToolUseBlock {
    type: 'tool_use';
    id: string;
    name: string;
    input: Record<string, unknown>;
}

interface AnthropicToolResultBlock {
    type: 'tool_result';
    tool_use_id: string;
    content?: string | AnthropicContentBlock[];
    is_error?: boolean;
}

type AnthropicContentBlock = AnthropicTextBlock | AnthropicImageBlock | AnthropicToolUseBlock | AnthropicToolResultBlock;

interface AnthropicUsage {
    input_tokens: number;
    output_tokens: number;
}

interface AnthropicResponseMessage {
    id: string;
    type: 'message';
    role: 'assistant';
    content: AnthropicContentBlock[];
    model: string;
    stop_reason: 'end_turn' | 'max_tokens' | 'stop_sequence' | 'tool_use' | null;
    stop_sequence: string | null;
    usage: AnthropicUsage;
}

interface AnthropicStreamEvent {
    type: string;
    index?: number;
    message?: Partial<AnthropicResponseMessage>;
    content_block?: AnthropicContentBlock;
    delta?: {
        type: string;
        text?: string;
        partial_json?: string;
        stop_reason?: string;
        stop_sequence?: string | null;
    };
    usage?: { input_tokens?: number; output_tokens?: number };
}

// ============================================================================
// Utilities
// ============================================================================

let idCounter = 0;
function generateUniqueId(prefix: string): string {
    idCounter++;
    return `${prefix}_${Date.now().toString(36)}_${idCounter.toString(36)}`;
}

// ============================================================================
// Conversion: Anthropic → AI SDK Core Messages
// ============================================================================

function convertAnthropicToCore(body: AnthropicMessagesRequestInput): {
    messages: AIMessage[];
    system?: string;
} {
    const messages: AIMessage[] = [];

    // Convert system message
    let system: string | undefined;
    if (body.system) {
        system = typeof body.system === 'string' ? body.system : body.system.map(block => block.text).join('\n');
    }

    // Convert messages
    for (const msg of body.messages) {
        if (msg.role === 'user') {
            if (typeof msg.content === 'string') {
                messages.push({ role: 'user', content: msg.content });
            } else {
                // Convert content blocks to AI SDK format
                const parts: Array<{ type: 'text'; text: string } | { type: 'image'; image: string; mimeType?: string }> = [];
                for (const block of msg.content) {
                    if (block.type === 'text') {
                        parts.push({ type: 'text', text: block.text });
                    } else if (block.type === 'image') {
                        const imageBlock = block as AnthropicImageBlock;
                        parts.push({
                            type: 'image',
                            image: `data:${imageBlock.source.media_type};base64,${imageBlock.source.data}`,
                            mimeType: imageBlock.source.media_type,
                        });
                    } else if (block.type === 'tool_result') {
                        const toolResult = block as AnthropicToolResultBlock;
                        // Tool results need special handling - add as a tool message
                        const resultContent =
                            typeof toolResult.content === 'string'
                                ? toolResult.content
                                : Array.isArray(toolResult.content)
                                  ? toolResult.content
                                        .filter((b): b is AnthropicTextBlock => b.type === 'text')
                                        .map(b => b.text)
                                        .join('\n')
                                  : '';
                        messages.push({
                            role: 'tool',
                            content: [
                                {
                                    type: 'tool-result',
                                    toolCallId: toolResult.tool_use_id,
                                    toolName: '', // Will be filled in by the SDK
                                    result: resultContent,
                                    isError: toolResult.is_error,
                                },
                            ],
                        });
                        continue; // Don't add to parts
                    }
                }
                if (parts.length > 0) {
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    messages.push({ role: 'user', content: parts as any });
                }
            }
        } else if (msg.role === 'assistant') {
            if (typeof msg.content === 'string') {
                messages.push({ role: 'assistant', content: msg.content });
            } else {
                // Check for tool calls
                const toolCalls = msg.content.filter((b): b is AnthropicToolUseBlock => b.type === 'tool_use');
                const textBlocks = msg.content.filter((b): b is AnthropicTextBlock => b.type === 'text');

                if (toolCalls.length > 0) {
                    messages.push({
                        role: 'assistant',
                        content: [
                            ...textBlocks.map(t => ({ type: 'text' as const, text: t.text })),
                            ...toolCalls.map(tc => ({
                                type: 'tool-call' as const,
                                toolCallId: tc.id,
                                toolName: tc.name,
                                args: tc.input,
                            })),
                        ],
                    });
                } else {
                    const text = textBlocks.map(b => b.text).join('');
                    messages.push({ role: 'assistant', content: text });
                }
            }
        }
    }

    return { messages, system };
}

// ============================================================================
// Convert Anthropic tools to AI SDK tools
// ============================================================================

function convertAnthropicTools(tools?: AnthropicMessagesRequestInput['tools']): Record<string, AITool> | undefined {
    if (!tools || tools.length === 0) return undefined;

    const result: Record<string, AITool> = {};
    for (const tool of tools) {
        result[tool.name] = {
            description: tool.description,
            parameters: tool.input_schema,
        };
    }
    return result;
}

// ============================================================================
// Main Handler
// ============================================================================

export async function handleAnthropicApiViaGoogle(req: Request, res: ExpressResponse, options: ProxyOptions): Promise<void> {
    const startTime = Date.now();
    console.log(`[Google Anthropic Proxy] Request started at ${startTime}`);

    // Validate request body
    const parseResult = anthropicMessagesRequestSchema.safeParse(req.body);
    if (!parseResult.success) {
        console.error(`[Google Anthropic Proxy] Validation failed:`, JSON.stringify(parseResult.error.issues, null, 2));
        res.status(400).json({
            type: 'error',
            error: {
                type: 'invalid_request_error',
                message: 'Invalid request body',
                details: parseResult.error.issues,
            },
        });
        return;
    }

    const body = parseResult.data;
    console.log(`[Google Anthropic Proxy] Model: ${body.model}, Stream: ${body.stream}`);

    // Create Google provider with custom fetch
    const google = createGoogleGenerativeAI({
        apiKey: options.apiKey,
        baseURL: options.baseUrl,
        fetch: options.customFetch,
        headers: options.headers,
    });

    // Convert Anthropic request to AI SDK format
    const { messages, system } = convertAnthropicToCore(body);
    const tools = convertAnthropicTools(body.tools);

    const messageId = generateUniqueId('msg');

    if (body.stream) {
        // Streaming response
        res.setHeader('Content-Type', 'text/event-stream');
        res.setHeader('Connection', 'keep-alive');
        res.setHeader('Cache-Control', 'no-cache');
        res.flushHeaders();

        try {
            const result = streamText({
                model: google(body.model),
                messages,
                system,
                tools,
                maxOutputTokens: body.max_tokens,
                temperature: body.temperature,
                topP: body.top_p,
                topK: body.top_k,
                stopSequences: body.stop_sequences,
            });

            // Emit message_start
            const messageStart: AnthropicStreamEvent = {
                type: 'message_start',
                message: {
                    id: messageId,
                    type: 'message',
                    role: 'assistant',
                    content: [],
                    model: body.model,
                    stop_reason: null,
                    stop_sequence: null,
                    usage: { input_tokens: 0, output_tokens: 0 },
                },
            };
            res.write(`event: message_start\ndata: ${JSON.stringify(messageStart)}\n\n`);

            let contentBlockIndex = 0;
            let currentTextBlock = false;
            let outputTokens = 0;

            for await (const part of result.fullStream) {
                if (part.type === 'text-delta') {
                    if (!currentTextBlock) {
                        // Start new text block
                        const blockStart: AnthropicStreamEvent = {
                            type: 'content_block_start',
                            index: contentBlockIndex,
                            content_block: { type: 'text', text: '' },
                        };
                        res.write(`event: content_block_start\ndata: ${JSON.stringify(blockStart)}\n\n`);
                        currentTextBlock = true;
                    }

                    // AI SDK uses 'text' property for text-delta
                    const delta: AnthropicStreamEvent = {
                        type: 'content_block_delta',
                        index: contentBlockIndex,
                        delta: { type: 'text_delta', text: part.text },
                    };
                    res.write(`event: content_block_delta\ndata: ${JSON.stringify(delta)}\n\n`);
                } else if (part.type === 'tool-call') {
                    // Close text block if open
                    if (currentTextBlock) {
                        const blockStop: AnthropicStreamEvent = {
                            type: 'content_block_stop',
                            index: contentBlockIndex,
                        };
                        res.write(`event: content_block_stop\ndata: ${JSON.stringify(blockStop)}\n\n`);
                        contentBlockIndex++;
                        currentTextBlock = false;
                    }

                    // Emit tool use block
                    const toolBlockStart: AnthropicStreamEvent = {
                        type: 'content_block_start',
                        index: contentBlockIndex,
                        content_block: {
                            type: 'tool_use',
                            id: part.toolCallId,
                            name: part.toolName,
                            input: {},
                        },
                    };
                    res.write(`event: content_block_start\ndata: ${JSON.stringify(toolBlockStart)}\n\n`);

                    // Emit input JSON - AI SDK uses 'input' for streaming tool calls
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    const toolInput = (part as any).input ?? (part as any).args ?? {};
                    const inputJson = JSON.stringify(toolInput);
                    const toolDelta: AnthropicStreamEvent = {
                        type: 'content_block_delta',
                        index: contentBlockIndex,
                        delta: { type: 'input_json_delta', partial_json: inputJson },
                    };
                    res.write(`event: content_block_delta\ndata: ${JSON.stringify(toolDelta)}\n\n`);

                    const toolBlockStop: AnthropicStreamEvent = {
                        type: 'content_block_stop',
                        index: contentBlockIndex,
                    };
                    res.write(`event: content_block_stop\ndata: ${JSON.stringify(toolBlockStop)}\n\n`);
                    contentBlockIndex++;
                } else if (part.type === 'finish') {
                    // Close text block if open
                    if (currentTextBlock) {
                        const blockStop: AnthropicStreamEvent = {
                            type: 'content_block_stop',
                            index: contentBlockIndex,
                        };
                        res.write(`event: content_block_stop\ndata: ${JSON.stringify(blockStop)}\n\n`);
                    }

                    // Map finish reason
                    let stopReason: AnthropicResponseMessage['stop_reason'] = 'end_turn';
                    if (part.finishReason === 'length') {
                        stopReason = 'max_tokens';
                    } else if (part.finishReason === 'tool-calls') {
                        stopReason = 'tool_use';
                    } else if (part.finishReason === 'stop') {
                        stopReason = 'end_turn';
                    }

                    // Emit message_delta with stop_reason
                    const messageDelta: AnthropicStreamEvent = {
                        type: 'message_delta',
                        delta: { type: 'message_delta', stop_reason: stopReason },
                        usage: { output_tokens: outputTokens },
                    };
                    res.write(`event: message_delta\ndata: ${JSON.stringify(messageDelta)}\n\n`);
                } else if (part.type === 'finish-step') {
                    // Update usage from step - AI SDK uses inputTokens/outputTokens
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    const stepUsage = (part as any).usage;
                    if (stepUsage) {
                        outputTokens = stepUsage.outputTokens ?? stepUsage.completionTokens ?? 0;
                    }
                }
            }

            // Get final usage - AI SDK uses inputTokens/outputTokens
            const usage = await result.usage;
            outputTokens = usage.outputTokens ?? 0;

            // Emit message_stop
            const messageStop: AnthropicStreamEvent = { type: 'message_stop' };
            res.write(`event: message_stop\ndata: ${JSON.stringify(messageStop)}\n\n`);

            res.end();
        } catch (error) {
            console.error('[Google Anthropic Proxy] Stream error:', error);
            const errorEvent: AnthropicStreamEvent = {
                type: 'error',
                message: {
                    id: messageId,
                    type: 'message',
                    role: 'assistant',
                    content: [],
                    model: body.model,
                    stop_reason: null,
                    stop_sequence: null,
                    usage: { input_tokens: 0, output_tokens: 0 },
                },
            };
            res.write(`event: error\ndata: ${JSON.stringify(errorEvent)}\n\n`);
            res.end();
        }
    } else {
        // Non-streaming response
        try {
            const result = await generateText({
                model: google(body.model),
                messages,
                system,
                tools,
                maxOutputTokens: body.max_tokens,
                temperature: body.temperature,
                topP: body.top_p,
                topK: body.top_k,
                stopSequences: body.stop_sequences,
            });

            // Build content array
            const content: AnthropicContentBlock[] = [];

            // Add text content
            if (result.text) {
                content.push({ type: 'text', text: result.text });
            }

            // Add tool calls
            if (result.toolCalls && result.toolCalls.length > 0) {
                for (const tc of result.toolCalls) {
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    const toolArgs = (tc as any).args ?? (tc as any).input ?? {};
                    content.push({
                        type: 'tool_use',
                        id: tc.toolCallId,
                        name: tc.toolName,
                        input: toolArgs as Record<string, unknown>,
                    });
                }
            }

            // Map finish reason
            let stopReason: AnthropicResponseMessage['stop_reason'] = 'end_turn';
            if (result.finishReason === 'length') {
                stopReason = 'max_tokens';
            } else if (result.finishReason === 'tool-calls') {
                stopReason = 'tool_use';
            } else if (result.finishReason === 'stop') {
                stopReason = 'end_turn';
            }

            const response: AnthropicResponseMessage = {
                id: messageId,
                type: 'message',
                role: 'assistant',
                content,
                model: body.model,
                stop_reason: stopReason,
                stop_sequence: null,
                usage: {
                    input_tokens: result.usage.inputTokens ?? 0,
                    output_tokens: result.usage.outputTokens ?? 0,
                },
            };

            res.json(response);
        } catch (error) {
            console.error('[Google Anthropic Proxy] Error:', error);
            res.status(500).json({
                type: 'error',
                error: {
                    type: 'api_error',
                    message: error instanceof Error ? error.message : 'An error occurred',
                },
            });
        }
    }
}

import { tool, zodSchema, jsonSchema } from 'ai';
import { z } from 'zod';
import { browserManager } from './browserManager';

// ---- BrowserOpen ----

const browserOpenInput = z.object({
    url: z.string().url().describe('The URL to open in the browser'),
});

const browserOpenOutput = z.object({
    url: z.string(),
    title: z.string(),
});

export const browserOpenTool = tool<z.infer<typeof browserOpenInput>, z.infer<typeof browserOpenOutput>>({
    description:
        'Open a visible browser window and navigate to a URL. The window persists across tool calls so you can interact with the page. Creates the window if not already open, or navigates the existing window to a new URL. Use for browsing the web visually, filling forms, or interacting with web applications.',
    inputSchema: zodSchema(browserOpenInput),
    outputSchema: zodSchema(browserOpenOutput),
    execute: async ({ url }) => {
        return browserManager.navigate(url);
    },
});

// ---- BrowserClick ----

const browserClickInput = z.object({
    selector: z.string().describe('CSS selector of the element to click'),
});

const browserClickOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const browserClickTool = tool<z.infer<typeof browserClickInput>, z.infer<typeof browserClickOutput>>({
    description:
        'Click an element in the browser by CSS selector. The element is scrolled into view before clicking. Use BrowserScreenshot or BrowserEval first to identify elements on the page.',
    inputSchema: zodSchema(browserClickInput),
    outputSchema: zodSchema(browserClickOutput),
    execute: async ({ selector }) => {
        return browserManager.click(selector);
    },
});

// ---- BrowserType ----

const browserTypeInput = z.object({
    selector: z.string().describe('CSS selector of the input or textarea element'),
    text: z.string().describe('Text to type into the element'),
    pressEnter: z.boolean().optional().default(false).describe('Whether to press Enter after typing (useful for search boxes)'),
});

const browserTypeOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const browserTypeTool = tool<z.infer<typeof browserTypeInput>, z.infer<typeof browserTypeOutput>>({
    description:
        'Type text into an input field in the browser. Optionally press Enter after typing. Use BrowserScreenshot or BrowserEval first to identify input fields.',
    inputSchema: zodSchema(browserTypeInput),
    outputSchema: zodSchema(browserTypeOutput),
    execute: async ({ selector, text, pressEnter }) => {
        return browserManager.type(selector, text, pressEnter);
    },
});

// ---- BrowserScreenshot ----

const browserScreenshotInput = z.object({});

const browserScreenshotOutput = z.object({
    success: z.boolean(),
    image_base64: z.string().optional(),
    width: z.number().optional(),
    height: z.number().optional(),
    url: z.string().optional(),
    title: z.string().optional(),
    error: z.string().optional(),
});

export const browserScreenshotTool = tool<z.infer<typeof browserScreenshotInput>, z.infer<typeof browserScreenshotOutput>>({
    description:
        'Take a screenshot of the browser window. Returns a resized image for visual analysis. Use this to see what the page looks like, verify actions worked, or identify interactive elements.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserScreenshotOutput),
    execute: async () => {
        return browserManager.screenshot();
    },
    experimental_toToolResultContent: result => {
        if (result.success && result.image_base64) {
            return [
                {
                    type: 'text' as const,
                    text: `Browser screenshot (${result.width}x${result.height}) - ${result.title} (${result.url})`,
                },
                { type: 'image' as const, data: result.image_base64, mimeType: 'image/jpeg' as const },
            ];
        }
        return [{ type: 'text' as const, text: result.error || 'Screenshot failed' }];
    },
});

// ---- BrowserRead ----

const browserReadInput = z.object({});

const browserReadOutput = z.object({
    url: z.string(),
    title: z.string(),
    markdown: z.string(),
    truncated: z.boolean(),
});

export const browserReadTool = tool<z.infer<typeof browserReadInput>, z.infer<typeof browserReadOutput>>({
    description:
        'Read the current browser page content as markdown. Uses Mozilla Readability for article extraction with fallbacks. Good for understanding page content textually.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReadOutput),
    execute: async () => {
        return browserManager.readContent();
    },
});

// ---- BrowserBack ----

const browserBackInput = z.object({});

const browserBackOutput = z.object({
    success: z.boolean(),
    url: z.string(),
    title: z.string(),
});

export const browserBackTool = tool<z.infer<typeof browserBackInput>, z.infer<typeof browserBackOutput>>({
    description: 'Go back to the previous page in browser history. Returns success=false if there is no previous page.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserBackOutput),
    execute: async () => {
        return browserManager.goBack();
    },
});

// ---- BrowserForward ----

const browserForwardInput = z.object({});

const browserForwardOutput = z.object({
    success: z.boolean(),
    url: z.string(),
    title: z.string(),
});

export const browserForwardTool = tool<z.infer<typeof browserForwardInput>, z.infer<typeof browserForwardOutput>>({
    description: 'Go forward to the next page in browser history. Returns success=false if there is no next page.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserForwardOutput),
    execute: async () => {
        return browserManager.goForward();
    },
});

// ---- BrowserReload ----

const browserReloadInput = z.object({});

const browserReloadOutput = z.object({
    url: z.string(),
    title: z.string(),
});

export const browserReloadTool = tool<z.infer<typeof browserReloadInput>, z.infer<typeof browserReloadOutput>>({
    description: 'Reload the current browser page. Waits for the page to finish loading before returning.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReloadOutput),
    execute: async () => {
        return browserManager.reload();
    },
});

// ---- BrowserReadDom ----

const browserReadDomInput = z.object({});

const browserReadDomOutput = z.object({
    url: z.string(),
    title: z.string(),
    elements: z.string().describe('JSON array of interactive elements with tag, id, name, type, text, selector, etc.'),
});

export const browserReadDomTool = tool<z.infer<typeof browserReadDomInput>, z.infer<typeof browserReadDomOutput>>({
    description:
        "Read all interactive DOM elements on the current page (links, buttons, inputs, selects, textareas, etc.). Returns a JSON array with each element's tag, id, name, type, text, href, placeholder, aria-label, value, and a CSS selector hint. Use this to discover what you can click or type into before using BrowserClick or BrowserType.",
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReadDomOutput),
    execute: async () => {
        return browserManager.readDom();
    },
});

// ---- BrowserEval ----

const browserEvalInput = z.object({
    code: z.string().describe('JavaScript code to execute in the browser page context'),
});

const browserEvalOutput = z.object({
    result: z.string(),
    error: z.string().optional(),
});

export const browserEvalTool = tool<z.infer<typeof browserEvalInput>, z.infer<typeof browserEvalOutput>>({
    description:
        'Execute JavaScript code in the browser page context. Returns the stringified result. Use for advanced interactions like scrolling, extracting specific data, selecting dropdown options, or querying DOM elements.',
    inputSchema: zodSchema(browserEvalInput),
    outputSchema: zodSchema(browserEvalOutput),
    execute: async ({ code }) => {
        return browserManager.evaluate(code);
    },
});

// ---- BrowserClose ----

const browserCloseInput = z.object({});

const browserCloseOutput = z.object({
    closed: z.boolean(),
});

export const browserCloseTool = tool<z.infer<typeof browserCloseInput>, z.infer<typeof browserCloseOutput>>({
    description: 'Close the browser window. Call this when you are done browsing to clean up resources.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserCloseOutput),
    execute: async () => {
        browserManager.close();
        return { closed: true };
    },
});

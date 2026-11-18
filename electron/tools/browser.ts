import { tool, zodSchema, jsonSchema } from 'ai';
import { z } from 'zod';
import { imageNotLoadedNotice, modelCanSeeImages } from './toolHooks';
import { browserManager } from './browserManager';
import { tagNativeTool } from './nativeTool';

// ---- BrowserOpen ----

const browserOpenInput = z.object({
    url: z.string().url().describe('The URL to open in the browser'),
});

const browserOpenOutput = z.object({
    url: z.string(),
    title: z.string(),
});

export const browserOpenTool = tool({
    description:
        'Open a browser session and navigate to a URL. The page opens in your own tab of the sidebar browser so the user can watch you work (the sidebar opens on it; if the user is looking at another conversation, the tab loads in the background and a floating preview shows it). Without an app window it runs in a hidden window instead. The session persists across tool calls so you can interact with the page. For a local or private-network page, or to drive the page the user has open, load the browser skill and use alma iab instead.',
    inputSchema: zodSchema(browserOpenInput),
    outputSchema: zodSchema(browserOpenOutput),
    execute: async ({ url }) => {
        return browserManager.navigate(url);
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserOpenTool, 'BrowserOpen');

// ---- BrowserClick ----

const browserClickInput = z.object({
    selector: z.string().describe('CSS selector of the element to click'),
});

const browserClickOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const browserClickTool = tool({
    description:
        'Click an element in the browser by CSS selector. The element is scrolled into view before clicking. Use BrowserScreenshot or BrowserEval first to identify elements on the page.',
    inputSchema: zodSchema(browserClickInput),
    outputSchema: zodSchema(browserClickOutput),
    execute: async ({ selector }) => {
        return browserManager.click(selector);
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserClickTool, 'BrowserClick');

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

export const browserTypeTool = tool({
    description:
        'Type text into an input field in the browser. Optionally press Enter after typing. Use BrowserScreenshot or BrowserEval first to identify input fields.',
    inputSchema: zodSchema(browserTypeInput),
    outputSchema: zodSchema(browserTypeOutput),
    execute: async ({ selector, text, pressEnter }) => {
        return browserManager.type(selector, text, pressEnter);
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserTypeTool, 'BrowserType');

// ---- BrowserScreenshot ----

const browserScreenshotOutput = z.object({
    success: z.boolean(),
    image_base64: z.string().optional(),
    width: z.number().optional(),
    height: z.number().optional(),
    url: z.string().optional(),
    title: z.string().optional(),
    error: z.string().optional(),
});

export const browserScreenshotTool = tool({
    description:
        'Take a screenshot of the browser window. Returns a resized image for visual analysis. Use this to see what the page looks like, verify actions worked, or identify interactive elements.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserScreenshotOutput),
    execute: async () => {
        return browserManager.screenshot();
    },
    toModelOutput: ({ output: result }) => {
        // The vision gate's reason (toolHooks visionToolBlockReason) is the
        // output as a string: the model reads it, not "Screenshot failed".
        if (typeof result !== 'object' || result === null) {
            return { type: 'text' as const, value: typeof result === 'string' ? result : String(result ?? '') };
        }
        if (result.success && result.image_base64) {
            if (!modelCanSeeImages()) {
                return {
                    type: 'text' as const,
                    value: `Browser screenshot (${result.width}x${result.height}) - ${result.title} (${result.url})\n${imageNotLoadedNotice()}`,
                };
            }
            return {
                type: 'content' as const,
                value: [
                    {
                        type: 'text' as const,
                        text: `Browser screenshot (${result.width}x${result.height}) - ${result.title} (${result.url})`,
                    },
                    {
                        type: 'file' as const,
                        data: { type: 'data' as const, data: result.image_base64 },
                        // Electron captures JPEG; the native app's browser answers PNG.
                        mediaType: result.image_base64.startsWith('iVBOR') ? 'image/png' : 'image/jpeg',
                    },
                ],
            };
        }
        return { type: 'text' as const, value: result.error || 'Screenshot failed' };
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserScreenshotTool, 'BrowserScreenshot');

// ---- BrowserRead ----

const browserReadOutput = z.object({
    url: z.string(),
    title: z.string(),
    markdown: z.string(),
    truncated: z.boolean(),
});

export const browserReadTool = tool({
    description:
        'Read the current browser page content as markdown. Uses Mozilla Readability for article extraction with fallbacks. Good for understanding page content textually.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReadOutput),
    execute: async () => {
        return browserManager.readContent();
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserReadTool, 'BrowserRead');

// ---- BrowserBack ----

const browserBackOutput = z.object({
    success: z.boolean(),
    url: z.string(),
    title: z.string(),
});

export const browserBackTool = tool({
    description: 'Go back to the previous page in browser history. Returns success=false if there is no previous page.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserBackOutput),
    execute: async () => {
        return browserManager.goBack();
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserBackTool, 'BrowserBack');

// ---- BrowserForward ----

const browserForwardOutput = z.object({
    success: z.boolean(),
    url: z.string(),
    title: z.string(),
});

export const browserForwardTool = tool({
    description: 'Go forward to the next page in browser history. Returns success=false if there is no next page.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserForwardOutput),
    execute: async () => {
        return browserManager.goForward();
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserForwardTool, 'BrowserForward');

// ---- BrowserReload ----

const browserReloadOutput = z.object({
    url: z.string(),
    title: z.string(),
});

export const browserReloadTool = tool({
    description: 'Reload the current browser page. Waits for the page to finish loading before returning.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReloadOutput),
    execute: async () => {
        return browserManager.reload();
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserReloadTool, 'BrowserReload');

// ---- BrowserReadDom ----

const browserReadDomOutput = z.object({
    url: z.string(),
    title: z.string(),
    elements: z.string().describe('JSON array of interactive elements with tag, id, name, type, text, selector, etc.'),
});

export const browserReadDomTool = tool({
    description:
        "Read all interactive DOM elements on the current page (links, buttons, inputs, selects, textareas, etc.). Returns a JSON array with each element's tag, id, name, type, text, href, placeholder, aria-label, value, and a CSS selector hint. Use this to discover what you can click or type into before using BrowserClick or BrowserType.",
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserReadDomOutput),
    execute: async () => {
        return browserManager.readDom();
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserReadDomTool, 'BrowserReadDom');

// ---- BrowserEval ----

const browserEvalInput = z.object({
    code: z.string().describe('JavaScript code to execute in the browser page context'),
});

const browserEvalOutput = z.object({
    result: z.string(),
    error: z.string().optional(),
});

export const browserEvalTool = tool({
    description:
        'Execute JavaScript code in the browser page context. Returns the stringified result. Use for advanced interactions like scrolling, extracting specific data, selecting dropdown options, or querying DOM elements.',
    inputSchema: zodSchema(browserEvalInput),
    outputSchema: zodSchema(browserEvalOutput),
    execute: async ({ code }) => {
        return browserManager.evaluate(code);
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserEvalTool, 'BrowserEval');

// ---- BrowserClose ----

const browserCloseOutput = z.object({
    closed: z.boolean(),
});

export const browserCloseTool = tool({
    description: 'Close the browser window. Call this when you are done browsing to clean up resources.',
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(browserCloseOutput),
    execute: async () => {
        browserManager.close();
        return { closed: true };
    },
});
// go-bridge(turns): native_browser.go runs it in the native app's server.
tagNativeTool(browserCloseTool, 'BrowserClose');

import { tool, zodSchema, jsonSchema } from 'ai';
import { z } from 'zod';
import { execSync } from 'child_process';
import { writeFileSync, readFileSync, unlinkSync } from 'fs';
import { tmpdir } from 'os';
import { join } from 'path';
import { chromeRelayManager } from './chromeRelayManager';

// ---- ChromeRelayListTabs ----

const chromeRelayListTabsInput = z.object({});

const chromeRelayListTabsOutput = z.object({
    tabs: z.array(
        z.object({
            id: z.number(),
            url: z.string(),
            title: z.string(),
            active: z.boolean(),
        })
    ),
});

export const chromeRelayListTabsTool = tool<z.infer<typeof chromeRelayListTabsInput>, z.infer<typeof chromeRelayListTabsOutput>>({
    description:
        "List all open tabs in the user's real Chrome browser. Returns tab IDs, URLs, titles, and active state. Use this to discover which tabs are available before interacting with them.",
    inputSchema: jsonSchema({ type: 'object', properties: {}, required: [], additionalProperties: false }),
    outputSchema: zodSchema(chromeRelayListTabsOutput),
    execute: async () => {
        const tabs = await chromeRelayManager.listTabs();
        return { tabs };
    },
});

// ---- ChromeRelayNavigate ----

const chromeRelayNavigateInput = z.object({
    tabId: z.number().optional().describe('Tab ID to navigate. If omitted, creates a new tab.'),
    url: z.string().describe('URL to navigate to'),
});

const chromeRelayNavigateOutput = z.object({
    url: z.string(),
    title: z.string(),
    tabId: z.number(),
});

export const chromeRelayNavigateTool = tool<z.infer<typeof chromeRelayNavigateInput>, z.infer<typeof chromeRelayNavigateOutput>>({
    description:
        "Navigate a tab in the user's Chrome browser to a URL. If tabId is omitted, creates a new tab. Use ChromeRelayListTabs first to see available tabs.",
    inputSchema: zodSchema(chromeRelayNavigateInput),
    outputSchema: zodSchema(chromeRelayNavigateOutput),
    execute: async ({ tabId, url }) => {
        if (tabId === undefined) {
            const tab = await chromeRelayManager.createTab(url);
            return { url: tab.url, title: tab.title, tabId: tab.id };
        }
        const result = await chromeRelayManager.navigate(tabId, url);
        return { ...result, tabId };
    },
});

// ---- ChromeRelayClick ----

const chromeRelayClickInput = z.object({
    tabId: z.number().describe('Tab ID'),
    selector: z.string().describe('CSS selector of the element to click'),
});

const chromeRelayClickOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const chromeRelayClickTool = tool<z.infer<typeof chromeRelayClickInput>, z.infer<typeof chromeRelayClickOutput>>({
    description:
        'Click an element in a Chrome browser tab by CSS selector. The element is scrolled into view before clicking. Use ChromeRelayReadDom or ChromeRelayScreenshot first to identify elements.',
    inputSchema: zodSchema(chromeRelayClickInput),
    outputSchema: zodSchema(chromeRelayClickOutput),
    execute: async ({ tabId, selector }) => {
        return chromeRelayManager.click(tabId, selector);
    },
});

// ---- ChromeRelayType ----

const chromeRelayTypeInput = z.object({
    tabId: z.number().describe('Tab ID'),
    selector: z.string().describe('CSS selector of input element'),
    text: z.string().describe('Text to type'),
    pressEnter: z.boolean().optional().default(false).describe('Press Enter after typing'),
});

const chromeRelayTypeOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const chromeRelayTypeTool = tool<z.infer<typeof chromeRelayTypeInput>, z.infer<typeof chromeRelayTypeOutput>>({
    description: 'Type text into an input field in a Chrome browser tab. Optionally press Enter after typing.',
    inputSchema: zodSchema(chromeRelayTypeInput),
    outputSchema: zodSchema(chromeRelayTypeOutput),
    execute: async ({ tabId, selector, text, pressEnter }) => {
        return chromeRelayManager.type(tabId, selector, text, pressEnter);
    },
});

// ---- ChromeRelayScreenshot ----

/**
 * Maximum width for the image sent to the model context.
 * Raw Chrome screenshots can be very large (e.g. 2560px+ on Retina) and produce
 * base64 strings of 500KB-2MB+ that blow up the context window.
 * 1024px wide is enough for the model to read text and see UI elements (~50-150KB).
 */
const CHROME_SCREENSHOT_MAX_MODEL_WIDTH = 1024;

const chromeRelayScreenshotInput = z.object({
    tabId: z.number().optional().describe('Tab ID. If omitted, captures the active tab.'),
});

const chromeRelayScreenshotOutput = z.object({
    success: z.boolean(),
    image_base64: z.string().optional(),
    full_image_path: z.string().optional(),
    width: z.number().optional(),
    height: z.number().optional(),
    url: z.string().optional(),
    title: z.string().optional(),
    error: z.string().optional(),
});

export const chromeRelayScreenshotTool = tool<z.infer<typeof chromeRelayScreenshotInput>, z.infer<typeof chromeRelayScreenshotOutput>>({
    description:
        'Take a visual screenshot of a Chrome browser tab. Returns a resized preview for model context and saves full resolution to disk. Use this only when visual layout or images matter. For reading text content, use ChromeRelayRead instead.',
    inputSchema: zodSchema(chromeRelayScreenshotInput),
    execute: async ({ tabId }) => {
        const raw = await chromeRelayManager.screenshot(tabId);
        if (!raw.success || !raw.image_base64) {
            return { success: false, error: raw.error || 'Screenshot failed' };
        }

        const ts = Date.now();
        const fullFile = join(tmpdir(), `alma-chrome-screenshot-full-${ts}.jpg`);
        const thumbFile = join(tmpdir(), `alma-chrome-screenshot-thumb-${ts}.jpg`);

        try {
            // Decode base64 to file
            const buf = Buffer.from(raw.image_base64, 'base64');
            writeFileSync(fullFile, buf);

            // Get dimensions and resize using sips (macOS) or fallback
            let thumbBase64: string;
            const width = raw.width ?? 0;
            const height = raw.height ?? 0;

            if (width > CHROME_SCREENSHOT_MAX_MODEL_WIDTH && process.platform === 'darwin') {
                try {
                    execSync(
                        `/usr/bin/sips --resampleWidth ${CHROME_SCREENSHOT_MAX_MODEL_WIDTH} --setProperty formatOptions 60 ${fullFile} --out ${thumbFile} 2>/dev/null`,
                        { timeout: 10000 }
                    );
                    thumbBase64 = readFileSync(thumbFile).toString('base64');
                    try {
                        unlinkSync(thumbFile);
                    } catch {
                        /* ignore */
                    }
                } catch {
                    // Fallback: use original base64
                    thumbBase64 = raw.image_base64;
                }
            } else {
                thumbBase64 = raw.image_base64;
            }

            return {
                success: true,
                image_base64: thumbBase64,
                full_image_path: fullFile,
                width,
                height,
                url: raw.url,
                title: raw.title,
            };
        } catch (err) {
            return {
                success: false,
                error: err instanceof Error ? err.message : 'Failed to process screenshot',
            };
        }
    },
    experimental_toToolResultContent: result => {
        if (result.success && result.image_base64) {
            return [
                {
                    type: 'text' as const,
                    text: `Chrome tab screenshot (${result.width}x${result.height}, resized to ${CHROME_SCREENSHOT_MAX_MODEL_WIDTH}px wide for context) - ${result.title} (${result.url}). Full resolution saved at: ${result.full_image_path}`,
                },
                { type: 'image' as const, data: result.image_base64, mimeType: 'image/jpeg' as const },
            ];
        }
        return [{ type: 'text' as const, text: result.error || 'Screenshot failed' }];
    },
});

// ---- ChromeRelayRead ----

const chromeRelayReadInput = z.object({
    tabId: z.number().describe('Tab ID to read'),
});

const chromeRelayReadOutput = z.object({
    url: z.string(),
    title: z.string(),
    markdown: z.string(),
    truncated: z.boolean(),
});

export const chromeRelayReadTool = tool<z.infer<typeof chromeRelayReadInput>, z.infer<typeof chromeRelayReadOutput>>({
    description:
        'Read and extract text content from a Chrome browser tab as clean markdown. This is the PREFERRED tool for reading, summarizing, or understanding page content. Uses Mozilla Readability for clean article extraction. Prefer this over ChromeRelayScreenshot when the user wants to read or understand text content.',
    inputSchema: zodSchema(chromeRelayReadInput),
    outputSchema: zodSchema(chromeRelayReadOutput),
    execute: async ({ tabId }) => {
        return chromeRelayManager.readContent(tabId);
    },
});

// ---- ChromeRelayReadDom ----

const chromeRelayReadDomInput = z.object({
    tabId: z.number().describe('Tab ID to read'),
});

const chromeRelayReadDomOutput = z.object({
    url: z.string(),
    title: z.string(),
    elements: z.string().describe('Compact accessibility tree of interactive elements (one per line, format: ref role "name" [flags])'),
});

export const chromeRelayReadDomTool = tool<z.infer<typeof chromeRelayReadDomInput>, z.infer<typeof chromeRelayReadDomOutput>>({
    description:
        'Read all interactive DOM elements (links, buttons, inputs, selects, etc.) in a Chrome browser tab. Returns element details with CSS selector hints for use with ChromeRelayClick and ChromeRelayType.',
    inputSchema: zodSchema(chromeRelayReadDomInput),
    outputSchema: zodSchema(chromeRelayReadDomOutput),
    execute: async ({ tabId }) => {
        return chromeRelayManager.readDom(tabId);
    },
});

// ---- ChromeRelayEval ----

const chromeRelayEvalInput = z.object({
    tabId: z.number().describe('Tab ID'),
    code: z.string().describe('JavaScript code to execute in the page context'),
});

const chromeRelayEvalOutput = z.object({
    result: z.string(),
    error: z.string().optional(),
});

export const chromeRelayEvalTool = tool<z.infer<typeof chromeRelayEvalInput>, z.infer<typeof chromeRelayEvalOutput>>({
    description:
        "Execute JavaScript code in a Chrome browser tab's page context. Returns the stringified result. Use for advanced interactions like scrolling, extracting specific data, or querying DOM.",
    inputSchema: zodSchema(chromeRelayEvalInput),
    outputSchema: zodSchema(chromeRelayEvalOutput),
    execute: async ({ tabId, code }) => {
        return chromeRelayManager.evaluate(tabId, code);
    },
});

// ---- ChromeRelayScroll ----

const chromeRelayScrollInput = z.object({
    tabId: z.number().describe('Tab ID'),
    direction: z.enum(['up', 'down']).describe('Scroll direction'),
    amount: z.number().optional().default(500).describe('Scroll amount in pixels'),
});

const chromeRelayScrollOutput = z.object({
    success: z.boolean(),
});

export const chromeRelayScrollTool = tool<z.infer<typeof chromeRelayScrollInput>, z.infer<typeof chromeRelayScrollOutput>>({
    description: 'Scroll a Chrome browser tab up or down by a specified pixel amount.',
    inputSchema: zodSchema(chromeRelayScrollInput),
    outputSchema: zodSchema(chromeRelayScrollOutput),
    execute: async ({ tabId, direction, amount }) => {
        await chromeRelayManager.scroll(tabId, direction, amount);
        return { success: true };
    },
});

// ---- ChromeRelayUpload ----

const chromeRelayUploadInput = z.object({
    tabId: z.number().describe('Tab ID'),
    selector: z.string().optional().default('input[type="file"]').describe('CSS selector for the file input element'),
    filePath: z.string().describe('Absolute path to the file to upload'),
});

const chromeRelayUploadOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});

export const chromeRelayUploadTool = tool<z.infer<typeof chromeRelayUploadInput>, z.infer<typeof chromeRelayUploadOutput>>({
    description:
        'Upload a file to a file input element in a Chrome browser tab. Use this to attach images to tweets, Slack messages, etc. The file input is usually hidden — this tool finds it and sets the file directly via CDP.',
    inputSchema: zodSchema(chromeRelayUploadInput),
    outputSchema: zodSchema(chromeRelayUploadOutput),
    execute: async ({ tabId, selector, filePath }) => {
        return chromeRelayManager.uploadFile(tabId, selector, filePath);
    },
});

// ---- ChromeRelayBack ----

const chromeRelayBackInput = z.object({
    tabId: z.number().describe('Tab ID'),
});

const chromeRelayBackOutput = z.object({
    success: z.boolean(),
});

export const chromeRelayBackTool = tool<z.infer<typeof chromeRelayBackInput>, z.infer<typeof chromeRelayBackOutput>>({
    description: "Navigate back in a Chrome browser tab's history.",
    inputSchema: zodSchema(chromeRelayBackInput),
    outputSchema: zodSchema(chromeRelayBackOutput),
    execute: async ({ tabId }) => {
        await chromeRelayManager.goBack(tabId);
        return { success: true };
    },
});

// ---- ChromeRelayForward ----

const chromeRelayForwardInput = z.object({
    tabId: z.number().describe('Tab ID'),
});

const chromeRelayForwardOutput = z.object({
    success: z.boolean(),
});

export const chromeRelayForwardTool = tool<z.infer<typeof chromeRelayForwardInput>, z.infer<typeof chromeRelayForwardOutput>>({
    description: "Navigate forward in a Chrome browser tab's history.",
    inputSchema: zodSchema(chromeRelayForwardInput),
    outputSchema: zodSchema(chromeRelayForwardOutput),
    execute: async ({ tabId }) => {
        await chromeRelayManager.goForward(tabId);
        return { success: true };
    },
});

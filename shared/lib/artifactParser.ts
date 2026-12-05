import type { Artifact, ArtifactType } from '../types/artifact';

/**
 * Parsed artifact with position information
 */
interface ParsedArtifact extends Omit<Artifact, 'messageId'> {
    rawStart: number;
    rawEnd: number;
    /** Whether this artifact is still being streamed (incomplete) */
    isStreaming?: boolean;
}

/**
 * Simple LRU cache for artifact parsing results
 * Avoids expensive re-parsing when content hasn't changed
 */
const PARSE_CACHE_MAX_SIZE = 50;
const parseCache = new Map<string, { artifacts: Artifact[]; cleanText: string }>();

function getCacheKey(text: string, messageId: string, streaming: boolean): string {
    // Use text length + first/last chars + hash-like substring for quick key
    // This is faster than hashing the entire text
    const textKey = `${text.length}:${text.slice(0, 50)}:${text.slice(-50)}`;
    return `${messageId}:${streaming}:${textKey}`;
}

function getFromCache(key: string): { artifacts: Artifact[]; cleanText: string } | undefined {
    const result = parseCache.get(key);
    if (result) {
        // Move to end (most recently used)
        parseCache.delete(key);
        parseCache.set(key, result);
    }
    return result;
}

function setInCache(key: string, value: { artifacts: Artifact[]; cleanText: string }): void {
    // Evict oldest if at capacity
    if (parseCache.size >= PARSE_CACHE_MAX_SIZE) {
        const firstKey = parseCache.keys().next().value;
        if (firstKey) parseCache.delete(firstKey);
    }
    parseCache.set(key, value);
}

/**
 * Generate a stable artifact ID based on messageId and index
 * This ensures the same artifact gets the same ID during streaming updates
 */
function generateStableArtifactId(messageId: string, index: number): string {
    return `artifact-${messageId}-${index}`;
}

/**
 * Generate a temporary artifact ID (used during parsing, replaced later)
 */
function generateTempArtifactId(): string {
    return `temp-${Math.random().toString(36).slice(2, 9)}`;
}

/**
 * Detect artifact type from language identifier and content
 */
function detectArtifactType(language: string, content: string): ArtifactType | null {
    const lang = language.toLowerCase().trim();

    // Script/Bun detection - check first for explicit bun language
    if (lang === 'bun' || lang === 'script') {
        return 'script';
    }

    // Check for Bun-specific APIs in TypeScript/JavaScript code
    if (
        (lang === 'typescript' || lang === 'ts' || lang === 'javascript' || lang === 'js') &&
        (content.includes('Bun.') || (content.includes('import { ') && content.includes(' from "bun')))
    ) {
        return 'script';
    }

    // Mermaid detection
    if (lang === 'mermaid') {
        return 'mermaid';
    }

    // Check for mermaid content patterns
    if (content.trimStart().match(/^(graph|sequenceDiagram|classDiagram|flowchart|erDiagram|gantt|pie|gitGraph|mindmap|timeline|journey)/)) {
        return 'mermaid';
    }

    // SVG detection
    if (lang === 'svg' || (lang === 'xml' && content.includes('<svg'))) {
        return 'svg';
    }

    // HTML detection
    if (lang === 'html' || lang === 'htm') {
        return 'html';
    }

    // React/JSX detection
    if (lang === 'jsx' || lang === 'tsx') {
        // Check if it looks like a React component
        if (
            content.includes('export default') ||
            content.includes('export function') ||
            content.includes('export const') ||
            content.match(/function\s+\w+\s*\([^)]*\)\s*\{[\s\S]*return\s*\(?\s*</)
        ) {
            return 'react';
        }
    }

    return null;
}

/**
 * Extract title from artifact content or generate a default one
 */
function extractTitle(type: ArtifactType, language: string, content: string): string {
    // Try to extract component/function name for React
    if (type === 'react') {
        const match = content.match(/(?:export\s+(?:default\s+)?)?(?:function|const)\s+(\w+)/);
        if (match) {
            return match[1];
        }
    }

    // Try to extract title from HTML
    if (type === 'html') {
        const titleMatch = content.match(/<title>([^<]+)<\/title>/i);
        if (titleMatch) {
            return titleMatch[1];
        }
    }

    // Default titles by type
    const defaultTitles: Record<ArtifactType, string> = {
        code: `Code (${language || 'unknown'})`,
        html: 'HTML Preview',
        react: 'React Component',
        mermaid: 'Mermaid Diagram',
        svg: 'SVG Image',
        script: 'Bun Script',
    };

    return defaultTitles[type];
}

/**
 * Parse XML-style artifact tags: <artifact type="html" title="...">...</artifact>
 * Also detects incomplete (streaming) artifacts that don't have closing tags yet
 */
function parseXmlArtifacts(text: string, includeStreaming = false): ParsedArtifact[] {
    const artifacts: ParsedArtifact[] = [];

    // First, parse complete artifacts
    const completeRegex = /<artifact\s+(?:[^>]*?\s+)?type=["']([^"']+)["'](?:\s+[^>]*?\s+)?(?:title=["']([^"']+)["'])?[^>]*>([\s\S]*?)<\/artifact>/gi;

    let match;
    while ((match = completeRegex.exec(text)) !== null) {
        const type = match[1].toLowerCase() as ArtifactType;
        const title = match[2] || extractTitle(type, '', match[3]);
        const content = match[3].trim();

        if (['code', 'html', 'react', 'mermaid', 'svg', 'script'].includes(type)) {
            artifacts.push({
                id: generateTempArtifactId(),
                type,
                title,
                content,
                rawStart: match.index,
                rawEnd: match.index + match[0].length,
            });
        }
    }

    // If streaming mode, also detect incomplete artifacts (opened but not closed)
    if (includeStreaming) {
        // Match opening tag that doesn't have a corresponding closing tag
        const openingRegex = /<artifact\s+(?:[^>]*?\s+)?type=["']([^"']+)["'](?:\s+[^>]*?\s+)?(?:title=["']([^"']+)["'])?[^>]*>/gi;

        while ((match = openingRegex.exec(text)) !== null) {
            const openTagEnd = match.index + match[0].length;

            // Check if there's a closing tag after this opening tag
            const restOfText = text.slice(openTagEnd);
            const hasClosingTag = /<\/artifact>/i.test(restOfText);

            // Skip if this opening tag already has a closing tag (it was parsed above)
            if (hasClosingTag) continue;

            // Check if this position overlaps with any complete artifact
            const overlaps = artifacts.some(a => match!.index >= a.rawStart && match!.index < a.rawEnd);
            if (overlaps) continue;

            const type = match[1].toLowerCase() as ArtifactType;
            const title = match[2] || extractTitle(type, '', '');
            const content = restOfText.trim(); // Content is everything after opening tag

            if (['code', 'html', 'react', 'mermaid', 'svg', 'script'].includes(type)) {
                artifacts.push({
                    id: generateTempArtifactId(),
                    type,
                    title: title || `${type.charAt(0).toUpperCase() + type.slice(1)} (generating...)`,
                    content,
                    rawStart: match.index,
                    rawEnd: text.length, // End at the current end of text
                    isStreaming: true,
                });
            }
        }
    }

    return artifacts;
}

/**
 * Parse extended code blocks: ```artifact:html or ```artifact:react
 * Also detects incomplete (streaming) code blocks that don't have closing ``` yet
 */
function parseExtendedCodeBlocks(text: string, includeStreaming = false): ParsedArtifact[] {
    const artifacts: ParsedArtifact[] = [];

    // First, parse complete code blocks
    const completeRegex = /```artifact:(\w+)(?::([^\n]+))?\n([\s\S]*?)```/gi;

    let match;
    while ((match = completeRegex.exec(text)) !== null) {
        const type = match[1].toLowerCase() as ArtifactType;
        const customTitle = match[2]?.trim();
        const content = match[3].trim();

        if (['code', 'html', 'react', 'mermaid', 'svg', 'script'].includes(type)) {
            const title = customTitle || extractTitle(type, type, content);
            artifacts.push({
                id: generateTempArtifactId(),
                type,
                title,
                language: type === 'react' ? 'tsx' : type === 'script' ? 'typescript' : type,
                content,
                rawStart: match.index,
                rawEnd: match.index + match[0].length,
            });
        }
    }

    // If streaming mode, also detect incomplete code blocks
    if (includeStreaming) {
        // Match opening of artifact code block without closing ```
        const openingRegex = /```artifact:(\w+)(?::([^\n]+))?\n/gi;

        while ((match = openingRegex.exec(text)) !== null) {
            const openEnd = match.index + match[0].length;

            // Check if there's a closing ``` after this opening
            const restOfText = text.slice(openEnd);
            const closingMatch = restOfText.match(/^([\s\S]*?)```/);

            // Skip if we found a complete block (it was parsed above)
            if (closingMatch) continue;

            // Check if this position overlaps with any complete artifact
            const overlaps = artifacts.some(a => match!.index >= a.rawStart && match!.index < a.rawEnd);
            if (overlaps) continue;

            const type = match[1].toLowerCase() as ArtifactType;
            const customTitle = match[2]?.trim();
            const content = restOfText; // Everything after opening is content

            if (['code', 'html', 'react', 'mermaid', 'svg', 'script'].includes(type)) {
                const title = customTitle || `${type.charAt(0).toUpperCase() + type.slice(1)} (generating...)`;
                artifacts.push({
                    id: generateTempArtifactId(),
                    type,
                    title,
                    language: type === 'react' ? 'tsx' : type === 'script' ? 'typescript' : type,
                    content,
                    rawStart: match.index,
                    rawEnd: text.length,
                    isStreaming: true,
                });
            }
        }
    }

    return artifacts;
}

/**
 * Auto-detect artifacts from standard code blocks based on language and content
 * Also detects incomplete (streaming) code blocks that don't have closing ``` yet
 */
function autoDetectArtifacts(text: string, existingRanges: Array<{ start: number; end: number }>, includeStreaming = false): ParsedArtifact[] {
    const artifacts: ParsedArtifact[] = [];

    // First, parse complete code blocks
    const completeRegex = /```(\w*)\n([\s\S]*?)```/gi;

    let match;
    while ((match = completeRegex.exec(text)) !== null) {
        const start = match.index;
        const end = match.index + match[0].length;

        // Skip if this range overlaps with already parsed artifacts
        const overlaps = existingRanges.some(range => (start >= range.start && start < range.end) || (end > range.start && end <= range.end));

        if (overlaps) continue;

        const language = match[1] || '';
        const content = match[2].trim();

        if (!content) continue;

        const type = detectArtifactType(language, content);

        // Mermaid renders INLINE inside the assistant message (see MermaidBlock in
        // async-code-block), not as an extracted artifact card — so leave its fenced
        // block in the text for the markdown layer instead of pulling it into a card.
        if (type && type !== 'mermaid') {
            artifacts.push({
                id: generateTempArtifactId(),
                type,
                title: extractTitle(type, language, content),
                language: language || undefined,
                content,
                rawStart: start,
                rawEnd: end,
            });
        }
    }

    // If streaming mode, also detect incomplete code blocks
    if (includeStreaming) {
        // Match opening of code block without closing ```
        const openingRegex = /```(\w+)\n/gi;

        while ((match = openingRegex.exec(text)) !== null) {
            const start = match.index;
            const openEnd = match.index + match[0].length;

            // Check if there's a closing ``` after this opening
            const restOfText = text.slice(openEnd);
            const closingMatch = restOfText.match(/^([\s\S]*?)```/);

            // Skip if we found a complete block (it was parsed above)
            if (closingMatch) continue;

            // Skip if this range overlaps with existing ranges or already detected artifacts
            const allRanges = [...existingRanges, ...artifacts.map(a => ({ start: a.rawStart, end: a.rawEnd }))];
            const overlaps = allRanges.some(range => start >= range.start && start < range.end);
            if (overlaps) continue;

            const language = match[1] || '';
            const content = restOfText; // Everything after opening is content

            // For streaming, we try to detect type even with partial content
            const type = detectArtifactType(language, content);

            // Mermaid renders inline (not as an artifact card) — keep it in the text.
            if (type && type !== 'mermaid') {
                artifacts.push({
                    id: generateTempArtifactId(),
                    type,
                    title: `${type.charAt(0).toUpperCase() + type.slice(1)} (generating...)`,
                    language: language || undefined,
                    content,
                    rawStart: start,
                    rawEnd: text.length,
                    isStreaming: true,
                });
            }
        }
    }

    return artifacts;
}

/**
 * Parse all artifacts from text content
 * Returns artifacts sorted by their position in the text
 * @param text - The text content to parse
 * @param messageId - The message ID to associate with artifacts
 * @param streaming - If true, also detect incomplete artifacts that are still being generated
 */
export function parseArtifacts(text: string, messageId: string, streaming = false): Artifact[] {
    // Parse XML-style artifacts first
    const xmlArtifacts = parseXmlArtifacts(text, streaming);

    // Parse extended code blocks
    const extendedArtifacts = parseExtendedCodeBlocks(text, streaming);

    // Collect ranges that are already parsed
    const existingRanges = [...xmlArtifacts, ...extendedArtifacts].map(a => ({
        start: a.rawStart,
        end: a.rawEnd,
    }));

    // Auto-detect from standard code blocks
    const autoDetectedArtifacts = autoDetectArtifacts(text, existingRanges, streaming);

    // Combine all artifacts and sort by position
    const allParsed = [...xmlArtifacts, ...extendedArtifacts, ...autoDetectedArtifacts].sort((a, b) => a.rawStart - b.rawStart);

    // Assign stable IDs based on messageId and position index
    allParsed.forEach((artifact, index) => {
        artifact.id = generateStableArtifactId(messageId, index);
    });

    // Convert to Artifact type (add messageId, remove position info)
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    return allParsed.map(({ rawStart, rawEnd, ...artifact }) => ({
        ...artifact,
        messageId,
    }));
}

/**
 * Artifact placeholder marker format: <!--artifact:id-->
 * This is used to mark where artifacts should be rendered in the text
 */
export const ARTIFACT_PLACEHOLDER_REGEX = /<!--artifact:([a-zA-Z0-9-]+)-->/g;

/**
 * Parse artifacts and return both artifacts and text with placeholders (artifact content replaced with markers)
 * @param text - The text content to parse
 * @param messageId - The message ID to associate with artifacts
 * @param streaming - If true, also detect incomplete artifacts that are still being generated
 */
export function parseArtifactsWithCleanText(text: string, messageId: string, streaming = false): { artifacts: Artifact[]; cleanText: string } {
    // Check cache first to avoid expensive re-parsing
    const cacheKey = getCacheKey(text, messageId, streaming);
    const cached = getFromCache(cacheKey);
    if (cached) {
        return cached;
    }

    const start = performance.now();

    // Parse XML-style artifacts first
    const xmlArtifacts = parseXmlArtifacts(text, streaming);

    // Parse extended code blocks
    const extendedArtifacts = parseExtendedCodeBlocks(text, streaming);

    // Collect ranges that are already parsed
    const existingRanges = [...xmlArtifacts, ...extendedArtifacts].map(a => ({
        start: a.rawStart,
        end: a.rawEnd,
    }));

    // Auto-detect from standard code blocks
    const autoDetectedArtifacts = autoDetectArtifacts(text, existingRanges, streaming);

    // Combine all artifacts and sort by position (ascending) to assign stable IDs
    const allParsed = [...xmlArtifacts, ...extendedArtifacts, ...autoDetectedArtifacts].sort((a, b) => a.rawStart - b.rawStart);

    // Assign stable IDs based on messageId and position index
    // This ensures the same artifact gets the same ID during streaming updates
    allParsed.forEach((artifact, index) => {
        artifact.id = generateStableArtifactId(messageId, index);
    });

    // Sort by position descending for replacement (from end to start to preserve indices)
    allParsed.sort((a, b) => b.rawStart - a.rawStart);

    // Replace artifact content with placeholders
    let cleanText = text;
    for (const artifact of allParsed) {
        const placeholder = `<!--artifact:${artifact.id}-->`;
        cleanText = cleanText.slice(0, artifact.rawStart) + placeholder + cleanText.slice(artifact.rawEnd);
    }

    // Handle any remaining <artifact> tags that weren't parsed (edge cases)
    // This prevents React "unrecognized tag" warnings
    if (streaming) {
        // In streaming mode, hide incomplete artifact tags at the end of text
        // This handles cases like "<artifact" or "<artifact type="html" (tag not yet closed)
        cleanText = cleanText.replace(/<artifact[^>]*$/i, '');
    }
    // Escape any complete but unparsed artifact tags (shouldn't happen but just in case)
    cleanText = cleanText.replace(/<artifact(\s|>)/gi, '&lt;artifact$1');
    cleanText = cleanText.replace(/<\/artifact>/gi, '&lt;/artifact&gt;');

    // Remove horizontal rule separators (---) that appear before or after artifact placeholders
    // AI often generates these separators around artifacts, which render as ugly <hr> elements
    cleanText = cleanText.replace(/\n---\n+(<!--artifact:[a-zA-Z0-9-]+-->)/g, '\n$1');
    cleanText = cleanText.replace(/(<!--artifact:[a-zA-Z0-9-]+-->)\n+---\n/g, '$1\n');

    // Clean up multiple consecutive newlines around placeholders
    cleanText = cleanText.replace(/\n{3,}/g, '\n\n').trim();

    // Sort artifacts by position for return (ascending)
    allParsed.sort((a, b) => a.rawStart - b.rawStart);

    // Convert to Artifact type (add messageId, remove position info)
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const artifacts = allParsed.map(({ rawStart, rawEnd, ...artifact }) => ({
        ...artifact,
        messageId,
    }));

    const result = { artifacts, cleanText };

    const duration = performance.now() - start;
    if (duration > 10) {
        console.warn(`[ArtifactParser] Parse took ${duration.toFixed(0)}ms for ${text.length} chars, found ${artifacts.length} artifacts`);
    }

    // Cache the result for future calls with same content
    setInCache(cacheKey, result);

    return result;
}

/**
 * Check if text contains any artifacts
 */
export function hasArtifacts(text: string): boolean {
    // Quick check for XML artifacts
    if (/<artifact\s+/i.test(text)) {
        return true;
    }

    // Quick check for extended code blocks
    if (/```artifact:/i.test(text)) {
        return true;
    }

    // Check for auto-detectable patterns
    const codeBlockMatch = text.match(/```(\w*)\n/);
    if (codeBlockMatch) {
        const lang = codeBlockMatch[1]?.toLowerCase();
        // Note: 'mermaid' is intentionally excluded — it renders inline in the message,
        // not as an extracted artifact, so it should not trigger artifact parsing.
        if (lang && ['svg', 'html', 'htm', 'jsx', 'tsx', 'bun', 'script'].includes(lang)) {
            return true;
        }
    }

    return false;
}

/**
 * Get the display language for syntax highlighting
 */
export function getDisplayLanguage(artifact: Artifact): string {
    if (artifact.language) {
        return artifact.language;
    }

    const typeToLanguage: Record<ArtifactType, string> = {
        code: 'text',
        html: 'html',
        react: 'tsx',
        mermaid: 'text',
        svg: 'xml',
        script: 'typescript',
    };

    return typeToLanguage[artifact.type];
}

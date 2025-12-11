/**
 * Text tokenizer for FTS indexing and search.
 * Uses jieba-wasm for Chinese segmentation with fallback for other languages.
 */

import { cut } from 'jieba-wasm';

// Regex to detect CJK characters (Chinese, Japanese, Korean)
const CJK_REGEX = /[\u4e00-\u9fff\u3400-\u4dbf\u3040-\u309f\u30a0-\u30ff\uac00-\ud7af]/;

// Regex to match CJK character sequences
const CJK_SEQUENCE_REGEX = /([\u4e00-\u9fff\u3400-\u4dbf\u3040-\u309f\u30a0-\u30ff\uac00-\ud7af]+)/g;

/**
 * Check if text contains CJK characters
 */
export function containsCJK(text: string): boolean {
    return CJK_REGEX.test(text);
}

/**
 * Tokenize text for FTS indexing.
 * - CJK text is segmented using jieba
 * - Non-CJK text is kept as-is (FTS5 default tokenizer handles it)
 * - Mixed text is processed segment by segment
 *
 * @param text The text to tokenize
 * @returns Tokenized text with spaces between tokens
 */
export function tokenizeForIndex(text: string): string {
    if (!text || !containsCJK(text)) {
        return text;
    }

    // Process text segment by segment
    // Split by CJK sequences, process CJK parts with jieba, keep others as-is
    const result: string[] = [];
    let lastIndex = 0;

    for (const match of text.matchAll(CJK_SEQUENCE_REGEX)) {
        // Add non-CJK text before this match
        if (match.index! > lastIndex) {
            result.push(text.slice(lastIndex, match.index));
        }

        // Segment CJK text with jieba
        const cjkText = match[0];
        const segments = cut(cjkText, true); // true = use HMM for better accuracy
        result.push(segments.join(' '));

        lastIndex = match.index! + match[0].length;
    }

    // Add remaining non-CJK text
    if (lastIndex < text.length) {
        result.push(text.slice(lastIndex));
    }

    return result.join(' ');
}

/**
 * Tokenize search query for FTS matching.
 * Same logic as tokenizeForIndex to ensure consistency.
 *
 * @param query The search query
 * @returns Tokenized query suitable for FTS MATCH
 */
export function tokenizeForSearch(query: string): string {
    return tokenizeForIndex(query);
}

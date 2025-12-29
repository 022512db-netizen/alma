import { atom } from 'jotai';

export interface FileQuote {
    filePath: string;
    content: string;
    startLine?: number;
    endLine?: number;
}

export const fileQuoteAtom = atom<FileQuote | null>(null);

// Helper function to format quote content for submission
export function formatQuoteForSubmission(quote: FileQuote, userText: string): string {
    const startLine = quote.startLine ?? 1;
    const endLine = quote.endLine ?? startLine;
    return `<quote><file_path>${quote.filePath}</file_path><start_line>${startLine}</start_line><end_line>${endLine}</end_line><content>${quote.content}</content></quote>${userText}`;
}

export interface ParsedQuote {
    filePath: string;
    content: string;
    startLine: number;
    endLine: number;
}

// Parse quote from message text
export function parseQuoteFromText(text: string): { quote: ParsedQuote | null; remainingText: string } {
    const quoteRegex =
        /^<quote><file_path>([\s\S]*?)<\/file_path><start_line>(\d+)<\/start_line><end_line>(\d+)<\/end_line><content>([\s\S]*?)<\/content><\/quote>/;
    const match = text.match(quoteRegex);

    if (match) {
        return {
            quote: {
                filePath: match[1],
                startLine: parseInt(match[2], 10),
                endLine: parseInt(match[3], 10),
                content: match[4],
            },
            remainingText: text.slice(match[0].length).trim(),
        };
    }

    // Try legacy format without line numbers for backwards compatibility
    const legacyRegex = /^<quote><file_path>([\s\S]*?)<\/file_path><content>([\s\S]*?)<\/content><\/quote>/;
    const legacyMatch = text.match(legacyRegex);

    if (legacyMatch) {
        return {
            quote: {
                filePath: legacyMatch[1],
                startLine: 1,
                endLine: 1,
                content: legacyMatch[2],
            },
            remainingText: text.slice(legacyMatch[0].length).trim(),
        };
    }

    return { quote: null, remainingText: text };
}

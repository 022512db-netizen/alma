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
    return `<quote><file_path>${quote.filePath}</file_path><content>${quote.content}</content></quote>${userText}`;
}

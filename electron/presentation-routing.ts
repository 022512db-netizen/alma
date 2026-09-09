const PRESENTATION_WORD = /(?:\bpptx?\b|\bpower\s*point\b|\bpresentation\b|\bslide\s*deck\b|\bslides\b|演示文稿|幻灯片|课件)/iu;
const PRESENTATION_FILE = /\.pptx?(?:\b|$)/iu;
const CREATE_OR_EDIT = /(?:生成|制作|创建|新建|改写|修改|编辑|优化|美化|做(?:一份|个)?|create|generate|make|build|edit|revise|redesign)/iu;
const REPORT_KIND = /(?:路演|汇报(?:材料)?|pitch\s*deck|keynote)/iu;
const PRESENTATION_MIME = /application\/(?:vnd\.(?:openxmlformats-officedocument\.presentationml\.presentation|ms-powerpoint)|mspowerpoint)/iu;

function containsPresentationAttachment(value: unknown, depth = 0): boolean {
    if (depth > 5 || value == null) return false;
    if (typeof value === 'string') return PRESENTATION_FILE.test(value) || PRESENTATION_MIME.test(value);
    if (Array.isArray(value)) return value.some(item => containsPresentationAttachment(item, depth + 1));
    if (typeof value !== 'object') return false;
    return Object.entries(value as Record<string, unknown>).some(([key, child]) => {
        if (/^(?:name|filename|fileName|path|mime|mimeType|mediaType)$/i.test(key) && typeof child === 'string') {
            return PRESENTATION_FILE.test(child) || PRESENTATION_MIME.test(child);
        }
        return containsPresentationAttachment(child, depth + 1);
    });
}

export function shouldEnablePresentationSkill(userText: string, messageParts?: unknown): boolean {
    const text = userText.trim();
    if (PRESENTATION_WORD.test(text) || PRESENTATION_FILE.test(text)) return true;
    if (CREATE_OR_EDIT.test(text) && REPORT_KIND.test(text)) return true;
    return containsPresentationAttachment(messageParts);
}

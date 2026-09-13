export interface BridgeDeltaPart {
    type?: string;
    text?: string;
    toolName?: string;
    toolInvocation?: { toolName?: string };
}

export interface BridgeMessageDelta {
    type?: string;
    partType?: string;
    text?: string;
    textDelta?: string;
    part?: BridgeDeltaPart;
}

export function isBridgeRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Decode delivery fields without coercing malformed text into chat output. */
export function toBridgeMessageDelta(value: unknown): BridgeMessageDelta | null {
    if (!isBridgeRecord(value)) return null;
    const part = isBridgeRecord(value.part) ? value.part : undefined;
    const toolInvocation = part && isBridgeRecord(part.toolInvocation) ? part.toolInvocation : undefined;
    return {
        type: typeof value.type === 'string' ? value.type : undefined,
        partType: typeof value.partType === 'string' ? value.partType : undefined,
        text: typeof value.text === 'string' ? value.text : undefined,
        textDelta: typeof value.textDelta === 'string' ? value.textDelta : undefined,
        part: part
            ? {
                  type: typeof part.type === 'string' ? part.type : undefined,
                  text: typeof part.text === 'string' ? part.text : undefined,
                  toolName: typeof part.toolName === 'string' ? part.toolName : undefined,
                  toolInvocation: toolInvocation ? { toolName: typeof toolInvocation.toolName === 'string' ? toolInvocation.toolName : undefined } : undefined,
              }
            : undefined,
    };
}

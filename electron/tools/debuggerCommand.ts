import { withOperationTimeout } from './operationTimeout';

export const IAB_CDP_TIMEOUT_MS = 20_000;

export interface DebuggerCommandTransport {
    sendCommand(method: string, commandParams?: Record<string, unknown>): Promise<unknown>;
}

export function sendDebuggerCommandWithTimeout(
    debuggerTransport: DebuggerCommandTransport,
    method: string,
    params: Record<string, unknown> = {},
    timeoutMs = IAB_CDP_TIMEOUT_MS
): Promise<unknown> {
    return withOperationTimeout(debuggerTransport.sendCommand(method, params), timeoutMs, `In-app browser ${method}`);
}

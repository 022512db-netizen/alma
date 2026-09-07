export class OperationTimeoutError extends Error {
    constructor(label: string, timeoutMs: number) {
        super(`${label} timed out after ${timeoutMs}ms`);
        this.name = 'OperationTimeoutError';
    }
}

export function withOperationTimeout<T>(promise: PromiseLike<T>, timeoutMs: number, label: string, onTimeout?: () => void): Promise<T> {
    return new Promise<T>((resolve, reject) => {
        let settled = false;
        const timer = setTimeout(() => {
            if (settled) return;
            settled = true;
            try {
                onTimeout?.();
            } finally {
                reject(new OperationTimeoutError(label, timeoutMs));
            }
        }, timeoutMs);

        Promise.resolve(promise).then(
            value => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                resolve(value);
            },
            error => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                reject(error);
            }
        );
    });
}

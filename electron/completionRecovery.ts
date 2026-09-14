export interface CompletionStop {
    aborted: boolean;
    finishReason?: string;
    calledOtherTools: boolean;
    calledCompletion: boolean;
    hasFinalAnswer: boolean;
}

// A prepareStep reminder is not a stopped-stream recovery attempt. Sharing a
// budget lets three ordinary tool steps exhaust recovery before it can run.
export class CompletionRecovery {
    private reminders = 0;
    private retries = 0;
    constructor(private readonly limit = 3) {}

    takeStepReminder(): boolean {
        if (this.reminders >= this.limit) return false;
        this.reminders++;
        return true;
    }

    shouldRetry(stop: CompletionStop): boolean {
        return (
            !stop.aborted &&
            stop.finishReason !== 'error' &&
            stop.finishReason !== 'content-filter' &&
            stop.calledOtherTools &&
            !stop.calledCompletion &&
            !stop.hasFinalAnswer &&
            this.retries < this.limit
        );
    }

    startRetry(): number {
        return ++this.retries;
    }

    get retryCount(): number {
        return this.retries;
    }
}

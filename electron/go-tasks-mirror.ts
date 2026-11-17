/**
 * go-bridge(tasks): the Go server keeps a copy of taskManager's records
 * (server-go/internal/tasks): the /api/agents, refs and threads routes and
 * the TaskOutput tool read it there. This process still runs the subagents
 * and owns tasks.json; it pushes a snapshot, then every change in order.
 *
 * Wire: POST /__alma_go/tasks/mirror {snapshot?, records:[{id, text,
 * listText, running}]}. A record's texts are JSON.stringify's, with and
 * without its in-memory messages (getTask / listTasks).
 */
import { getTask, isTaskAgentRunning, listTasks, onTaskRecordChange } from './tools/taskManager';

type Post = (body: unknown) => Promise<unknown>;

/** How long a change to a task's log entries alone may wait to be sent. */
const MESSAGES_COALESCE_MS = 250;

let active = false;

export function goTasksMirrorOn(): boolean {
    return active;
}

function recordOf(id: string): { id: string; text: string; listText: string; running: boolean } | null {
    const task = getTask(id);
    if (!task) return null;
    const { messages: _messages, ...rest } = task;
    return { id, text: JSON.stringify(task), listText: JSON.stringify(rest), running: isTaskAgentRunning(id) };
}

/**
 * Starts the pushes. `post` sends one body; failures are logged and the next
 * push carries the records' current state again, so a lost one heals.
 */
export function startGoTasksMirror(post: Post): void {
    const pending = new Set<string>();
    let failed = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let immediate = false;
    let chain: Promise<void> = Promise.resolve();

    const send = (body: unknown) => {
        chain = chain.then(async () => {
            try {
                await post(body);
            } catch (err) {
                if (!failed) console.warn('[GoTasksMirror] push failed:', err);
                failed = true;
            }
        });
    };
    const flush = () => {
        if (timer) clearTimeout(timer);
        timer = null;
        immediate = false;
        if (failed) {
            // A lost push: send everything again as a snapshot.
            failed = false;
            pending.clear();
            send(snapshot());
            return;
        }
        const records = [...pending].map(recordOf).filter(r => r !== null);
        pending.clear();
        if (records.length) send({ records });
    };
    const snapshot = () => ({
        snapshot: true,
        records: listTasks()
            .map(t => recordOf(t.id))
            .filter(r => r !== null),
    });

    onTaskRecordChange((id, messagesOnly) => {
        pending.add(id);
        if (!messagesOnly) {
            if (!immediate) {
                immediate = true;
                queueMicrotask(flush);
            }
        } else if (!timer && !immediate) {
            timer = setTimeout(flush, MESSAGES_COALESCE_MS);
        }
    });
    send(snapshot());
    active = true;
}

/** Stops the pushes (tests). */
export function stopGoTasksMirror(): void {
    onTaskRecordChange(null);
    active = false;
}

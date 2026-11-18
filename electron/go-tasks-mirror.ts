/**
 * go-bridge(tasks): the Go server keeps a copy of taskManager's records
 * (server-go/internal/tasks): the /api/agents, refs and threads routes and
 * the TaskOutput tool read it there. This process still runs the subagents;
 * it pushes a snapshot, then every change in order.
 *
 * Wire: POST /__alma_go/tasks/mirror {snapshot?, records:[{id, text,
 * listText, running}], persist?, logs?:[{id, line}]}. A record's texts are
 * JSON.stringify's, with and without its in-memory messages (getTask /
 * listTasks). When the Go server set ALMA_GO_TASKS_STORE=1 it also writes
 * tasks.json (`persist`, from its copy after this push) and appends the log
 * lines to logs/<id>.jsonl; a push that fails is written here instead, and
 * from then on this process writes them itself.
 */
import { appendTaskLogLocally, getTask, isTaskAgentRunning, listTasks, onTaskRecordChange, persistTasksLocally, setTaskPersistence } from './tools/taskManager';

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
export function startGoTasksMirror(post: Post, opts: { store?: boolean } = {}): void {
    const pending = new Set<string>();
    let store = opts.store === true;
    let persist = false;
    let logs: Array<{ id: string; line: string }> = [];
    let failed = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let immediate = false;
    let chain: Promise<void> = Promise.resolve();

    type Body = { records: unknown[]; snapshot?: true; persist?: true; logs?: Array<{ id: string; line: string }> };
    const writeLocally = (b: Body) => {
        for (const l of b.logs ?? []) appendTaskLogLocally(l.id, l.line);
        persistTasksLocally();
    };
    const send = (body: Body) => {
        chain = chain.then(async () => {
            let local = false;
            if (!store && (body.persist || body.logs)) {
                // Queued before Go's writes stopped: written here.
                const { persist: _p, logs: _l, ...rest } = body;
                writeLocally(body);
                if (!rest.snapshot && !rest.records.length) return;
                body = rest;
                local = true;
            }
            try {
                await post(body);
            } catch (err) {
                if (!failed) console.warn('[GoTasksMirror] push failed:', err);
                failed = true;
                if (local || !(body.persist || body.logs)) return;
                // Go did not write this push: write it here, and keep writing here.
                if (store) {
                    store = false;
                    setTaskPersistence(null);
                    console.warn('[GoTasksMirror] writing tasks.json and the task logs locally from now on');
                }
                writeLocally(body);
            }
        });
    };
    const flush = () => {
        if (timer) clearTimeout(timer);
        timer = null;
        immediate = false;
        const extra: { persist?: true; logs?: typeof logs } = {};
        if (persist) extra.persist = true;
        if (logs.length) extra.logs = logs;
        persist = false;
        logs = [];
        if (failed) {
            // A lost push: send everything again as a snapshot.
            failed = false;
            pending.clear();
            send({ ...snapshot(), ...extra });
            return;
        }
        const records = [...pending].map(recordOf).filter(r => r !== null);
        pending.clear();
        if (records.length || extra.persist || extra.logs) send({ records, ...extra });
    };
    const flushSoon = () => {
        if (!immediate) {
            immediate = true;
            queueMicrotask(flush);
        }
    };
    const snapshot = () => ({
        snapshot: true as const,
        records: listTasks()
            .map(t => recordOf(t.id))
            .filter(r => r !== null),
    });

    onTaskRecordChange((id, messagesOnly) => {
        pending.add(id);
        if (!messagesOnly) {
            flushSoon();
        } else if (!timer && !immediate) {
            timer = setTimeout(flush, MESSAGES_COALESCE_MS);
        }
    });
    if (store) {
        setTaskPersistence({
            persist() {
                persist = true;
                flushSoon();
            },
            log(id, line) {
                logs.push({ id, line });
                if (!timer && !immediate) timer = setTimeout(flush, MESSAGES_COALESCE_MS);
            },
        });
    }
    send(snapshot());
    active = true;
}

/** Stops the pushes (tests). */
export function stopGoTasksMirror(): void {
    onTaskRecordChange(null);
    setTaskPersistence(null);
    active = false;
}

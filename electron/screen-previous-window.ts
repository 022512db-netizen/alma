/**
 * "Back to the previous window" for the phone's window orb: of the
 * computer's windows, front to back, the first one of another app than the
 * front one (the app the focus was in before it, as ⌘Tab's first press goes
 * back to). Pressed again, it goes back the other way.
 */
export interface PreviousWindowRow {
    id: number;
    pid: number;
    focused?: boolean;
}

export function previousWindow<T extends PreviousWindowRow>(rows: readonly T[]): T | undefined {
    if (rows.length === 0) return undefined;
    const front = rows.find(r => r.focused) ?? rows[0];
    return rows.find(r => r.pid !== front.pid && r.id !== front.id);
}

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { MINESWEEPER_CELL, MINESWEEPER_LEVELS, W98, type MinesweeperLevel } from './minesweeperLevels';
import { FaceIcon, FlagIcon, MineIcon, SevenSegment, WrongFlagIcon, type FaceMood } from './minesweeperSprites';
import { NewRecordDialog } from './minesweeperDialogs';
import { useBestTimes } from './minesweeperScores';

/**
 * Minesweeper, for the retro-Windows themes.
 *
 * Styling consumes the theme's own bevel tokens (--w98-border-raised /
 * -sunken / -field) as inline styles rather than new classes: the game only
 * ever renders under a retro theme, and inline styles cannot be silently
 * overridden by a global rule the way utility classes can.
 */

type Level = MinesweeperLevel;

const LEVELS = MINESWEEPER_LEVELS;
const CELL = MINESWEEPER_CELL;

/** WinMine's palette, in its original order. */
const NUMBER_COLORS = ['', '#0000ff', '#008000', '#ff0000', '#000080', '#800000', '#008080', '#000000', '#808080'];

type Cell = {
    mine: boolean;
    revealed: boolean;
    flagged: boolean;
    adjacent: number;
    /** The mine the player actually detonated, drawn on a red field. */
    detonated: boolean;
    /** A flag that turned out to be wrong, crossed out after the loss. */
    wrongFlag?: boolean;
};

type Status = 'ready' | 'playing' | 'won' | 'lost';

const makeBoard = (cols: number, rows: number): Cell[] =>
    Array.from({ length: cols * rows }, () => ({ mine: false, revealed: false, flagged: false, adjacent: 0, detonated: false }));

const neighborsOf = (index: number, cols: number, rows: number): number[] => {
    const x = index % cols;
    const y = Math.floor(index / cols);
    const out: number[] = [];
    for (let dy = -1; dy <= 1; dy++) {
        for (let dx = -1; dx <= 1; dx++) {
            if (dx === 0 && dy === 0) continue;
            const nx = x + dx;
            const ny = y + dy;
            if (nx < 0 || ny < 0 || nx >= cols || ny >= rows) continue;
            out.push(ny * cols + nx);
        }
    }
    return out;
};

/**
 * Mines are laid after the first click, with that square excluded — the
 * original's promise that your opening move never kills you. It excludes only
 * the clicked square, not its neighbours, so first clicks still land on
 * numbers as often as they did in 1998.
 */
const layMines = (board: Cell[], cols: number, rows: number, mines: number, safeIndex: number): Cell[] => {
    const next = board.map(c => ({ ...c }));
    const candidates: number[] = [];
    for (let i = 0; i < next.length; i++) if (i !== safeIndex) candidates.push(i);

    for (let i = candidates.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [candidates[i], candidates[j]] = [candidates[j], candidates[i]];
    }
    for (const idx of candidates.slice(0, mines)) next[idx].mine = true;

    for (let i = 0; i < next.length; i++) {
        next[i].adjacent = next[i].mine ? 0 : neighborsOf(i, cols, rows).filter(n => next[n].mine).length;
    }
    return next;
};

/** Iterative flood fill — expert is 480 squares, and recursion on a wide open board is a stack you do not need. */
const revealFrom = (board: Cell[], start: number, cols: number, rows: number): Cell[] => {
    const next = board.map(c => ({ ...c }));
    const queue = [start];
    const seen = new Set<number>();

    while (queue.length > 0) {
        const idx = queue.pop() as number;
        if (seen.has(idx)) continue;
        seen.add(idx);

        const cell = next[idx];
        if (cell.revealed || cell.flagged) continue;
        cell.revealed = true;
        if (cell.adjacent === 0 && !cell.mine) {
            for (const n of neighborsOf(idx, cols, rows)) if (!next[n].revealed && !next[n].flagged) queue.push(n);
        }
    }
    return next;
};

const isCleared = (board: Cell[]): boolean => board.every(c => c.revealed || c.mine);

/** Three digits on black, the way the counters always read. */
function Counter({ value }: { value: number }) {
    const clamped = Math.max(-99, Math.min(999, value));
    const text = clamped < 0 ? `-${String(Math.abs(clamped)).padStart(2, '0')}` : String(clamped).padStart(3, '0');
    return (
        <div style={{ boxShadow: W98.field, padding: 1 }}>
            <SevenSegment text={text} />
        </div>
    );
}

export function Minesweeper({ onLevelChange }: { onLevelChange?: (level: Level) => void }) {
    const [level, setLevel] = useState<Level>('beginner');
    const { cols, rows, mines } = LEVELS[level];

    const [board, setBoard] = useState<Cell[]>(() => makeBoard(cols, rows));
    const [status, setStatus] = useState<Status>('ready');
    const [seconds, setSeconds] = useState(0);
    /** Held while the mouse is down on a square, so the face can gasp like it used to. */
    const [pressing, setPressing] = useState(false);
    const [menuOpen, setMenuOpen] = useState(false);
    /** Set when a win beats the stored time, so the name prompt can follow. */
    const [pendingRecord, setPendingRecord] = useState<number | null>(null);
    const { record, isRecord } = useBestTimes();
    const startedAt = useRef<number | null>(null);

    const flags = useMemo(() => board.filter(c => c.flagged).length, [board]);

    const reset = useCallback(
        (next: Level = level) => {
            const dims = LEVELS[next];
            setBoard(makeBoard(dims.cols, dims.rows));
            setStatus('ready');
            setSeconds(0);
            startedAt.current = null;
        },
        [level]
    );

    useEffect(() => {
        if (status !== 'playing') return;
        const id = setInterval(() => {
            if (startedAt.current === null) return;
            setSeconds(Math.min(999, Math.floor((Date.now() - startedAt.current) / 1000)));
        }, 200);
        return () => clearInterval(id);
    }, [status]);

    const finish = useCallback(
        (next: Cell[], won: boolean) => {
            setStatus(won ? 'won' : 'lost');
            if (won) {
                const elapsed = startedAt.current === null ? 0 : Math.max(1, Math.round((Date.now() - startedAt.current) / 1000));
                setSeconds(Math.min(999, elapsed));
                if (isRecord(level, elapsed)) setPendingRecord(elapsed);
            }
            setBoard(
                next.map(c => ({
                    ...c,
                    // A flag on a square that held no mine gets crossed out, which
                    // is how the original tells you where you went wrong.
                    wrongFlag: !won && c.flagged && !c.mine,
                    // Losing shows the field; winning flags what is left, as it always did.
                    revealed: won ? c.revealed : c.revealed || c.mine,
                    flagged: won && c.mine ? true : c.flagged,
                }))
            );
        },
        [isRecord, level]
    );

    const reveal = useCallback(
        (index: number) => {
            if (status === 'won' || status === 'lost') return;
            if (board[index].flagged || board[index].revealed) return;

            let working = board;
            if (status === 'ready') {
                working = layMines(board, cols, rows, mines, index);
                startedAt.current = Date.now();
                setStatus('playing');
            }

            if (working[index].mine) {
                const blown = working.map((c, i) => (i === index ? { ...c, detonated: true } : c));
                finish(blown, false);
                return;
            }

            const next = revealFrom(working, index, cols, rows);
            if (isCleared(next)) finish(next, true);
            else setBoard(next);
        },
        [board, cols, finish, mines, rows, status]
    );

    /** Clearing around a satisfied number, the move that makes the late game playable. */
    const chord = useCallback(
        (index: number) => {
            if (status !== 'playing') return;
            const cell = board[index];
            if (!cell.revealed || cell.adjacent === 0) return;

            const around = neighborsOf(index, cols, rows);
            if (around.filter(n => board[n].flagged).length !== cell.adjacent) return;

            const toOpen = around.filter(n => !board[n].flagged && !board[n].revealed);
            if (toOpen.length === 0) return;

            const hit = toOpen.find(n => board[n].mine);
            if (hit !== undefined) {
                finish(
                    board.map((c, i) => (i === hit ? { ...c, detonated: true } : c)),
                    false
                );
                return;
            }

            let next = board;
            for (const n of toOpen) next = revealFrom(next, n, cols, rows);
            if (isCleared(next)) finish(next, true);
            else setBoard(next);
        },
        [board, cols, finish, rows, status]
    );

    const toggleFlag = useCallback(
        (index: number) => {
            if (status === 'won' || status === 'lost') return;
            if (board[index].revealed) return;
            setBoard(board.map((c, i) => (i === index ? { ...c, flagged: !c.flagged } : c)));
        },
        [board, status]
    );

    const mood: FaceMood = status === 'lost' ? 'dead' : status === 'won' ? 'cool' : pressing ? 'gasp' : 'smile';

    const changeLevel = (next: Level) => {
        setLevel(next);
        reset(next);
        onLevelChange?.(next);
    };

    return (
        <div style={{ background: W98.surface, padding: '0 3px 3px', userSelect: 'none' }}>
            {/*
                A Game menu, not a row of buttons. Three buttons labelled
                Beginner / Intermediate / Expert are wider than a beginner
                board, which forced the window wider than the field and left a
                slab of empty silver beside it. The original solved this the
                same way: one narrow menu title.
            */}
            <div style={{ display: 'flex', gap: 2, margin: '1px 0 2px', position: 'relative' }}>
                <button
                    type="button"
                    onClick={() => setMenuOpen(o => !o)}
                    onBlur={() => setTimeout(() => setMenuOpen(false), 120)}
                    style={{
                        background: menuOpen ? W98.navy : 'transparent',
                        color: menuOpen ? '#fff' : '#000',
                        border: 0,
                        padding: '1px 6px',
                        fontSize: 11,
                        cursor: 'default',
                        fontFamily: 'inherit',
                    }}
                >
                    <span style={{ textDecoration: 'underline' }}>G</span>ame
                </button>
                <button
                    type="button"
                    onClick={() => window.minesweeperWindow?.openHelp()}
                    style={{
                        background: 'transparent',
                        color: '#000',
                        border: 0,
                        padding: '1px 6px',
                        fontSize: 11,
                        cursor: 'default',
                        fontFamily: 'inherit',
                    }}
                >
                    <span style={{ textDecoration: 'underline' }}>H</span>elp
                </button>
                {menuOpen && (
                    <div
                        style={{
                            position: 'absolute',
                            top: '100%',
                            left: 0,
                            zIndex: 2,
                            background: W98.surface,
                            boxShadow: W98.raised,
                            padding: 2,
                            minWidth: 108,
                        }}
                    >
                        {(Object.keys(LEVELS) as Level[]).map(l => (
                            <button
                                key={l}
                                type="button"
                                onMouseDown={e => {
                                    // Fire before the title button's blur closes the menu.
                                    e.preventDefault();
                                    changeLevel(l);
                                    setMenuOpen(false);
                                }}
                                style={{
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 6,
                                    width: '100%',
                                    background: 'transparent',
                                    border: 0,
                                    padding: '2px 6px',
                                    fontSize: 11,
                                    textAlign: 'left',
                                    cursor: 'default',
                                    fontFamily: 'inherit',
                                }}
                                onMouseEnter={e => {
                                    e.currentTarget.style.background = W98.navy;
                                    e.currentTarget.style.color = '#fff';
                                }}
                                onMouseLeave={e => {
                                    e.currentTarget.style.background = 'transparent';
                                    e.currentTarget.style.color = '#000';
                                }}
                            >
                                <span style={{ width: 8 }}>{level === l ? '\u2022' : ''}</span>
                                <span style={{ textTransform: 'capitalize' }}>{l}</span>
                            </button>
                        ))}
                        <div style={{ height: 1, background: '#808080', margin: '2px 0' }} />
                        <button
                            type="button"
                            onMouseDown={e => {
                                e.preventDefault();
                                setMenuOpen(false);
                                window.minesweeperWindow?.openScores();
                            }}
                            style={{
                                display: 'block',
                                width: '100%',
                                background: 'transparent',
                                border: 0,
                                padding: '2px 6px 2px 20px',
                                fontSize: 11,
                                textAlign: 'left',
                                cursor: 'default',
                                fontFamily: 'inherit',
                            }}
                        >
                            Best Times...
                        </button>
                    </div>
                )}
            </div>

            {/* Everything below the menu sits in one raised panel, the way the
                original frames the counters and the field together. */}
            <div style={{ boxShadow: W98.raised, padding: 4 }}>
                <div
                    style={{
                        // Three columns with the face in a centred middle one.
                        // space-between only centres it when both counters happen
                        // to be the same width, which is not a promise the digits
                        // make.
                        display: 'grid',
                        gridTemplateColumns: '1fr auto 1fr',
                        alignItems: 'center',
                        justifyItems: 'center',
                        boxShadow: W98.field,
                        padding: 5,
                        marginBottom: 6,
                    }}
                >
                    <div style={{ justifySelf: 'start' }}>
                        <Counter value={mines - flags} />
                    </div>
                    <button
                        type="button"
                        aria-label="New game"
                        className="mine-raised"
                        onClick={() => reset()}
                        style={{
                            width: 26,
                            height: 26,
                            background: W98.surface,
                            boxShadow: W98.raised,
                            border: 0,
                            cursor: 'pointer',
                            padding: 0,
                            display: 'grid',
                            placeItems: 'center',
                        }}
                    >
                        <FaceIcon mood={mood} />
                    </button>
                    <div style={{ justifySelf: 'end' }}>
                        <Counter value={seconds} />
                    </div>
                </div>

                {/* Field */}
                <div
                    // The difficulty row is wider than a beginner board, so the panel
                    // is wider than the field. Centre the field in it rather than
                    // leaving a slab of empty silver down one side.
                    style={{ boxShadow: W98.field, padding: 2, display: 'flex', justifyContent: 'center' }}
                    onContextMenu={e => e.preventDefault()}
                    onMouseLeave={() => setPressing(false)}
                >
                    <div style={{ display: 'grid', gridTemplateColumns: `repeat(${cols}, ${CELL}px)` }}>
                        {board.map((cell, i) => {
                            const shown = cell.revealed;
                            return (
                                <button
                                    key={i}
                                    type="button"
                                    className={shown ? undefined : 'mine-raised'}
                                    onMouseDown={() => setPressing(true)}
                                    onMouseUp={() => setPressing(false)}
                                    onClick={() => reveal(i)}
                                    onDoubleClick={() => chord(i)}
                                    onAuxClick={e => {
                                        if (e.button === 1) chord(i);
                                    }}
                                    onContextMenu={e => {
                                        e.preventDefault();
                                        toggleFlag(i);
                                    }}
                                    style={{
                                        width: CELL,
                                        height: CELL,
                                        padding: 0,
                                        border: 0,
                                        display: 'grid',
                                        placeItems: 'center',
                                        fontFamily: 'Tahoma, "MS Sans Serif", sans-serif',
                                        fontSize: 11,
                                        fontWeight: 700,
                                        lineHeight: 1,
                                        cursor: 'default',
                                        color: NUMBER_COLORS[cell.adjacent] || undefined,
                                        background: cell.detonated ? '#f00' : W98.surface,
                                        // Unopened squares stand proud; opened ones are flat
                                        // with a single grey rule, exactly as they were.
                                        // A square's own two-tone bevel, not the
                                        // window bevel: the four-layer version left
                                        // a grey gutter between squares, where the
                                        // original's grid is continuous.
                                        // Measured off the original at 1:1: one
                                        // period across an unopened row is white 1,
                                        // face 13, grey 1, BLACK 1. The black outer
                                        // pixel is what makes the grid read dark,
                                        // and it is exactly what the window bevel
                                        // already has — which is why the first
                                        // version of these squares looked closer
                                        // than the hand-rolled two-tone that
                                        // replaced it.
                                        boxShadow: shown ? 'inset 1px 1px 0 #808080' : undefined,
                                    }}
                                >
                                    {shown ? (
                                        cell.mine ? (
                                            <MineIcon size={13} />
                                        ) : cell.adjacent > 0 ? (
                                            cell.adjacent
                                        ) : (
                                            ''
                                        )
                                    ) : cell.flagged ? (
                                        cell.wrongFlag ? (
                                            <WrongFlagIcon size={13} />
                                        ) : (
                                            <FlagIcon size={13} />
                                        )
                                    ) : (
                                        ''
                                    )}
                                </button>
                            );
                        })}
                    </div>
                </div>
            </div>

            {pendingRecord !== null && (
                <NewRecordDialog
                    level={level}
                    onSubmit={name => {
                        record(level, pendingRecord, name);
                        setPendingRecord(null);
                        window.minesweeperWindow?.openScores();
                    }}
                />
            )}
        </div>
    );
}

import { useState } from 'react';
import { useI18n } from '@/hooks';
import { W98, type MinesweeperLevel } from './minesweeperLevels';
import type { BestTimes } from './minesweeperScores';
import { MineAppIcon } from './minesweeperSprites';

/**
 * The two things the original has that a board on its own does not: a record of
 * your best times, and a help file.
 *
 * Both are windows in 98's own language — a title bar, a raised face, buttons
 * that press in — drawn inside the game window rather than as OS windows,
 * because that is what they are here: modal children of the program.
 */

const btn: React.CSSProperties = {
    background: W98.surface,
    border: 0,
    padding: '3px 14px',
    fontSize: 11,
    fontFamily: 'inherit',
    cursor: 'default',
};

/** A 98 dialog: title bar, raised face, and it sits over the board. */
function Dialog({
    title,
    width,
    onClose,
    standalone,
    children,
}: {
    title: string;
    width: number;
    onClose: () => void;
    standalone?: boolean;
    children: React.ReactNode;
}) {
    return (
        <div
            style={
                standalone
                    ? { width: 'fit-content', boxSizing: 'border-box' }
                    : { position: 'fixed', inset: 0, display: 'grid', placeItems: 'center', zIndex: 6 }
            }
        >
            <div
                style={{
                    background: W98.surface,
                    boxShadow: standalone ? W98.raised : `${W98.raised}, 2px 2px 6px rgba(0,0,0,0.4)`,
                    padding: 2,
                    width,
                    height: undefined,
                    boxSizing: 'border-box',
                }}
            >
                <div
                    style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        background: W98.navy,
                        color: '#fff',
                        fontSize: 11,
                        fontWeight: 700,
                        padding: '1px 2px 1px 3px',
                        // Only the bar drags. Making the whole shell a drag
                        // region swallowed every click inside it — none of the
                        // buttons in these windows worked.
                        ...(standalone ? ({ WebkitAppRegion: 'drag' } as React.CSSProperties) : {}),
                    }}
                >
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                        <MineAppIcon size={13} />
                        {title}
                    </span>
                    <button
                        type="button"
                        aria-label="Close"
                        className="mine-raised"
                        onClick={onClose}
                        style={
                            {
                                ...btn,
                                width: 16,
                                height: 14,
                                padding: 0,
                                display: 'grid',
                                placeItems: 'center',
                                WebkitAppRegion: 'no-drag',
                            } as React.CSSProperties
                        }
                    >
                        <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true">
                            <path d="M1 1 L7 7 M7 1 L1 7" stroke="#000" strokeWidth="1.4" />
                        </svg>
                    </button>
                </div>
                <div style={{ padding: 8, fontSize: 11 }}>{children}</div>
            </div>
        </div>
    );
}

const LEVELS: MinesweeperLevel[] = ['beginner', 'intermediate', 'expert'];

export function BestTimesDialog({ times, onReset, onClose, standalone }: { times: BestTimes; onReset: () => void; onClose: () => void; standalone?: boolean }) {
    const { t } = useI18n();
    return (
        <Dialog title={t('minesweeper.bestTimes')} width={230} onClose={onClose} standalone={standalone}>
            <table style={{ width: '100%', borderCollapse: 'collapse', marginBottom: 10 }}>
                <tbody>
                    {LEVELS.map(l => (
                        <tr key={l}>
                            <td style={{ padding: '1px 0' }}>{t(`minesweeper.levels.${l}`)}:</td>
                            <td style={{ padding: '1px 6px', textAlign: 'right' }}>{t('minesweeper.seconds', { count: times[l].seconds })}</td>
                            <td style={{ padding: '1px 0' }}>{times[l].name}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
            <div style={{ display: 'flex', gap: 6, justifyContent: 'center' }}>
                <button type="button" className="mine-raised" style={btn} onClick={onReset}>
                    {t('minesweeper.resetScores')}
                </button>
                <button type="button" className="mine-raised" style={btn} onClick={onClose}>
                    {t('common.ok')}
                </button>
            </div>
        </Dialog>
    );
}

export function NewRecordDialog({ level, onSubmit, standalone }: { level: MinesweeperLevel; onSubmit: (name: string) => void; standalone?: boolean }) {
    const { t } = useI18n();
    const [name, setName] = useState('Anonymous');
    return (
        <Dialog title={t('minesweeper.congratulations')} width={220} onClose={() => onSubmit(name)} standalone={standalone}>
            <p style={{ margin: '0 0 6px' }}>{t('minesweeper.fastestTime', { level: t(`minesweeper.levels.${level}`).toLowerCase() })}</p>
            <p style={{ margin: '0 0 4px' }}>{t('minesweeper.enterName')}</p>
            <input
                value={name}
                autoFocus
                onChange={e => setName(e.target.value)}
                onKeyDown={e => {
                    if (e.key === 'Enter') onSubmit(name.trim() || 'Anonymous');
                }}
                style={{
                    width: '100%',
                    boxSizing: 'border-box',
                    background: '#fff',
                    boxShadow: W98.field,
                    border: 0,
                    padding: '2px 3px',
                    fontSize: 11,
                    fontFamily: 'inherit',
                    marginBottom: 10,
                }}
            />
            <div style={{ textAlign: 'center' }}>
                <button type="button" className="mine-raised" style={btn} onClick={() => onSubmit(name.trim() || 'Anonymous')}>
                    {t('common.ok')}
                </button>
            </div>
        </Dialog>
    );
}

/** The help file: a contents list on the left, the chosen topic on the right. */
const TOPICS: { title: string; body: string[] }[] = [
    {
        title: 'The object of the game',
        body: [
            'The object of Minesweeper is to find every mine on the board without uncovering any of them.',
            'Uncover a square that holds a mine and the game is over.',
        ],
    },
    {
        title: 'Playing the game',
        body: [
            'Click a square to uncover it. A number tells you how many mines touch that square, counting all eight neighbours.',
            'A square with no number has no mines beside it, so the squares around it open automatically.',
        ],
    },
    {
        title: 'Marking mines',
        body: [
            'Right-click a square to plant a flag on a mine you are sure of. The counter on the left goes down by one for each flag.',
            'Right-click a flag again to take it back.',
        ],
    },
    {
        title: 'Opening several squares',
        body: [
            'Double-click a number when you have already flagged that many mines around it, and every remaining square beside it opens at once.',
            'If one of your flags is wrong, this ends the game — the flags have to be right.',
        ],
    },
    {
        title: 'Choosing a difficulty',
        body: [
            'The Game menu offers Beginner (9 by 9, 10 mines), Intermediate (16 by 16, 40 mines) and Expert (30 by 16, 99 mines).',
            'Your fastest time on each is kept under Game, Best Times.',
        ],
    },
    {
        title: 'The timer',
        body: [
            'The counter on the right starts when you uncover your first square and stops when the game ends.',
            'The first square you open is never a mine, so nothing is lost by starting quickly.',
        ],
    },
];

export function HelpWindow({ onClose, standalone }: { onClose: () => void; standalone?: boolean }) {
    const [topic, setTopic] = useState(0);
    return (
        <Dialog title="Minesweeper Help" width={310} onClose={onClose} standalone={standalone}>
            <div
                style={{
                    display: 'flex',
                    gap: 6,
                    height: standalone ? 232 : 168,
                    ...(standalone ? ({ WebkitAppRegion: 'no-drag' } as React.CSSProperties) : {}),
                }}
            >
                <div style={{ width: 116, background: '#fff', boxShadow: W98.field, padding: 2, overflowY: 'auto' }}>
                    {TOPICS.map((t, i) => (
                        <button
                            key={t.title}
                            type="button"
                            onClick={() => setTopic(i)}
                            style={{
                                display: 'block',
                                width: '100%',
                                textAlign: 'left',
                                border: 0,
                                padding: '2px 3px',
                                fontSize: 11,
                                fontFamily: 'inherit',
                                cursor: 'default',
                                background: topic === i ? W98.navy : 'transparent',
                                color: topic === i ? '#fff' : '#000',
                            }}
                        >
                            {t.title}
                        </button>
                    ))}
                </div>
                <div style={{ flex: 1, background: '#fff', boxShadow: W98.field, padding: 6, overflowY: 'auto' }}>
                    <p style={{ margin: '0 0 6px', fontWeight: 700 }}>{TOPICS[topic].title}</p>
                    {TOPICS[topic].body.map(line => (
                        <p key={line} style={{ margin: '0 0 6px', lineHeight: 1.35 }}>
                            {line}
                        </p>
                    ))}
                </div>
            </div>
            <div style={{ textAlign: 'right', marginTop: 8 }}>
                <button type="button" className="mine-raised" style={btn} onClick={onClose}>
                    OK
                </button>
            </div>
        </Dialog>
    );
}

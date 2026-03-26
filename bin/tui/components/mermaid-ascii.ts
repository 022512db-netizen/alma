/**
 * Mermaid-to-ASCII renderer for TUI
 *
 * Converts common Mermaid diagram types to ASCII art using box-drawing characters.
 * Supports: flowcharts (graph/flowchart TD/LR/BT/RL) and sequence diagrams.
 */
import chalk from 'chalk';
import stringWidth from 'string-width';
import type { Theme } from '../themes/index.js';

// ── Types ────────────────────────────────────────────────────

interface MNode {
    id: string;
    label: string;
    shape: 'rect' | 'round' | 'diamond' | 'circle';
}

interface MEdge {
    from: string;
    to: string;
    label?: string;
    style: 'solid' | 'dotted' | 'thick';
    hasArrow: boolean;
}

type Direction = 'TD' | 'TB' | 'LR' | 'BT' | 'RL';

// ── Column-aware Character Canvas (CJK/emoji safe) ──────────
// Each cell represents one terminal column. Wide characters (CJK, emoji)
// occupy 2 columns: the character in the first cell, `null` in the second.

class Canvas {
    private cells: (string | null)[][];
    readonly w: number; // width in terminal columns
    readonly h: number;

    constructor(w: number, h: number) {
        this.w = w;
        this.h = h;
        this.cells = Array.from({ length: h }, () => new Array<string | null>(w).fill(' '));
    }

    put(col: number, y: number, ch: string) {
        if (col < 0 || col >= this.w || y < 0 || y >= this.h) return;
        // If overwriting the continuation of a wide char, clear the first half
        if (this.cells[y][col] === null && col > 0) {
            this.cells[y][col - 1] = ' ';
        }
        const chW = stringWidth(ch);
        this.cells[y][col] = ch;
        // Mark following columns for wide characters
        for (let i = 1; i < chW && col + i < this.w; i++) {
            this.cells[y][col + i] = null;
        }
    }

    get(col: number, y: number): string {
        if (col < 0 || col >= this.w || y < 0 || y >= this.h) return ' ';
        return this.cells[y][col] ?? '';
    }

    /** Place a string, advancing by each character's display width */
    text(col: number, y: number, s: string) {
        let c = col;
        for (const ch of s) {
            this.put(c, y, ch);
            c += stringWidth(ch);
        }
    }

    hLine(col1: number, col2: number, y: number, ch = '─') {
        const [a, b] = col1 < col2 ? [col1, col2] : [col2, col1];
        for (let c = a; c <= b; c++) this.put(c, y, ch);
    }

    vLine(col: number, y1: number, y2: number, ch = '│') {
        const [a, b] = y1 < y2 ? [y1, y2] : [y2, y1];
        for (let y = a; y <= b; y++) this.put(col, y, ch);
    }

    /** Fix overlapping junction characters (e.g., └ + ┐ → ┴) */
    fixJunctions() {
        for (let y = 0; y < this.h; y++) {
            for (let x = 0; x < this.w; x++) {
                const ch = this.cells[y][x];
                if (ch === null || !'┌┐└┘'.includes(ch)) continue;

                const uc = y > 0 ? (this.cells[y - 1][x] ?? '') : '';
                const dc = y < this.h - 1 ? (this.cells[y + 1][x] ?? '') : '';
                const lc = x > 0 ? (this.cells[y][x - 1] ?? '') : '';
                const rc = x < this.w - 1 ? (this.cells[y][x + 1] ?? '') : '';

                const up = '│▼▲├┤┬┴┼┌┐'.includes(uc);
                const down = '│▼▲├┤┬┴┼└┘'.includes(dc);
                const left = '─▶◀┬┴┼┐┘'.includes(lc);
                const right = '─▶◀┬┴┼┌└'.includes(rc);

                const dirs = (up ? 1 : 0) + (down ? 1 : 0) + (left ? 1 : 0) + (right ? 1 : 0);
                if (dirs <= 2) continue;

                if (up && down && left && right) this.cells[y][x] = '┼';
                else if (up && left && right) this.cells[y][x] = '┴';
                else if (down && left && right) this.cells[y][x] = '┬';
                else if (up && down && right) this.cells[y][x] = '├';
                else if (up && down && left) this.cells[y][x] = '┤';
            }
        }
    }

    render(): string {
        return this.cells
            .map(row => {
                let line = '';
                for (let c = 0; c < this.w; c++) {
                    const cell = row[c];
                    if (cell === null) continue; // skip wide-char continuation columns
                    line += cell;
                }
                return line.trimEnd();
            })
            .join('\n');
    }
}

// ── Flowchart Parser ─────────────────────────────────────────

/** Clean mermaid label: strip quotes, HTML tags, convert <br/> to space */
function cleanLabel(s: string): string {
    // Strip surrounding quotes (mermaid quoted label syntax)
    let result = s.replace(/^["']|["']$/g, '');
    // Convert <br/> to space
    result = result.replace(/<br\s*\/?>/gi, ' ');
    // Strip remaining HTML tags
    result = result.replace(/<[^>]+>/g, '');
    // Collapse whitespace
    result = result.replace(/\s{2,}/g, ' ');
    return result.trim();
}

function parseNodeRef(text: string): { id: string; label?: string; shape?: string; rest: string } | null {
    const m = text.match(
        /^([a-zA-Z_][\w]*)(?:\(\[([^\]]*)\]\)|\[\[([^\]]*)\]\]|\(\(([^)]*)\)\)|\{\{([^}]*)\}\}|\[([^\]]*)\]|\(([^)]*)\)|\{([^}]*)\}|>([^\]]*)\])?/
    );
    if (!m) return null;

    const id = m[1];
    let label: string | undefined;
    let shape: string | undefined;

    if (m[2] !== undefined) {
        label = m[2];
        shape = 'round';
    } else if (m[3] !== undefined) {
        label = m[3];
        shape = 'rect';
    } else if (m[4] !== undefined) {
        label = m[4];
        shape = 'circle';
    } else if (m[5] !== undefined) {
        label = m[5];
        shape = 'round';
    } else if (m[6] !== undefined) {
        label = m[6];
        shape = 'rect';
    } else if (m[7] !== undefined) {
        label = m[7];
        shape = 'round';
    } else if (m[8] !== undefined) {
        label = m[8];
        shape = 'diamond';
    } else if (m[9] !== undefined) {
        label = m[9];
        shape = 'rect';
    }

    // Clean labels: strip quotes, HTML tags (e.g. <br/>, <code>)
    if (label) label = cleanLabel(label);

    return { id, label, shape, rest: text.slice(m[0].length) };
}

function parseEdge(text: string): { label?: string; style: MEdge['style']; hasArrow: boolean; rest: string } | null {
    // -->|text|, ==>|text|, -.->|text|
    let m = text.match(/^(-->|==>|-.->)\|([^|]*)\|(.*)/s);
    if (m) {
        const arrow = m[1];
        return {
            label: m[2] || undefined,
            style: arrow.startsWith('=') ? 'thick' : arrow.startsWith('-.') ? 'dotted' : 'solid',
            hasArrow: true,
            rest: m[3],
        };
    }

    // -- text -->
    m = text.match(/^--\s+(.+?)\s+-->(.*)/s);
    if (m) return { label: m[1], style: 'solid', hasArrow: true, rest: m[2] };

    // Simple: -->, ---,  -.->  etc
    m = text.match(/^(-->|==>|-.->|---|-\.-|===)(.*)/s);
    if (m) {
        const a = m[1];
        return {
            style: a.startsWith('=') ? 'thick' : a.includes('.') ? 'dotted' : 'solid',
            hasArrow: a.endsWith('>'),
            rest: m[2],
        };
    }
    return null;
}

function parseFlowchart(source: string): { dir: Direction; nodes: Map<string, MNode>; edges: MEdge[] } | null {
    const lines = source.trim().split('\n');
    if (lines.length === 0) return null;

    const dirMatch = lines[0].match(/^\s*(?:graph|flowchart)\s+(TD|TB|LR|BT|RL)\s*$/i);
    if (!dirMatch) return null;

    const dir = dirMatch[1].toUpperCase() as Direction;
    const nodes = new Map<string, MNode>();
    const edges: MEdge[] = [];

    function ensure(id: string, label?: string, shape?: string) {
        if (!nodes.has(id)) {
            nodes.set(id, { id, label: label || id, shape: (shape as MNode['shape']) || 'rect' });
        } else if (label) {
            const n = nodes.get(id)!;
            n.label = label;
            if (shape) n.shape = shape as MNode['shape'];
        }
    }

    for (let i = 1; i < lines.length; i++) {
        let rem = lines[i].trim();
        if (
            !rem ||
            rem.startsWith('%%') ||
            rem.startsWith('style ') ||
            rem.startsWith('classDef') ||
            rem.startsWith('class ') ||
            rem.startsWith('click ') ||
            rem.startsWith('subgraph') ||
            rem === 'end' ||
            rem.startsWith('linkStyle')
        )
            continue;

        // Parse chain: NodeRef (Edge NodeRef)*
        const first = parseNodeRef(rem);
        if (!first) continue;

        ensure(first.id, first.label, first.shape);
        let prevId = first.id;
        rem = first.rest.trimStart();

        while (rem.length > 0) {
            const edge = parseEdge(rem);
            if (!edge) break;

            rem = edge.rest.trimStart();
            const next = parseNodeRef(rem);
            if (!next) break;

            ensure(next.id, next.label, next.shape);
            edges.push({ from: prevId, to: next.id, label: edge.label, style: edge.style, hasArrow: edge.hasArrow });
            prevId = next.id;
            rem = next.rest.trimStart();
        }
    }

    if (nodes.size === 0) return null;
    return { dir, nodes, edges };
}

// ── Flowchart Layout ─────────────────────────────────────────

function assignLayers(nodes: Map<string, MNode>, edges: MEdge[]): Map<number, string[]> {
    const layer = new Map<string, number>();
    const computing = new Set<string>();

    function depth(id: string): number {
        if (layer.has(id)) return layer.get(id)!;
        if (computing.has(id)) return 0; // cycle
        computing.add(id);

        let maxParent = -1;
        for (const e of edges) {
            if (e.to === id && nodes.has(e.from)) {
                maxParent = Math.max(maxParent, depth(e.from));
            }
        }
        const d = maxParent + 1;
        layer.set(id, d);
        computing.delete(id);
        return d;
    }

    for (const n of nodes.keys()) depth(n);

    const groups = new Map<number, string[]>();
    for (const [id, l] of layer) {
        if (!groups.has(l)) groups.set(l, []);
        groups.get(l)!.push(id);
    }
    return groups;
}

// ── Flowchart Rendering (vertical: TD/TB/BT) ────────────────

interface Pos {
    x: number;
    y: number;
    w: number;
    cx: number;
}

function drawBox(c: Canvas, x: number, y: number, label: string, shape: MNode['shape']) {
    const w = stringWidth(label) + 4;
    const corners =
        shape === 'round' || shape === 'circle'
            ? { tl: '╭', tr: '╮', bl: '╰', br: '╯' }
            : shape === 'diamond'
              ? { tl: '◇', tr: '◇', bl: '◇', br: '◇' }
              : { tl: '┌', tr: '┐', bl: '└', br: '┘' };

    c.put(x, y, corners.tl);
    c.hLine(x + 1, x + w - 2, y);
    c.put(x + w - 1, y, corners.tr);

    c.put(x, y + 1, '│');
    c.text(x + 2, y + 1, label);
    c.put(x + w - 1, y + 1, '│');

    c.put(x, y + 2, corners.bl);
    c.hLine(x + 1, x + w - 2, y + 2);
    c.put(x + w - 1, y + 2, corners.br);
}

function renderVertical(dir: Direction, nodes: Map<string, MNode>, edges: MEdge[], layerGroups: Map<number, string[]>): string {
    const maxLayer = Math.max(0, ...layerGroups.keys());
    const H_GAP = 4;
    const V_GAP = 3; // rows between node bottom and next node top (for arrows + connectors)
    const NODE_H = 3;

    // Compute node widths
    const nw = new Map<string, number>();
    for (const [id, n] of nodes) nw.set(id, stringWidth(n.label) + 4);

    // Compute layer widths and assign x positions
    const pos = new Map<string, Pos>();
    let canvasW = 0;

    for (let l = 0; l <= maxLayer; l++) {
        const ids = layerGroups.get(l) || [];
        const totalW = ids.reduce((s, id) => s + nw.get(id)!, 0) + (ids.length - 1) * H_GAP;
        canvasW = Math.max(canvasW, totalW);
    }

    for (let l = 0; l <= maxLayer; l++) {
        const ids = layerGroups.get(l) || [];
        const totalW = ids.reduce((s, id) => s + nw.get(id)!, 0) + (ids.length - 1) * H_GAP;
        let startX = Math.max(0, Math.floor((canvasW - totalW) / 2));

        const actualL = dir === 'BT' ? maxLayer - l : l;
        const y = actualL * (NODE_H + V_GAP);

        for (const id of ids) {
            const w = nw.get(id)!;
            pos.set(id, { x: startX, y, w, cx: startX + Math.floor(w / 2) });
            startX += w + H_GAP;
        }
    }

    const canvasH = (maxLayer + 1) * NODE_H + maxLayer * V_GAP;
    const canvas = new Canvas(canvasW + 2, canvasH);

    // Draw edges FIRST so nodes are drawn on top
    for (const e of edges) {
        const from = pos.get(e.from);
        const to = pos.get(e.to);
        if (!from || !to) continue;

        const goingDown = from.y < to.y;
        const srcY = goingDown ? from.y + 2 : from.y;
        const dstY = goingDown ? to.y : to.y + 2;
        // Use target cx for the line when centers are close (avoids Z-shape for aligned nodes)
        const cxDiff = Math.abs(from.cx - to.cx);
        const straight = cxDiff <= 2;

        if (straight) {
            // Straight vertical - use target's cx for the landing point
            const lineX = to.cx;
            const sy = goingDown ? srcY + 1 : dstY + 1;
            const ey = goingDown ? dstY - 1 : srcY - 1;
            if (sy <= ey) canvas.vLine(lineX, sy, ey);
            if (e.hasArrow) {
                canvas.put(lineX, goingDown ? dstY - 1 : dstY + 1, goingDown ? '▼' : '▲');
            }
        } else {
            // Z-shape connector
            const midY = Math.floor((srcY + dstY) / 2) + (goingDown ? 1 : 0);
            // Vertical from source center down to midpoint
            if (srcY + 1 < midY) canvas.vLine(from.cx, srcY + 1, midY - 1);
            // Horizontal at midpoint
            canvas.hLine(from.cx, to.cx, midY);
            // Corner characters
            if (from.cx < to.cx) {
                canvas.put(from.cx, midY, '└');
                canvas.put(to.cx, midY, '┐');
            } else {
                canvas.put(from.cx, midY, '┘');
                canvas.put(to.cx, midY, '┌');
            }
            // Vertical from midpoint to just above target
            const segStart = midY + (goingDown ? 1 : -1);
            const segEnd = goingDown ? dstY - 1 : dstY + 1;
            if (Math.min(segStart, segEnd) < Math.max(segStart, segEnd)) {
                canvas.vLine(to.cx, segStart, segEnd);
            }
            if (e.hasArrow) {
                canvas.put(to.cx, goingDown ? dstY - 1 : dstY + 1, goingDown ? '▼' : '▲');
            }
        }

        // Edge label
        if (e.label) {
            const midX = Math.min(from.cx, to.cx) + Math.floor(cxDiff / 2);
            const labelX = midX - Math.floor(stringWidth(e.label) / 2);
            const labelY = Math.floor((srcY + dstY) / 2);
            canvas.text(Math.max(0, labelX), labelY, e.label);
        }
    }

    // Fix junctions BEFORE drawing nodes (so node corners aren't corrupted)
    canvas.fixJunctions();

    // Draw nodes LAST so they aren't corrupted by connector lines
    for (const [id, p] of pos) {
        drawBox(canvas, p.x, p.y, nodes.get(id)!.label, nodes.get(id)!.shape);
    }

    return canvas.render();
}

// ── Flowchart Rendering (horizontal: LR/RL) ─────────────────

function renderHorizontal(dir: Direction, nodes: Map<string, MNode>, edges: MEdge[], layerGroups: Map<number, string[]>): string {
    const maxLayer = Math.max(0, ...layerGroups.keys());
    const H_GAP = 6; // columns between node layers (for arrows)
    const V_GAP = 2; // rows between nodes in same layer
    const NODE_H = 3;

    const nw = new Map<string, number>();
    for (const [id, n] of nodes) nw.set(id, stringWidth(n.label) + 4);

    // Max width per layer column
    const layerMaxW: number[] = [];
    for (let l = 0; l <= maxLayer; l++) {
        const ids = layerGroups.get(l) || [];
        layerMaxW.push(Math.max(...ids.map(id => nw.get(id)!), 4));
    }

    // Assign positions
    const pos = new Map<string, Pos & { cy: number }>();
    let canvasH = 0;

    for (let l = 0; l <= maxLayer; l++) {
        const ids = layerGroups.get(l) || [];
        const actualL = dir === 'RL' ? maxLayer - l : l;

        let xStart = 0;
        for (let k = 0; k < actualL; k++) xStart += layerMaxW[dir === 'RL' ? maxLayer - k : k] + H_GAP;

        let y = 0;
        for (const id of ids) {
            const w = nw.get(id)!;
            const cx = xStart + Math.floor(w / 2);
            const cy = y + 1; // middle of 3-line node
            pos.set(id, { x: xStart, y, w, cx, cy });
            y += NODE_H + V_GAP;
        }
        canvasH = Math.max(canvasH, y - V_GAP);
    }

    let canvasW = 0;
    for (let l = 0; l <= maxLayer; l++) canvasW += layerMaxW[l];
    canvasW += maxLayer * H_GAP;

    const canvas = new Canvas(canvasW + 2, canvasH);

    // Draw edges FIRST so nodes are drawn on top
    for (const e of edges) {
        const from = pos.get(e.from);
        const to = pos.get(e.to);
        if (!from || !to) continue;

        const goingRight = from.x < to.x;
        const srcX = goingRight ? from.x + from.w : from.x;
        const dstX = goingRight ? to.x : to.x + to.w;
        const srcCY = from.cy;
        const dstCY = to.cy;

        if (srcCY === dstCY) {
            // Straight horizontal
            const ch = e.style === 'dotted' ? '╌' : e.style === 'thick' ? '═' : '─';
            canvas.hLine(srcX + 1, dstX - (e.hasArrow ? 2 : 1), srcCY, ch);
            if (e.hasArrow) {
                canvas.put(dstX - 1, dstCY, goingRight ? '▶' : '◀');
            }
        } else {
            // Z-shape horizontal connector
            const midX = Math.floor((srcX + dstX) / 2);
            canvas.hLine(srcX + 1, midX, srcCY);
            canvas.vLine(midX, Math.min(srcCY, dstCY), Math.max(srcCY, dstCY));
            canvas.hLine(midX, dstX - (e.hasArrow ? 2 : 1), dstCY);
            // Corners
            if (srcCY < dstCY) {
                canvas.put(midX, srcCY, '┐');
                canvas.put(midX, dstCY, '└');
            } else {
                canvas.put(midX, srcCY, '┘');
                canvas.put(midX, dstCY, '┌');
            }
            if (e.hasArrow) {
                canvas.put(dstX - 1, dstCY, goingRight ? '▶' : '◀');
            }
        }

        // Edge label
        if (e.label) {
            const lx = Math.floor((srcX + dstX) / 2) - Math.floor(stringWidth(e.label) / 2);
            const ly = Math.min(srcCY, dstCY) + Math.floor(Math.abs(srcCY - dstCY) / 2);
            // Place label slightly above the line
            canvas.text(Math.max(0, lx), Math.max(0, ly - 1), e.label);
        }
    }

    // Fix junctions BEFORE drawing nodes (so node corners aren't corrupted)
    canvas.fixJunctions();

    // Draw nodes LAST so they aren't corrupted by connector lines
    for (const [id, p] of pos) {
        drawBox(canvas, p.x, p.y, nodes.get(id)!.label, nodes.get(id)!.shape);
    }

    return canvas.render();
}

// ── Sequence Diagram ─────────────────────────────────────────

interface SeqParticipant {
    id: string;
    label: string;
}

interface SeqMessage {
    from: string;
    to: string;
    label: string;
    style: 'solid' | 'dotted';
    arrow: 'filled' | 'open';
}

function parseSequenceDiagram(source: string): { participants: SeqParticipant[]; messages: SeqMessage[] } | null {
    const lines = source.trim().split('\n');
    if (!lines[0].trim().match(/^\s*sequenceDiagram\s*$/i)) return null;

    const participants: SeqParticipant[] = [];
    const messages: SeqMessage[] = [];
    const seen = new Set<string>();

    function ensureParticipant(id: string, label?: string) {
        if (!seen.has(id)) {
            seen.add(id);
            participants.push({ id, label: label || id });
        }
    }

    for (let i = 1; i < lines.length; i++) {
        const line = lines[i].trim();
        if (
            !line ||
            line.startsWith('%%') ||
            line.startsWith('Note') ||
            line.startsWith('note') ||
            line.startsWith('activate') ||
            line.startsWith('deactivate') ||
            line.startsWith('loop') ||
            line.startsWith('alt') ||
            line.startsWith('else') ||
            line === 'end' ||
            line.startsWith('opt ') ||
            line === 'opt' ||
            line === 'par' ||
            line.startsWith('rect') ||
            line.startsWith('critical') ||
            line.startsWith('break')
        )
            continue;

        // participant A as Label
        const partMatch = line.match(/^(?:participant|actor)\s+(\S+)(?:\s+as\s+(.+))?$/i);
        if (partMatch) {
            ensureParticipant(partMatch[1], partMatch[2]);
            continue;
        }

        // A->>B: text  |  A-->>B: text  |  A->B: text  |  A-->B: text
        const msgMatch = line.match(/^(\S+?)\s*(--?>>?|--?>|->)\s*(\S+?)\s*:\s*(.*)$/);
        if (msgMatch) {
            const from = msgMatch[1];
            const arrowStr = msgMatch[2];
            const to = msgMatch[3];
            const label = msgMatch[4].trim();

            ensureParticipant(from);
            ensureParticipant(to);

            const style: SeqMessage['style'] = arrowStr.startsWith('--') ? 'dotted' : 'solid';
            const arrow: SeqMessage['arrow'] = arrowStr.includes('>>') ? 'filled' : 'open';

            messages.push({ from, to, label, style, arrow });
        }
    }

    if (participants.length === 0) return null;
    return { participants, messages };
}

function renderSequenceDiagram(participants: SeqParticipant[], messages: SeqMessage[], maxWidth: number): string {
    const COL_PAD = 4; // min gap between lifelines

    // Calculate column positions
    const colWidth: number[] = [];
    for (let i = 0; i < participants.length; i++) {
        let w = stringWidth(participants[i].label) + 4; // box padding

        // Check messages between adjacent participants for needed width
        if (i < participants.length - 1) {
            for (const m of messages) {
                const fi = participants.findIndex(p => p.id === m.from);
                const ti = participants.findIndex(p => p.id === m.to);
                if ((fi === i && ti === i + 1) || (ti === i && fi === i + 1)) {
                    w = Math.max(w, stringWidth(m.label) + 4);
                }
            }
        }
        colWidth.push(Math.max(w, 8));
    }

    // Compute lifeline x positions (center of each participant)
    const lifeX: number[] = [];
    let x = 0;
    for (let i = 0; i < participants.length; i++) {
        const boxW = stringWidth(participants[i].label) + 4;
        lifeX.push(x + Math.floor(boxW / 2));
        x += colWidth[i] + COL_PAD;
    }

    const totalW = Math.min(x, maxWidth);
    const lines: string[] = [];

    // Draw participant boxes
    const topLine: string[] = [];
    const midLine: string[] = [];
    const botLine: string[] = [];

    for (let i = 0; i < participants.length; i++) {
        const label = participants[i].label;
        const bw = stringWidth(label) + 4;
        const bx = lifeX[i] - Math.floor(bw / 2);
        const pad = bx - topLine.join('').length;

        const spaces = ' '.repeat(Math.max(0, pad));
        topLine.push(spaces + '┌' + '─'.repeat(bw - 2) + '┐');
        midLine.push(spaces + '│ ' + label + ' │');
        botLine.push(spaces + '└' + '─'.repeat(bw - 2) + '┘');
    }

    lines.push(topLine.join(''));
    lines.push(midLine.join(''));
    lines.push(botLine.join(''));

    // Draw messages
    for (const msg of messages) {
        const fi = participants.findIndex(p => p.id === msg.from);
        const ti = participants.findIndex(p => p.id === msg.to);
        if (fi === -1 || ti === -1) continue;

        const fromX = lifeX[fi];
        const toX = lifeX[ti];

        // Lifeline spacer row
        const lifeRow = buildLifelineRow(lifeX, totalW);
        lines.push(lifeRow);

        // Arrow row with label
        const arrowLine = new Array(totalW).fill(' ');

        // Draw lifelines on this row
        for (const lx of lifeX) {
            if (lx < totalW) arrowLine[lx] = '│';
        }

        const goRight = fromX < toX;
        const startX = goRight ? fromX + 1 : toX + 1;
        const endX = goRight ? toX - 1 : fromX - 1;
        const arrowCh = msg.style === 'dotted' ? '╌' : '─';

        // Draw arrow line
        for (let ax = startX; ax <= endX; ax++) {
            if (ax >= 0 && ax < totalW) arrowLine[ax] = arrowCh;
        }

        // Arrow head
        if (goRight) {
            if (toX < totalW) arrowLine[toX] = fi === ti ? '│' : '▶';
            if (fromX < totalW) arrowLine[fromX] = msg.style === 'dotted' ? '╌' : '─';
        } else {
            if (toX < totalW) arrowLine[toX] = fi === ti ? '│' : '◀';
            if (fromX < totalW) arrowLine[fromX] = msg.style === 'dotted' ? '╌' : '─';
        }

        // Place label above arrow
        const labelX = Math.min(fromX, toX) + Math.floor(Math.abs(fromX - toX) / 2) - Math.floor(stringWidth(msg.label) / 2);
        const labelRow = buildLifelineRow(lifeX, totalW);
        const labelArr = [...labelRow];
        for (let ci = 0; ci < msg.label.length; ci++) {
            const px = labelX + ci;
            if (px >= 0 && px < labelArr.length) labelArr[px] = msg.label[ci];
        }

        lines.push(labelArr.join(''));
        lines.push(arrowLine.join(''));
    }

    // Final lifeline row
    lines.push(buildLifelineRow(lifeX, totalW));

    return lines.join('\n');
}

function buildLifelineRow(lifeX: number[], width: number): string {
    const row = new Array(width).fill(' ');
    for (const x of lifeX) {
        if (x < width) row[x] = '│';
    }
    return row.join('').trimEnd();
}

// ── Colorize Output ──────────────────────────────────────────

function colorize(ascii: string, theme: Theme): string {
    return ascii
        .split('\n')
        .map(line => {
            let result = '';
            for (const ch of line) {
                if ('┌┐└┘├┤┬┴┼─│╭╮╰╯◇═'.includes(ch)) {
                    result += theme.codeBorder(ch);
                } else if ('▼▲▶◀'.includes(ch)) {
                    result += theme.accent(ch);
                } else if (ch === '╌') {
                    result += theme.dim(ch);
                } else {
                    result += chalk.hex(theme.text)(ch);
                }
            }
            return result;
        })
        .join('\n');
}

// ── Public API ───────────────────────────────────────────────

/**
 * Render Mermaid code as styled ASCII art.
 * Returns null if the diagram type is unsupported or parsing fails.
 */
export function renderMermaidAscii(code: string, theme: Theme, width: number): string | null {
    // Try flowchart
    const fc = parseFlowchart(code);
    if (fc) {
        const layers = assignLayers(fc.nodes, fc.edges);
        const isVert = fc.dir === 'TD' || fc.dir === 'TB' || fc.dir === 'BT';
        const ascii = isVert ? renderVertical(fc.dir, fc.nodes, fc.edges, layers) : renderHorizontal(fc.dir, fc.nodes, fc.edges, layers);

        return wrapInBox(ascii, ' flowchart', theme, width);
    }

    // Try sequence diagram
    const seq = parseSequenceDiagram(code);
    if (seq) {
        const ascii = renderSequenceDiagram(seq.participants, seq.messages, width - 4);
        return wrapInBox(ascii, ' sequence', theme, width);
    }

    return null;
}

/** Wrap rendered ASCII in a themed border box, sized to fit content */
function wrapInBox(ascii: string, subtitle: string, theme: Theme, minWidth: number): string {
    const rawLines = ascii.split('\n');
    const maxContentW = Math.max(0, ...rawLines.map(l => stringWidth(l)));
    // Box width: │ + space + content + space + │ = content + 4
    const boxW = Math.max(maxContentW + 4, minWidth);

    const labelText = ' mermaid ' + subtitle;
    const labelW = stringWidth(labelText);
    const label = theme.codeLang(' mermaid ') + theme.dim(subtitle);
    const headerDashes = Math.max(0, boxW - labelW - 2);
    const header = theme.codeBorder('┌') + label + theme.codeBorder('─'.repeat(headerDashes)) + theme.codeBorder('┐');
    const footer = theme.codeBorder('└') + theme.codeBorder('─'.repeat(Math.max(0, boxW - 2))) + theme.codeBorder('┘');

    const coloredLines = colorize(ascii, theme).split('\n');
    const innerW = boxW - 2; // columns between left │ and right │

    const body = rawLines
        .map((raw, i) => {
            const colored = coloredLines[i] ?? '';
            const pad = Math.max(0, innerW - stringWidth(raw) - 1); // -1 for left space
            return theme.codeBorder('│') + ' ' + colored + ' '.repeat(pad) + theme.codeBorder('│');
        })
        .join('\n');

    return [header, body, footer].join('\n');
}

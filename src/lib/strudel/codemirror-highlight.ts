/**
 * CodeMirror extension for Strudel code highlighting
 * Highlights currently playing code tokens in real-time
 */
import { StateEffect, StateField, RangeSetBuilder, Decoration, EditorView } from '@uiw/react-codemirror';
import type { DecorationSet } from '@codemirror/view';
import type { MiniLocation } from './engine';

// State effect to set all mini locations (from transpiler)
export const setMiniLocations = StateEffect.define<MiniLocation[]>();

// State effect to update which locations are currently active
export const setActiveLocations = StateEffect.define<Set<string>>();

// Store all mini locations as marks
const miniLocationsField = StateField.define<DecorationSet>({
    create() {
        return Decoration.none;
    },
    update(decorations, tr) {
        // Remap decorations when document changes
        if (tr.docChanged) {
            decorations = decorations.map(tr.changes);
        }

        for (const effect of tr.effects) {
            if (effect.is(setMiniLocations)) {
                const locations = effect.value;
                const marks: { from: number; to: number; id: string }[] = [];

                for (const [from, to] of locations) {
                    // Validate range
                    if (from >= 0 && to <= tr.newDoc.length && from < to) {
                        marks.push({ from, to, id: `${from}:${to}` });
                    }
                }

                // Sort by position
                marks.sort((a, b) => a.from - b.from);

                // Create decoration set
                const builder = new RangeSetBuilder<Decoration>();
                for (const mark of marks) {
                    builder.add(
                        mark.from,
                        mark.to,
                        Decoration.mark({
                            class: 'cm-strudel-location',
                            attributes: { 'data-loc-id': mark.id },
                        })
                    );
                }
                decorations = builder.finish();
            }
        }

        return decorations;
    },
    provide: field => EditorView.decorations.from(field),
});

// Store currently active location IDs
const activeLocationsField = StateField.define<Set<string>>({
    create() {
        return new Set();
    },
    update(active, tr) {
        for (const effect of tr.effects) {
            if (effect.is(setActiveLocations)) {
                return effect.value;
            }
        }
        return active;
    },
});

// Compute active highlights by combining locations and active state
const activeHighlights = EditorView.decorations.compute([miniLocationsField, activeLocationsField], state => {
    const locations = state.field(miniLocationsField);
    const activeIds = state.field(activeLocationsField);

    if (activeIds.size === 0) {
        return Decoration.none;
    }

    const builder = new RangeSetBuilder<Decoration>();
    const iter = locations.iter();

    while (iter.value) {
        const locId = iter.value.spec.attributes?.['data-loc-id'];
        if (locId && activeIds.has(locId)) {
            builder.add(
                iter.from,
                iter.to,
                Decoration.mark({
                    class: 'cm-strudel-active',
                })
            );
        }
        iter.next();
    }

    return builder.finish();
});

// CSS theme for highlights
const highlightTheme = EditorView.baseTheme({
    '.cm-strudel-location': {
        // Invisible by default, just marks the location
    },
    '.cm-strudel-active': {
        outline: '1.5px solid var(--strudel-highlight, #98c379)',
        borderRadius: '2px',
        backgroundColor: 'rgba(152, 195, 121, 0.15)',
    },
});

// Export the complete extension
export const strudelHighlightExtension = [miniLocationsField, activeLocationsField, activeHighlights, highlightTheme];

// Helper function to update mini locations
export function updateMiniLocations(view: EditorView, locations: MiniLocation[]): void {
    view.dispatch({
        effects: setMiniLocations.of(locations),
    });
}

// Helper function to update active locations
export function updateActiveLocations(view: EditorView, activeIds: Set<string>): void {
    view.dispatch({
        effects: setActiveLocations.of(activeIds),
    });
}

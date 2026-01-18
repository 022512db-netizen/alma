export interface Preset {
    id: string;
    name: string;
    description: string;
    category: 'rhythm' | 'melody' | 'ambient' | 'experimental';
    code: string;
}

export const presets: Preset[] = [
    // Rhythm presets
    {
        id: 'basic-kick',
        name: 'Basic Kick',
        description: 'Simple four-on-the-floor kick pattern',
        category: 'rhythm',
        code: `sound("bd bd bd bd")`,
    },
    {
        id: 'house-beat',
        name: 'House Beat',
        description: 'Classic house drum pattern',
        category: 'rhythm',
        code: `stack(
  sound("bd ~ bd ~"),
  sound("~ sd ~ sd"),
  sound("hh*4")
)`,
    },
    {
        id: 'breakbeat',
        name: 'Breakbeat',
        description: 'Funky breakbeat pattern',
        category: 'rhythm',
        code: `stack(
  sound("bd ~ ~ bd ~ ~ bd ~"),
  sound("~ ~ sd ~ ~ sd ~ sd"),
  sound("hh*8").gain(0.6)
)`,
    },
    {
        id: 'dnb-pattern',
        name: 'Drum & Bass',
        description: 'Fast-paced drum and bass rhythm',
        category: 'rhythm',
        code: `stack(
  sound("bd ~ ~ ~ bd ~ ~ ~").fast(2),
  sound("~ ~ sd ~ ~ ~ sd ~").fast(2),
  sound("hh*16").gain(0.5)
)`,
    },

    // Melody presets
    {
        id: 'simple-melody',
        name: 'Simple Melody',
        description: 'Basic melodic sequence',
        category: 'melody',
        code: `note("c4 e4 g4 e4")
  .s("sawtooth")
  .lpf(800)
  .decay(0.2)`,
    },
    {
        id: 'arpeggio',
        name: 'Arpeggio',
        description: 'Rising arpeggio pattern',
        category: 'melody',
        code: `note("c3 e3 g3 b3 c4 b3 g3 e3")
  .s("triangle")
  .lpf(1200)
  .decay(0.1)
  .fast(2)`,
    },
    {
        id: 'chord-progression',
        name: 'Chord Progression',
        description: 'Simple chord changes',
        category: 'melody',
        code: `note("<[c3,e3,g3] [f3,a3,c4] [g3,b3,d4] [c3,e3,g3]>")
  .s("sawtooth")
  .lpf(600)
  .decay(0.3)`,
    },
    {
        id: 'bass-line',
        name: 'Bass Line',
        description: 'Deep bass sequence',
        category: 'melody',
        code: `note("c2 ~ c2 ~ e2 ~ g2 ~")
  .s("sawtooth")
  .lpf(400)
  .decay(0.15)`,
    },

    // Ambient presets
    {
        id: 'pad-drone',
        name: 'Pad Drone',
        description: 'Atmospheric pad sound',
        category: 'ambient',
        code: `note("[c3,e3,g3,b3]")
  .s("sawtooth")
  .lpf(500)
  .decay(2)
  .sustain(0.8)
  .release(1)
  .slow(4)`,
    },
    {
        id: 'texture',
        name: 'Texture',
        description: 'Evolving sonic texture',
        category: 'ambient',
        code: `note("c4 d4 e4 g4".choose())
  .s("sine")
  .lpf(800)
  .decay(0.5)
  .pan(rand)
  .fast(0.5)`,
    },

    // Experimental presets
    {
        id: 'glitch',
        name: 'Glitch',
        description: 'Glitchy experimental pattern',
        category: 'experimental',
        code: `sound("bd sd hh cp")
  .fast(2)
  .sometimes(x => x.speed(2))
  .sometimes(x => x.rev())`,
    },
    {
        id: 'cyberpunk-bass',
        name: 'Cyberpunk Bass',
        description: 'Dark cyberpunk bass line',
        category: 'experimental',
        code: `note("c2 [e2 g2] c3")
  .s("sawtooth")
  .lpf(800)
  .decay(0.2)
  .sometimes(x => x.fast(2))
  .sometimes(x => x.lpf(400))`,
    },
    {
        id: 'polyrhythm',
        name: 'Polyrhythm',
        description: 'Complex polyrhythmic pattern',
        category: 'experimental',
        code: `stack(
  sound("bd").slow(3),
  sound("sd").slow(4),
  sound("hh").slow(5)
)`,
    },
];

export function getPresetsByCategory(category: Preset['category']): Preset[] {
    return presets.filter(preset => preset.category === category);
}

export function getPresetById(id: string): Preset | undefined {
    return presets.find(preset => preset.id === id);
}

export const defaultCode = `// Welcome to Live Coding!
// Type or modify the code below to create music

sound("bd sd hh sd")
`;

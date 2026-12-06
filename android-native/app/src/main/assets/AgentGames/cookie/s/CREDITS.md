# Cookie mini-game sounds: credits

Every file in `out/` was cut from one of the recordings below. All are licensed
Creative Commons 0 (public domain dedication,
https://creativecommons.org/publicdomain/zero/1.0/). The license was read from
each sound's Freesound page on 2026-12-06. No credit is legally required; this
list is kept for provenance.

The sources are Freesound's public high-quality MP3 previews (`raw/`). Processing,
done on this Mac with ffmpeg and `tools/cut.mjs`:
- mono at 44.1 kHz
- 60 Hz high-pass
- onset trimmed to 0.5 ms before the attack
- 0.5 ms fade-in, cosine fade-out
- peak normalized: -1 dBFS for one-shots, -6 dBFS for `stir` and `pour`, -12 dBFS for `simmer`
- 16-bit WAV

The loops (`stir`, `simmer`, `pour`) have an equal-power crossfade folded into
their end, so they repeat without a seam.

| Freesound id | Title | Author | URL | License | Output files (start in source) |
| --- | --- | --- | --- | --- | --- |
| 851574 | choc_unwrap_break | pbeare70 | https://freesound.org/people/pbeare70/sounds/851574/ | CC0 | snap01 (2.996 s), snap02 (4.578 s) |
| 660866 | Chocolate Crumble and Snapping / Cutting ( Moderately thick and hard dark chocolate ).wav | Finnssound | https://freesound.org/people/Finnssound/sounds/660866/ | CC0 | snap03 (18.320 s), snap04 (19.393 s) |
| 687282 | Pretzel snaps (food).m4a | ForSoundDesign | https://freesound.org/people/ForSoundDesign/sounds/687282/ | CC0 | crack01 (15.142 s), crack02 (7.423 s), crack03 (2.276 s) |
| 802590 | Shells Moving - Falling into a Teacup | JelloApocalypse | https://freesound.org/people/JelloApocalypse/sounds/802590/ | CC0 | drop01 (2.129 s), drop02 (3.145 s), drop03 (6.221 s), drop04 (1.551 s) |
| 269348 | Dry Beans In Plastic Bowl | PhilllChabbb | https://freesound.org/people/PhilllChabbb/sounds/269348/ | CC0 | dish01 (94.381 s) |
| 269347 | Dry Beans In Glass Bowl | PhilllChabbb | https://freesound.org/people/PhilllChabbb/sounds/269347/ | CC0 | dish02 (1.362 s) |
| 536089 | Nuts Drop Hazelnut | EminYILDIRIM | https://freesound.org/people/EminYILDIRIM/sounds/536089/ | CC0 | dish03 (1.080 s) |
| 634132 | Various Soup Plate Hits | Erbsland-Music | https://freesound.org/people/Erbsland-Music/sounds/634132/ | CC0 | drop05 (3.002 s) |
| 624746 | Stirring cereal with spoon.m4a | MinnyMelody | https://freesound.org/people/MinnyMelody/sounds/624746/ | CC0 | scrape01 (0.637 s), scrape02 (5.970 s) |
| 634130 | Stir Rock Candy in Glass | Erbsland-Music | https://freesound.org/people/Erbsland-Music/sounds/634130/ | CC0 | scrape03 (8.002 s) |
| 501736 | baking sheet lay down.WAV | cupido-1 | https://freesound.org/people/cupido-1/sounds/501736/ | CC0 | tap01 (3.916 s), tap02 (8.681 s) |
| 873911 | Putting item on counter | cb9382 | https://freesound.org/people/cb9382/sounds/873911/ | CC0 | place01 (0.566 s) |
| 459552 | Mac&cheese.wav | wmaresco | https://freesound.org/people/wmaresco/sounds/459552/ | CC0 | stir (loop, 51.0 s) |
| 730089 | Simmer | TravieDoodle | https://freesound.org/people/TravieDoodle/sounds/730089/ | CC0 | simmer (loop, 2.0 s) |
| 637004 | Liquid, Mud, Organic, viscous,Squishy, gloopy, low frecuency.wav | julianmateo_ | https://freesound.org/people/julianmateo_/sounds/637004/ | CC0 | pour (loop, 30.0 s) |

## What each recording is (from the author's description)

- **851574**: posh chocolate unwrapped and blocks broken off. Only the two clean breaks at the end are used.
- **660866**: a dark chocolate bar about 1 cm thick, snapped and cut.
- **687282**: pretzels snapped. Stands in for a firm biscuit cracking.
- **802590**: empty pistachio shells dropped into a ceramic teacup. Stands in for chocolate chips dropped into a dish.
- **269348**, **269347**, **536089**: single dry beans dropped into a small bowl, and a hazelnut dropped. A dull, short tap with no ring, standing in for one chocolate chip landing in the dish (a candy shell on ceramic rang like metal).
- **634132**: a ceramic soup plate tapped lightly.
- **624746**: dry crispy cereal stirred with a spoon in a ceramic bowl. Stands in for scraping chips.
- **634130**: rock candy stirred in a glass container.
- **501736**: a baking sheet laid down on a table.
- **873911**: a small object placed on a counter.
- **459552**: instant mac and cheese squished and stirred with a rubber spatula. Stands in for melted chocolate.
- **730089**: a pot of water just beginning to boil.
- **637004**: a viscous, gloopy mud-like liquid. Stands in for chocolate pouring.

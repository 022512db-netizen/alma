---
name: presentations
description: "Create, revise, and validate editable PowerPoint presentations. Use for PPT, PPTX, slide decks, presentations, pitches, reports, lessons, and any request involving an attached PowerPoint file."
allowed-tools:
  - PresentationCreate
  - PresentationUpsertSlide
  - PresentationValidate
  - PresentationRender
  - PresentationReview
  - PresentationInspectTemplate
  - PresentationListDesigns
  - Read
  - WebSearch
  - WebFetch
---

# Presentations

Create presentation files with Alma's durable presentation tools. Do not generate PowerPoint XML or use an ad-hoc script when these tools are available.

## Required workflow

1. Align on the audience, purpose, core message, desired slide count, and any required template or brand. If the request already answers these questions, proceed without asking again.
2. Inspect every supplied source. For an attached PPTX, call `PresentationInspectTemplate` before deciding whether it is a content source or a visual template. Preserve factual claims, numbers, units, labels, caveats, and citations. Never invent missing data.
3. Form a STORY contract: audience, purpose, one core message, and the narrative sequence.
4. Form a DESIGN contract: visual direction, image direction, density, fonts, colors, minimum title size, and minimum body size. A user-supplied template or brand always wins over defaults. Otherwise call `PresentationListDesigns` with the audience, topic, and tone. Offer four genuinely different directions when the user's visual intent is ambiguous; if the user has already specified a direction, select the best matching contract and continue.
5. Call `PresentationCreate` once.
6. Add slides one at a time with `PresentationUpsertSlide`. Pass the latest returned `revision` as `expected_revision`, then use the new returned revision for the next page. Every slide needs one clear purpose and a stable `layoutKey`. Each successful page atomically checkpoints the whole deck.
7. Call `PresentationValidate`. Fix every error and resolve warnings that affect readability.
8. Call `PresentationReview`. It renders the actual PPTX revision and uses the configured vision model for strict structured production QA. Repair every blocker and major issue using the returned slide and element IDs, then call `PresentationValidate` and `PresentationReview` again. Do not deliver while `passed` is false.
9. Deliver the generated `.pptx` file only after the final validation and `PresentationReview` pass. Use `PresentationRender` as an additional manual inspection tool when needed.

## Design standard

- Use a single composition rather than a grid of UI cards.
- Default to 42pt or larger for deck titles, 32pt for slide titles, and 17pt for body copy.
- Keep title slides minimal.
- Use native text, tables, charts, and diagrams so they remain editable.
- Use images for primary visual storytelling. Do not use decorative shapes as a substitute for meaningful imagery.
- Do not reuse the same image on multiple slides unless it is a background or brand asset.
- Avoid adjacent slides with the same layout. Vary scale, negative space, and visual rhythm across the deck.
- Write direct, natural copy. Avoid slogans, filler subtitles, unsupported conclusions, and formulaic three-part lists.
- Put source links and disclosures in speaker notes unless the user needs them visible on the slide.

## Failure behavior

- If a slide fails validation, repair that slide instead of rebuilding the entire deck.
- If the chosen chat model cannot inspect images, never pretend it reviewed rendered slides.
- Never hide missing sources, unsupported data, failed image generation, or an unavailable renderer.

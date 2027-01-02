# Phase 2 Layout Contract

Phase 2 establishes bounded, persistent document flow. It intentionally changes
documents that previously relied on overlapping sections or content extending
beyond the page boundary.

## Persistent Flow

Normal-flow state now belongs to the layout for the duration of a render.
Consecutive flow sections continue after prior content, including the prior
bottom margin. Explicit page breaks reset the cursor to the next page's content
box. Absolute elements and page-number overlays do not advance or reset normal
flow.

## Geometry

Page dimensions and margins must be finite and non-negative, page dimensions
must be positive, and every first/default page must have a positive content
width and height. Invalid geometry fails before PDF construction. CSS `@page`
and `@page :first` `size` declarations (named formats, orientation keywords,
single-length square boxes `<length>`, and two-length `<width> <height>` boxes
per CSS Paged Media Level 3 §7.1, honoring `!important`) determine the PDF
`/MediaBox` unless overridden programmatically on `RenderInput`
(`WithPageFormat`, `WithPageOrientation`, `WithPageSize`, `WithPageWidth`,
`WithPageHeight`).

Absolute blocks and tables must remain inside the physical page. Unsplittable
normal-flow content, such as an image taller than an empty content box, returns
a contextual overflow error. Long text is splittable and continues on later
pages.

## Tables

Column traversal, row measurement, and rendering use the same logical colspan
occupancy. A colspan that exceeds the remaining columns is invalid. Standard
HTML5 `<caption>`, `<thead>`, `<tbody>`, and `<tfoot>` table sections are
preserved in source order (`<caption>` populates the first-fragment table title
when no explicit `title` attribute is set, and `<tfoot>` rows append as trailing
body rows). Multi-line cells preserve all secondary child lines (`SubText`) as
well as nested inline children inside `<span>`/semantic tags.

Normal-flow tables paginate between rows in `O(N)` work per distinct page width:
table column layout and row heights are resolved once across the full table so
column widths stay aligned across every page fragment and are rebuilt only when
a subsequent page has a different content width (for example `@page :first` vs
`@page`). Leading rows originating from `thead` repeat on every fragment,
body-row order is preserved, and each row is rendered exactly once. A row that
cannot fit on a fresh page together with its repeated headers returns an error;
rows are not split internally. Table titles appear only on the first fragment.

## Text Continuation

Text blocks that exceed the available content height retain the text engine's
original wrapping, line spacing, `letter-spacing`, and `text-decoration` and
continue from the next page's content origin. Per-side borders slice across
fragments per CSS Fragmentation Level 3 (`box-decoration-break: slice`: left
and right borders span each fragment, top border renders on the first fragment,
and bottom border renders on the final fragment), and `dashed`/`dotted`/rounded
borders are preserved. Top spacing applies to the first fragment and bottom
spacing to the last. A single indivisible text/image band taller than an empty
page fails instead of looping or overflowing.

## CSS Box Model, Typography, and Flex Layout

- **Length units**: `pt`, `in` (`72pt`), `cm` (`72/2.54 pt`), and `mm`
  (`72/25.4 pt`) convert using CSS Values & Units Level 3 physical ratios.
  Unitless numbers and `px` map `1:1` to PDF points for backward compatibility.
  Non-finite values (`NaN`, `±Inf`) are rejected.
- **Spacing & visibility**: `margin` and `padding` support 1-, 2-, 3-, and
  4-value CSS shorthands as well as per-side overrides (including explicit `0`
  overrides on headings such as `h1 { margin: 0 }` and horizontal `margin: auto`
  centering/right-alignment), and stylesheet + HTML5 inline `style="..."`
  declarations cascade in W3C CSS Cascade Level 4 §6.1–6.2 origin and
  `!important` order (normal stylesheet < normal inline `style` < `!important`
  stylesheet < `!important` inline `style`, with CSS shorthands `padding`,
  `margin`, and `border` resetting earlier CSS-origin longhands while skipping
  `<svg>` subtrees, which apply SVG-native `style="..."` cascade rules).
  HTML5 sectioning containers (`<main>`, `<section>`, `<article>`, `<aside>`,
  `<nav>`, `<header>`, `<footer>`, `<div>`), headings (`<h1>`–`<h6>`), and lists
  (`<ul>`, `<ol>`, `<li>`) all honor `padding` and per-side `padding-*`. Explicit `0` offsets (`top: 0`,
  `bottom: 0`, `left: 0`, `right: 0`) and `bottom: <length>` on
  `position: absolute` elements anchor accurately to the page edges rather than
  falling back to the flow cursor. Replaced `<img>` elements preserve intrinsic
  pixel aspect ratios when `width` and/or `height` is omitted. Elements with
  `display: none`
  are excluded from document flow, flex containers, running headers/footers, and
  keep-with-next lookahead with zero height and zero margins.
- **Typography**: `line-height` accepts unitless multipliers, percentages, and
  explicit length units (`pt`, `px`, `mm`, `cm`, `in`) on both flow blocks and
  table cells. `text-transform` (`uppercase`, `lowercase`, `capitalize` using
  Unicode titlecase), `text-decoration` (`underline`, `line-through`), and
  `letter-spacing` apply consistently across measurement, wrapping, clipping,
  badges, multi-page continuation, and table cells. For built-in non-UTF8 PDF
  fonts (CP-1252 single-byte encoding), spacing and hard-breaking operate on
  single bytes rather than UTF-8 runes to preserve non-ASCII glyphs (`äöüß€`).
  Inline HTML text normalization collapses ASCII whitespace while preserving
  non-breaking spaces (`\u00a0`). Semantic HTML5 inline tags (`<strong>`,
  `<b>`, `<em>`, `<i>`, `<u>`, `<ins>`, `<s>`, `<del>`, `<code>`, including
  nested inline formatting) and block/cell lists (`<ul>` bullets and `<ol>`
  numbered items, honoring   `start`, `reversed`, `<li value="...">`, and programmatic `ElemUl`/`ElemOl`
  flow containers) are supported across document flow and table cells.
- **Font families & weights**: Comma-separated CSS `font-family` fallback lists
  (including quoted names and generic keywords `sans-serif`, `system-ui`,
  `ui-sans-serif`, `serif`, `ui-serif`, `monospace`, and `ui-monospace`)
  resolve to the primary PDF family before calling `gofpdf.SetFont` (including
  `<svg><text font-family="...">` when the base document font is a core PDF
  family). CSS Fonts Level 4 `font-weight` keywords (`normal`, `bold`,
  `lighter`, `bolder`) and numeric weights (`1`–`1000`, mapping `>= 600` to
  bold and `< 600` to normal, including `th { font-weight: normal }`) and
  `font-style: oblique`/`italic` normalize consistently across flow blocks,
  inline spans, `@page` margin boxes, SVG text, and table cells.
- **Flex rows**: `display: flex` arranges visible element children horizontally
  in a single row, ignoring HTML whitespace-only text nodes and `display: none`
  children, with support for `gap`, `justify-content` (`flex-start`, `center`,
  `flex-end`, `space-between`, `space-around`, `space-evenly`), `align-items`
  (`stretch` [default], `flex-start`, `center`, `flex-end`), and explicit child
  widths.
- **Tables & borders**: `border-collapse: separate` with `border-spacing`
  accounts for inter-row and outer spacing identically during rendering,
  `MeasureTableHeight`, and pagination. Flow blocks, spans, borders, `@page`
  margin boxes, and table cells share the full CSS/SVG color parser (`#RGB`,
  `#RGBA`, `#RRGGBB`, `#RRGGBBAA`, `rgb()`, `rgba()`, `hsl()`, `hsla()`,
  percentage/angle channels, and all standard CSS/SVG named colors, plus SVG
  1.1 §11.2 `url(#id) <fallback>` paint fallbacks), wrap text honoring
  `letter-spacing`,
  share identical subtext font sizing across measurement and rendering, and fall
  back safely when `CellFormatter` is `nil` (with explicit `padding: 0` or
  per-side `padding-*: 0` on `<td>`/`<th>` overriding table-level fallback
  `padding`). Box and per-side border shorthands
  distinguish omitted width (`border-top: solid #333` → default `1pt`) from
  explicit zero width (`border-top: 0 solid #333` → none), render `dashed` and
  `dotted` stroke patterns with immediate dash-pattern reset, and temporarily
  use `"square"` line caps on per-side borders (immediately restoring `"butt"`)
  so adjacent perpendicular hairlines meet cleanly at corners. Inline `<span>`
  boxes similarly honor 1/2/3/4-value `padding`, `border-radius`,
  `background-color`, and `solid`/`dashed`/`dotted` `border` (including
  border-only and child-bearing spans) without inheriting non-inherited box
  properties onto nested inline descendants. `<date-value>` accepts both
  `value="..."` and `v="..."` attributes with `YYYY-MM-DD` and RFC-3339
  timestamps, CSS Values & Units Level 3 §5.2 physical and root-relative
  lengths (`pt`, `px`, `pc`, `in`, `cm`, `mm`, `Q`, `rem`) across HTML/CSS and
  SVG, SVG font-relative `em`/`ex` lengths and percentage `font-size` resolved
  against inherited/computed `font-size` (SVG 1.1 §7.10 & §10.10), SVG
  `<text>`/`<tspan>` coordinate/offset lists (`x`, `y`, `dx`, `dy`), nested
  `<tspan>` subtrees, and `<style><![CDATA[...]]>`, ISO-4217 0/2/3-decimal minor units
  govern currency rounding, and BCP-47 locale lookups are case-insensitive with
  `-`/`_` normalization.

## Paged Media Margin Boxes & Running Elements

`@page` and `@page :first` support all six standard margin boxes (`@top-left`,
`@top-center`, `@top-right`, `@bottom-left`, `@bottom-center`, `@bottom-right`),
ignoring CSS comments (`/* ... */`) and unsupported named page preludes.

- Text margin boxes evaluate string literals (with single-pass W3C CSS Syntax
  Level 3 §4.3.7 hexadecimal character escapes such as `\00A9` and backslash
  unescaping), `counter(page)` and `counter(pages)` (including CSS Counter
  Styles `decimal`, `lower-roman`, `upper-roman`, `lower-alpha`/`lower-latin`,
  and `upper-alpha`/`upper-latin`) after the total page count is finalized,
  honoring `!important`, `font-family`, `font-size`, `font-weight`,
  `font-style`, `color`, `background-color`, `text-align`, 1/2/3/4-value
  `padding` shorthand, `padding-top`, `padding-right`, `padding-bottom`,
  `padding-left`, `border-top`, and `border-bottom`. `@page` and
  `@top-*`/`@bottom-*` tokens inside CSS string literals are ignored.
- `content: none` inside `@page :first` suppresses the corresponding slot
  inherited from `@page` on page 1.
- Running elements (`position: running(name)` referenced via
  `content: element(name)`) are compiled once into reusable PDF Form XObjects
  and stamped once per matching slot on each page without duplicating previously
  registered running elements.

## Semantic Verification

Layout regressions use `github.com/pdfcpu/pdfcpu` as a pinned test dependency.
Tests independently validate the page tree, extract decoded page content, and
assert page counts, section placement, header repetition, and exact once-only
row/text markers. Raw PDF byte snapshots are not used as layout contracts.
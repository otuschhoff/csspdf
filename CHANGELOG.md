# Changelog

All notable changes to `github.com/otuschhoff/csspdf` are documented in this
file and in the detailed per-version release notes under `docs/releases/`.

This project adheres to Semantic Versioning (`v0.x.y` pre-1.0 rules documented
in [docs/architecture/api-compatibility.md](docs/architecture/api-compatibility.md)).

## [v0.4.1](docs/releases/v0.4.1.md) - 2027-01-02

### Added
- CSS Cascade Level 4 `!important` precedence and shorthand resets (`padding`,
  `margin`, `border`), CSS Fonts Level 4 numeric `font-weight` (`1`–`1000`),
  `bolder`/`lighter`, `font-style: oblique`, and `system-ui`/`ui-*` generic
  families, CSS Color Level 3/4 `hsl()`/`hsla()`, single-length square `@page
  { size: <length>; }` boxes, and `@page` margin-box CSS Syntax Level 3 hex
  escapes (`\00A9`, `\2014`, `\20AC`), `background-color`, and 4-side `padding`.
- HTML5 `<main>`, `<section>`, `<article>`, `<aside>`, `<nav>`, `<h4>`–`<h6>`,
  `<s>`, `<del>`, `<ins>`, `<code>`, `<ol start reversed>`, `<li value>`,
  `<caption>` table titles, programmatic `ElemUl`/`ElemOl` flow blocks,
  `<date-value v="...">`, `padding` on headings/lists, `position: absolute;
  bottom: <length>`, and intrinsic `<img>` aspect-ratio sizing when `width` or
  `height` is omitted.
- SVG 1.1 §11.2 `url(#id) <fallback>` paints, `<style>`/inline `!important`
  cascade, source-order `<text>`/`<tspan>` chunking and `text-anchor` alignment,
  CP-1252 `<text>`/`<textPath>` encoding for core PDF fonts, core `font-family`
  resolution on `<svg><text>`, inverse `patternTransform` tile bounds, and exact
  SVG 1.1 §7.6 `transform` arity validation.

### Changed
- Cut `long-table` allocations by over 60% (`-11.88% B/op`, `-16.54%` cleaner
  PDF output bytes) via per-pass PDF font/color/stroke tracking and stack
  `[1]string` single-line cell buffers, alongside single-pass `CSSBundle`
  diagnostic reuse, lock-free dynamic `FuncMap` signature matching, single-map
  `DefaultTemplateFuncMapWithContext`, `encoding/json`-exact `map[string]any`
  `SourceData` normalization, `PageTemplateState` memoization, pure-ASCII
  CP-1252 bypass, `O(log N)` `clipToWidth`, `CompileAssets` font preloading, and
  a shared circular-ring single-flight `imageResourceCache` on `CompiledAssets`.

### Fixed & Security
- Made `imageResourceCache` and `SVGDocCache` single-flight loaders panic-safe
  so recovered panics never deadlock concurrent waiters or poison cache keys,
  isolated cached images by `(base, name, maxBytes, maxPixels)`, enforced
  trusted-mode font `SourceBytes` and SFNT/TTC header validation, added pre-copy
  `Raw`/`Text` byte checks and `io/fs` directory rejection, fixed padded
  `<span>` multi-page continuation bands and 3+ line `SubText` rendering, and
  aligned `pdfdump` literal/hex strings and delimiters with ISO 32000-1 §7.2–7.3.

## [v0.4.0](docs/releases/v0.4.0.md) - 2027-01-02

### Added
- Structured `log/slog` integration (`RenderInput.SlogLogger`, `WithSlogLogger`,
  `NewSlogLogger`) with structured warning attributes across CSS, layer, and
  partial-render diagnostics.
- CSS Paged Media `@top-*` / `@bottom-*` margin boxes with CSS Counter Styles
  (`decimal`, `lower-roman`, `upper-roman`, `lower-alpha`, `upper-alpha`) and
  `@page :first` `content: none` suppression.
- HTML5 inline `style="..."` attribute cascade, semantic inline tags
  (`<strong>`, `<b>`, `<em>`, `<i>`, `<u>`), `<ul>`/`<ol>` lists, `<tfoot>`
  table sections, `display: flex` row layout (`gap`, `justify-content`,
  `align-items`), `border-collapse: separate` with `border-spacing`,
  `dashed`/`dotted` and sliced continuation borders, and full CSS/SVG color
  parsing (`rgb()`, `rgba()`, `#RGBA`, `#RRGGBBAA`, and standard named colors).
- SVG `<clipPath><use href="#..."/>`, `clipPathUnits="objectBoundingBox"`,
  `<mask maskContentUnits="objectBoundingBox">`, `stop-color="currentColor"`,
  `stop-opacity`, `<pattern>`/`<linearGradient>`/`<radialGradient>` unit
  inheritance, and SVG 2 marker angle units (`rad`, `grad`, `turn`).
- BCP-47 case-insensitive locale matching (`de-AT`, `en_US`), `*time.Time` and
  RFC-3339 date formatting, expanded ISO-4217 0/2/3-decimal currency rounding,
  and nested dotted paths plus `[]map[string]any` in `sumNumbers`.
- Isolated `tools/go.mod` CI tool pinning, PR `benchstat` allocation-regression
  gate (`scripts/check-bench-allocs.sh`), and Dependabot configuration.

### Changed
- Upgraded minimum Go toolchain to `1.26.12` and refreshed all dependencies.
- Reduced per-render allocations and latency via `O(N)` table pagination,
  single-pass `CSSBundle` compilation, pre-compiled CSS declaration attributes,
  lock-free static template execution, `O(1)` section `Source`/`i18n` sharing,
  per-render `ImageResource` memoization, SVG raster XObject deduplication,
  128-bit ASCII `FontGlyphRegistry` bitset, `O(log N)` `<textPath>` lookup,
  zero-copy `fileout.WriteAtomically`, and `SVGDocCache` concurrent parse
  coalescing + ring-buffer FIFO eviction.

### Fixed & Security
- Preserved `@page { size: ... }` and `@page :first { size: ... }` dimensions
  when programmatic `RenderInput` page overrides are unset, and honored inline
  `<span>` `padding`/`border-radius` and `td { padding: 0 }`.
- Enforced `RenderLimits.ImageBytes` and `RenderLimits.ImagePixels` in trusted
  as well as confined mode, capped table columns at 1000 (`colspan` OOM DoS
  fix), capped `FormatFloat` precision at 100 decimals, bounded `csspdf dom-parse`
  input/output bytes and DOM depth, normalized all-zero SVG `stroke-dasharray`
  per ISO 32000-1 §8.4.3.6, and hardened ISO 32000-1 stream/XRef parsing in
  `internal/pdfdump`.

## [v0.3.6](docs/releases/v0.3.6.md) - 2026-12-22
- Fixed potential integer overflow in payload target path validation capacity
  preallocation.

## [v0.3.5](docs/releases/v0.3.5.md) - 2026-12-21
- Guarded Douceur CSS parser against unexpected semicolons in rule preludes.

## [v0.3.4](docs/releases/v0.3.4.md) - 2026-12-20
- Pre-resolved `*i18n.I18n` and added panic recovery in `CompileAssetsContext`,
  plus context cancellation checks across layout loops.

## [v0.3.3](docs/releases/v0.3.3.md) - 2026-12-20
- Added concurrency-safe `CompiledAssets` (`CompileAssets`, `CompileAssetsContext`,
  `RenderToWriterContext`, `RenderToBytesContext`) and SVG pixel/byte limits.

## [v0.3.2](docs/releases/v0.3.2.md) - 2026-12-19
- Hardened SVG `<style>` CSS selectors, gradient/pattern bounds, and CI gates.

## [v0.3.1](docs/releases/v0.3.1.md) - 2026-12-19
- Added Tier-2 inline SVG support (`<style>`, `<pattern>`, `<marker>`, `<mask>`,
  `<image>` data URIs, and `<textPath>`).

## [v0.3.0](docs/releases/v0.3.0.md) - 2026-12-18
- Added native vector inline `<svg>` compilation into PDF Form XObjects.

## Earlier Releases
- [v0.2.2](docs/releases/v0.2.2.md) · [v0.2.1](docs/releases/v0.2.1.md) ·
  [v0.2.0](docs/releases/v0.2.0.md) · [v0.1.0](docs/releases/v0.1.0.md)

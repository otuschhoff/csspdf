# Phase 3 Security and Operational Contract

Phase 3 provides enforceable resource and availability boundaries. It does not
turn Go templates or in-process rendering into a hostile-code sandbox.

## Resource Modes

`WithConfinedResourceRoot(root)` resolves file-backed sources, images, i18n,
and fonts beneath one authorized root. Absolute paths, parent traversal,
symlink escape, leading/trailing whitespace, NUL bytes, directories, and
unsupported image/font files fail. Authorized files are checked against
`maxBytes` via `Stat()` before reading (with overflow-safe `math.MaxInt64`
`LimitReader` defense-in-depth, explicit directory rejection on both host and
`io/fs` sources, and pre-copy byte-limit checks on in-memory `Raw`/`Text`
sources), read once (with normalized font deduplication, stack-allocated
deduplicated image candidate lookups, and panic-safe single-flight coalescing
keyed by base directory and `ImageBytes`/`ImagePixels` budgets), and
images/fonts are passed to gofpdf as bytes.

Legacy APIs use trusted host-file access for compatibility. Applications should
use `WithTrustedFileAccess()` when that unrestricted policy is intentional.
Caller-provided `io/fs` values remain caller-owned trust boundaries.

## Render Budgets

`RenderLimits` has nonzero defaults for source and expanded-template bytes
(enforced on templates, stylesheets, JSON payloads, and TTF/OTF/TTC font files
across both confined and trusted resource modes, alongside SFNT/TTC magic-byte
validation), compressed image bytes, decoded pixels (enforced uniformly across
both confined and trusted resource modes for HTML `<img>` and SVG `<image>`),
cumulative nodes and rows, nesting depth, pages, and output bytes. Table column inference
and `<colgroup>` parsing
additionally cap tables at 1000 columns (matching HTML5 §4.9.11 `colspan`) and
use overflow-safe span validation to prevent small-input `colspan` OOM DoS.
Zero selects the default; negative limits fail. Over-limit rendering returns
`*BudgetError` (populating both `Limit` and overflow-safe `Actual` across
source, template-output, complexity, and PDF-output stages) and file output
remains atomic.

## Cancellation

`RenderContext`, `RenderWithInputContext`, `RenderToFileContext`,
`RenderToWriterContext`, and `RenderToBytesContext` accept cancellation.
Checks occur before preparation, while reading and expanding sources, between
flow elements and pages, and before output. Custom functions and some backend
operations are not preemptible; hard deadlines require process isolation.

## CSS and SVG Parsing

CSS tokens are validated before stylesheet preparation, support analysis, and
page-settings parsing. A semicolon outside a declaration block or an at-rule
terminator returns a CSS parse error instead of hanging the underlying parser.
Quoted strings, comments, and valid at-rule terminators are unaffected.

Inline `<svg>` parsing and rendering enforce `svgpdf.Limits` for element nodes,
tree depth, `<style>` bytes, `<use>`/`<marker>` cycles and expansion count,
`<pattern>` tile count and overflow-safe tile ranges, `<image>` bytes/pixels,
and path/polygon/polyline command counts (`MaxPathCommands` bounds both
`<path d="...">` — requiring an initial `M`/`m` `moveto` and capping elliptical
arc segment expansion — and `<polygon>`/`<polyline>` `points` lists, which
truncate at the first invalid token per SVG 1.1 §9.8.1), strict unitless
`viewBox` parsing (§7.7), `<length>`/`<percentage>` `stroke-dasharray` parsing
(§11.4), and context
cancellation propagated through node and `<textPath>` loops. Numeric template
value elements (`<currency-value>`, `<duration-value>`, `<man-days-value>`),
table/column/element widths and percentages, `@page` size declarations, SVG
color/opacity/gradient/marker/transform/viewBox parsers (including singular
`skewX`/`skewY` angles, zero/negative radial radii, and overflowing matrix or
gradient coordinates), and CSS length parsers reject non-finite (`NaN`, `±Inf`)
and post-scale overflowing values. `Formatter.FormatFloat` caps fractional
precision at 100 decimal places to prevent multi-gigabyte string allocations
from extreme template arguments, and `csspdf dom-parse` bounds input file
bytes, rendered template output bytes, DOM print depth, and non-TTY ANSI
emission.

## PDF Inspection

The canonical PDF dumper limits input bytes and per-stream Flate expansion
(with overflow-safe `math.MaxInt64` guards), matches indirect objects across all
non-negative generation numbers (`<obj> <gen> obj`, ISO 32000-1 §7.3.10),
extracts stream payloads per
ISO 32000-1 §7.3.8.1 (matching token-bounded `stream` keywords, honoring
integer `/Length` when `endstream` immediately follows, and stripping at most a
single framing EOL on fallback so binary streams ending in whitespace bytes
never truncate), respects PDF literal strings inside nested dictionaries and
arrays, validates XRef `/W` widths (`0..8` bytes per field), `/DecodeParms`
`/Predictor` values (`1` or PNG `10..15` per ISO 32000-1 §7.4.4.3 Table 10,
including single-element `/DecodeParms` arrays) and positive `/Columns`, and
`/Index`/`/Size` object IDs and entry counts against negative values and signed
integer overflow, and writes to an injected `io.Writer`
(emitting ANSI color only when targeting a TTY `os.Stdout`). Decompression
errors are returned. Both Go commands delegate to this implementation.

## Service Deployment

Services must set a confined root and explicit workload-specific limits, bound
worker concurrency and queue depth, and isolate rendering from credentials and
unnecessary network/filesystem access. Use OS/container CPU, memory, and time
limits for hostile workloads.
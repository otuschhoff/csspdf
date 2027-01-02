# Architecture Boundaries

This document defines package responsibilities and dependency direction checks
that are enforced by `scripts/check-maintainability.sh`.

## Package Responsibilities

- `csspdf`
- Public API, input normalization, and render orchestration.
- May compose internal packages; internal packages must not import it.
- Owns public compatibility adapters, including legacy profile-template names;
	generic internal layout remains profile-neutral.

- `internal/templating`
- Template execution/parsing and CSS/page/docflow parsing only.
- No business orchestration or PDF rendering dependencies.

- `internal/flowrender`
- Adapter layer: named template + CSS => PDFDOM element flow.
- No business orchestration imports.

- `internal/pdfdom`
- PDF-oriented document node model and HTML-to-node conversion.
- No public API or orchestration dependencies.

- `internal/pdfrender`
- Low-level PDF/layout rendering primitives, document flow, tables, text engine,
  and built-in vector templates.

- `internal/svgpdf`
- Native SVG-to-PDF vector compiler (Form XObjects via `gofpdf`).
- Leaf package; must not import root `csspdf`, `internal/pdfdom`,
  `internal/pdfrender`, or `internal/templating`.

- `internal/format` and `internal/i18n`
- Generic formatting and translation support.
- No dependency on rendering orchestration.

- `internal/limit`
- Shared sentinel error for complexity and resource budget enforcement.
- Leaf package with no internal imports.

- `internal/pdfdump`
- Diagnostic PDF inspection used by repository commands.

- `internal/fileout`
- Atomic file replacement mechanics, including temporary-file cleanup and
	permission preservation.
- Standard-library-only leaf package; it must not import the root package or
	rendering packages.

- `github.com/otuschhoff/gofpdf`
- External PDF backend pinned as a module dependency. Backend implementation
	changes and focused regression tests belong in the fork repository.

## Enforced Import Rules

Both `scripts/check-maintainability.sh` and `depguard` in `.golangci.yml`
enforce package dependency direction:

- `internal/templating` must not import `internal/pdfrender`,
  `internal/flowrender`, or `internal/pdfdom`
- `internal/pdfdom` must not import `internal/pdfrender` or
  `internal/flowrender`
- `internal/flowrender` must not import `internal/pdfrender`
- `internal/fileout` must not import `github.com/otuschhoff/csspdf`
- `internal/svgpdf` must not import `github.com/otuschhoff/csspdf`
- `internal/limit` must not import `github.com/otuschhoff/csspdf`
- `internal/i18n` must not import `github.com/otuschhoff/csspdf`
- `internal/format` must not import `internal/pdfrender`, `internal/pdfdom`,
  `internal/flowrender`, or `internal/templating`

- `examples/` contains reference profile data and assets, not a Go package or
	a dependency layer.

Go's `internal` package rule prevents external consumers from importing any
internal package. The external-consumer fixture additionally compiles the
supported `csspdf` API from a separate module at the minimum Go version.

## Internal File Organization Conventions

- `csspdf` (root package) groups files by responsibility prefix (`api_*`,
  `assets_*`, `payload_*`, `render_*`, `template_*`) without single-function
  micro-files.
- `internal/templating` separates CSS tokenization/prelude validation
  (`css_parser.go`), selector compilation & attribute mapping
  (`css_stylesheet.go`), property support diagnostics (`css_support.go`),
  CSS value parsers (`css_values.go`), HTML DOM traversal (`html_dom.go`),
  `@page` rules (`page_css.go`, `page_margin_boxes.go`), and bounded template
  execution (`execute.go`).
- `internal/pdfrender` separates core layout/flow (`layout.go`,
  `flow_renderer.go`, `flow_spacing.go`, `flow_state.go`), templates
  (`templates.go`), page margin boxes & running elements
  (`page_margin_boxes.go`), text engine & typography (`text_engine.go`,
  `text_layout.go`, `text_typography.go`, `text_plan_render.go`,
  `text_continuation.go`), box model & flex layout (`box_spacing.go`,
  `border_style.go`, `flex_layout.go`), color & image/SVG resolution
  (`color.go`, `image_resolve.go`, `svg_render.go`), and table
  layout/rendering (`table_*.go`).

## Maintainability Budgets

Default thresholds (can be overridden by env vars):

- Cyclomatic complexity (`MAX_CYCLO`): `16` (paired with `gocognit: 20` and
  `nestif: 4` in `.golangci.yml` to discourage artificial micro-helpers while
  keeping nesting shallow)
- Function length in non-test Go files (`MAX_FUNC_LINES`): `80`
- Go file length (`MAX_FILE_LINES`): `550`

## Local Usage

```sh
scripts/check-maintainability.sh
```

`scripts/check-maintainability.sh` defaults to `CHECK_SCOPE=all` (and resolves
`gocyclo` automatically via `tools/go.mod` when not installed globally),
enforcing complexity, file-length, function-length, and package-isolation
budgets across every owned Go file in CI and locally. Use `CHECK_SCOPE=worktree`
or `CHECK_SCOPE=changed` when inspecting only local or branch diffs.

All scopes include root-level Go files when those files are selected. Dependency
source is outside this repository and therefore outside these budgets.

Run the complete build/test/security gate and allocation-regression check
separately:

```sh
scripts/check-quality.sh
scripts/check-bench-allocs.sh
```

## Static Analysis Policy

`.golangci.yml` (executed via the custom `nilaway`-enabled `golangci-lint`
binary in CI) and `scripts/check-quality.sh` (using tool versions pinned in
`tools/go.mod`) enforce `staticcheck`, `errcheck` (including type assertions),
`sloglint`, `gocyclo`, `funlen`, `depguard` package boundaries, and
`errorwrapcheck`. `scripts/errcheck-excludes.txt` and `.golangci.yml` list the
only functions whose results may be ignored; each entry carries a reason.
Explicit blank assignments (`_ = f()`) are permitted and mark a deliberate
decision; write-side `Close` calls are not excluded and must be checked. The
backend repository owns its implementation-level analysis and regression gates.

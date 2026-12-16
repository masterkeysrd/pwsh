# AGENTS.md

Repository instructions for coding agents working in `github.com/masterkeysrd/pwsh`.

## Project Focus & Boundaries

- **Current scope:** Pure-Go `syntax` package (zero runtime dependencies, Go `1.26`) replacing a `pwsh` / `powershell.exe` worker for **policy checks and sandboxing** across both **Windows PowerShell 5.1** and **PowerShell 7.x**.
- **Keep `syntax` decoupled:** Do not add runtime dependencies to `go.mod` (`tool` entries like `stringer` are codegen-only).
- **Local planning file:** `pwsh.md` in the repository root holds the detailed architecture and milestone plan and is intentionally ignored via `.git/info/exclude`. Do not stage or commit `pwsh.md`.

## Essential Commands

Verified against `.github/workflows/ci.yml` and `go.mod`:

```sh
# Regenerate token_string.go after modifying token constants in syntax/tokens.go
go generate ./...

# Formatting, static analysis, and unit tests (run in CI on Linux/Windows/macOS)
gofmt -l .
go vet ./...
go test -race -v ./...

# Targeted single test in syntax
go test -race -v ./syntax -run TestName

# Differential oracle tests against native PowerShell parser (powershell.exe / pwsh)
go test -tags=oracle -v ./syntax/...

# Fuzzing
go test -fuzz=FuzzParse -fuzztime=30s ./syntax
```

## Architecture & Parser Invariants

- **Parser-driven lexer:** PowerShell switches between **Command Mode** and **Expression Mode** depending on statement start and context. The lexer must be driven by the parser rather than acting as a context-free tokenizer.
- **Zero parser differentials (security-critical):** Any difference between this parser and PowerShell's `System.Management.Automation.Language.Parser` is a policy-bypass bug. Always verify tricky grammar rules against real `powershell.exe` (5.1) and/or `pwsh` (7.x) via the `oracle` build tag.
- **Fail-closed & bounded:** Never silently drop unrecognized tokens; return structured `ParseError`s. Enforce configurable `MaxDepth` and `MaxInputBytes` limits to prevent DoS on adversarial inputs.
- **Version-strict parsing:** Respect `LangVariant` (`LangPS51`, `LangPS70`, `LangPS74`):
  - Reject PS 7+ syntax (`&&`, `||`, `?:`, `??`, `??=`, `?.`, trailing `&`, `clean`) when parsing under `LangPS51`.
  - Match exact 5.1 vs. 7.x lexical rules (e.g. `` `u{...} `` is literal `u` in PS 5.1; `$x?` is a valid variable name so null-conditional `?.` applies only after `}` or `)`).
- **Mandatory obfuscation & execution-surface coverage:**
  - Normalize backtick escapes, Unicode dashes (`–`, `—`, `―`), and smart quotes (`‘’`, `“”`) identically to PowerShell.
  - Track token whitespace adjacency (`SpaceBefore`) in command mode so unspaced tokens merge into a single compound argument.
  - Parse redirections (`1`–`6`, `*`, merges `2>&1`..`6>&1`/`*>&1`) mid-command and trailing, while matching native PowerShell where a leading `>` at command-name position is a bareword command name.
  - Ensure `Walk` descends into every executable surface: `$(...)` inside double-quoted strings, here-strings, and compound words; scriptblocks `{...}`; `@splat`; `&`/`.` invocation operators; `--%` stop-parsing tails; and `.NET` static/member calls (`[Type]::Method(...)`).

## Code & Repo Conventions

- Follow `.editorconfig` (tabs in `.go`, spaces in YAML/JSON/Markdown, LF line endings).
- Keep public APIs small and idiomatic in the style of `mvdan.cc/sh/v3/syntax` (`Pos`, `Node`, `ParserOption`, `Walk`).
- Any new grammar feature or bug fix in `syntax` should add:
  1. Unit tests covering both `LangPS51` and `LangPS74` (where relevant).
  2. Differential oracle test cases in `oracle_test.go` (`//go:build oracle`).
  3. Security/bypass regression tests if the change affects command resolution, quoting, redirections, or dynamic dispatch.

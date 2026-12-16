# pwsh

[![CI](https://github.com/masterkeysrd/pwsh/actions/workflows/ci.yml/badge.svg)](https://github.com/masterkeysrd/pwsh/actions/workflows/ci.yml)
[![Upstream Drift](https://github.com/masterkeysrd/pwsh/actions/workflows/upstream-drift.yml/badge.svg)](https://github.com/masterkeysrd/pwsh/actions/workflows/upstream-drift.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/masterkeysrd/pwsh.svg)](https://pkg.go.dev/github.com/masterkeysrd/pwsh)
[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD_3--Clause-blue.svg)](LICENSE)

A pure-Go PowerShell parser and syntax toolkit inspired by [`mvdan.cc/sh`](https://github.com/mvdan/sh).

`github.com/masterkeysrd/pwsh` eliminates the need to spawn a `pwsh` or `powershell.exe` worker process just to parse PowerShell commands and scripts. It is built from the ground up with **zero runtime dependencies**, **fail-closed security semantics**, and **verified parity** with PowerShell's native `System.Management.Automation.Language.Parser` across both **Windows PowerShell 5.1** and **PowerShell 7.x**.

> **Status:** The `syntax` package is ready for parsing, AST inspection, policy checks, and sandboxing across Windows PowerShell 5.1 and PowerShell 7.x.

---

## Why `pwsh`?

Inspecting or validating PowerShell commands from Go typically requires running a persistent PowerShell worker or shelling out to `pwsh`—adding startup latency, memory overhead, platform dependencies, and process-lifecycle complexity.

`pwsh` provides a native Go alternative built for:

- **Policy engines & command allow/deny lists** — inspect commands, arguments, pipelines, redirections, splatting, and dynamic dispatch without executing a single line of PowerShell.
- **Sandboxing & security tooling** — resist common PowerShell parser-differential bypasses (backtick and `` `u{...} `` obfuscation, Unicode dashes/smart quotes, mid-command and trailing redirections, nested `$(...)` inside strings/here-strings/compound words, dot-sourcing, `--%` stop-parsing, and direct `.NET` static calls).
- **Static analysis & future tooling** — preserve exact byte/line/column spans, comments, and structured AST nodes modeled after PowerShell's official AST.

---

## Design Goals

- **Zero runtime dependencies:** Standard library only (`go 1.26`; `stringer` in `go.mod` is codegen-only via Go's `tool` directive).
- **Dual-mode accuracy:** Parser-driven lexer handling PowerShell's context-sensitive **Command Mode** vs. **Expression Mode**, whitespace-sensitive compound arguments, and recursive `$(...)` interpolation.
- **Fail-closed & bounded:** Returns structured `*ParseError`s on malformed or version-unsupported syntax, with configurable recursion (`MaxDepth`) and input size (`MaxInputBytes`) limits to defend against adversarial inputs.
- **Version-aware:** Explicit language variants (`LangPS51`, `LangPS70`, `LangPS74`, `LangLatest`) so scripts targeting Windows PowerShell 5.1 vs. PowerShell 7.x are parsed according to their exact grammar rules.
- **Oracle-verified:** Tested offline against 394 dual-version golden cases extracted from `PowerShell/PowerShell`, live against both `powershell.exe` (5.1) and `pwsh` (7.x), swept across 320 Microsoft shipping modules, and continuously fuzzed with Go's native fuzzer.

---

## Packages & Roadmap

| Package | Status | Purpose |
| :--- | :--- | :--- |
| `syntax` | **Ready** | Lexer, AST, parser, `Walk` visitor, `DebugPrint`, policy helpers (`StaticName`, `StaticValue`, `StaticTargetType`, etc.), and version-aware validation. |
| `syntax` (`Printer`) | Planned | Lossless formatter (`pwshfmt`) built on top of the `syntax` AST. |
| `wildcard` / `interp` | Future | Optional wildcard matcher and embeddable sandboxed runtime, kept decoupled from `syntax`. |

---

## Installation & Usage (`syntax`)

```sh
go get github.com/masterkeysrd/pwsh/syntax
```

```go
package main

import (
	"fmt"
	"log"

	"github.com/masterkeysrd/pwsh/syntax"
)

func main() {
	parser := syntax.NewParser(
		syntax.Variant(syntax.LangPS74),
		syntax.MaxDepth(128),
	)

	src := `Get-ChildItem -Path C:\Temp | Select-Object -First 5; [System.Diagnostics.Process]::Start("cmd.exe")`
	script, err := parser.ParseString(src, "input.ps1")
	if err != nil {
		log.Fatal(err)
	}

	syntax.Walk(script, func(n syntax.Node) bool {
		switch node := n.(type) {
		case *syntax.Command:
			name, isStatic := node.StaticName()
			fmt.Printf("command=%q static=%v dotSourced=%v splat=%v\n",
				name, isStatic, node.IsDotSourced(), node.HasSplat())
		case *syntax.InvokeMemberExpr:
			typ, hasType := node.StaticTargetType()
			mem, hasMem := node.StaticMemberName()
			fmt.Printf("invoke static=%v type=%q(%v) member=%q(%v)\n",
				node.IsStatic(), typ, hasType, mem, hasMem)
		}
		return true
	})
}
```

> **Concurrency:** A `*syntax.Parser` is safe to reuse sequentially across calls, or wrap `syntax.NewParser(...)` in a `sync.Pool` for concurrent goroutines.

---

## Performance

Measured on `windows/amd64` (Intel Core i9-11900H, Go 1.26) using per-parse slab allocation and ASCII zero-alloc lexer fast paths:

| Benchmark | Time / op | Throughput | Bytes / op | Allocs / op |
| :--- | ---: | ---: | ---: | ---: |
| `BenchmarkParseSimpleCommand` (106 B pipeline) | ~3.1 µs | ~34 MB/s | 2,912 B | 16 |
| `BenchmarkParseComplexScript` (1.4 KB advanced function) | ~30.9 µs | ~46 MB/s | 22,976 B | 128 |

Run locally with:

```sh
go test -bench=. -benchmem -run=^$ ./syntax
```

---

## Supported PowerShell Versions

| Feature | Windows PowerShell 5.1 (`LangPS51`) | PowerShell 7.x (`LangPS70` / `LangPS74`) |
| :--- | :---: | :---: |
| Commands, pipelines, redirections (`1`–`6`, `*`), `--%` | Yes | Yes |
| Variables (`$var`, `${...}`, `$:var`), splatting (`@var`, `@using:var`), strings, here-strings, `$(...)` | Yes | Yes |
| Control flow, functions, `param()`, attributes, `using`, `data`, `class`/`enum` | Yes | Yes |
| Assembly-qualified & generic types, `.Where{...}`/`.ForEach{...}` | Yes | Yes |
| Trailing background `&`, Unicode escapes `` `u{...} ``, PS 7 numeric suffixes (`0b`, `u`/`us`/`n`) | Strict 5.1 behavior | Yes |
| Pipeline chains (`&&`, `\|\|`), ternary (`?:`), `??` / `??=`, `?.`, `?[` | Rejected (`ParseError`) | Yes |
| `clean { ... }` named block, generic method type arguments | Bareword / rejected | Yes (`LangPS74`) |

---

## Development & Testing

Requires **Go 1.26+**.

```sh
# Regenerate token stringers & operator marshalers after editing syntax/tokens.go
go generate ./...

# Format check, static analysis, and unit + offline golden tests (PS 5.1 & PS 7.x)
gofmt -l .
go vet ./...
go test -race -v ./...
```

### Live Differential Oracle Tests

Oracle tests compare `syntax` directly against PowerShell's native `[System.Management.Automation.Language.Parser]::ParseInput(...)`. They automatically detect `powershell.exe` (Windows PowerShell 5.1) and/or `pwsh` (PowerShell 7.x) on `PATH`:

```sh
go test -tags=oracle -v ./syntax/...
```

To refresh the offline golden snapshot (`syntax/testdata/official_parser_cases.json`) from upstream `PowerShell/PowerShell`:

```sh
go run ./syntax/gen_corpus.go -strict-dogfood
```

### Fuzzing

```sh
go test -fuzz=FuzzParse -fuzztime=30s ./syntax
```

---

## License

Licensed under the [BSD 3-Clause License](LICENSE).

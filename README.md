# pwsh

[![CI](https://github.com/masterkeysrd/pwsh/actions/workflows/ci.yml/badge.svg)](https://github.com/masterkeysrd/pwsh/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/masterkeysrd/pwsh.svg)](https://pkg.go.dev/github.com/masterkeysrd/pwsh)
[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD_3--Clause-blue.svg)](LICENSE)

A pure-Go PowerShell parser and syntax toolkit inspired by [`mvdan.cc/sh`](https://github.com/mvdan/sh).

`github.com/masterkeysrd/pwsh` eliminates the need to spawn a `pwsh` or `powershell.exe` worker process just to parse PowerShell commands and scripts. It is designed from the ground up with **zero external dependencies**, **fail-closed security semantics**, and **high-fidelity parity** with PowerShell's native `System.Management.Automation.Language.Parser` across both **Windows PowerShell 5.1** and **PowerShell 7.x**.

> **Status:** Early active development. Initial work is focused exclusively on the `syntax` package for policy checks, static analysis, and sandboxing.

---

## Why `pwsh`?

Inspecting or validating PowerShell commands from Go typically requires running a persistent PowerShell worker or shelling out to `pwsh`—adding startup latency, memory overhead, platform dependencies, and process-lifecycle complexity.

`pwsh` provides a native Go alternative built for:

- **Policy engines & command allow/deny lists** — inspect commands, arguments, pipelines, redirections, splatting, and dynamic dispatch without executing a single line of PowerShell.
- **Sandboxing & security tooling** — resist common PowerShell parser-differential bypasses (backtick obfuscation, Unicode dashes/smart quotes, leading/mid-command redirections, nested `$(...)` inside strings and here-strings, dot-sourcing, and direct `.NET` static calls).
- **Static analysis & future tooling** — preserve exact byte/line/column spans, comments, and structured AST nodes modeled after PowerShell's official AST.

---

## Design Goals

- **Zero dependencies:** Standard library only (`go 1.26`).
- **Dual-mode accuracy:** Parser-driven lexer that handles PowerShell's context-sensitive **Command Mode** vs. **Expression Mode**, whitespace-sensitive compound arguments, and recursive `$(...)` interpolation.
- **Fail-closed & bounded:** Returns structured parse errors on malformed or version-unsupported syntax, with configurable recursion (`MaxDepth`) and input size (`MaxInputBytes`) limits to defend against adversarial inputs.
- **Version-aware:** Explicit language variants (`LangPS51`, `LangPS70`, `LangPS74`) so scripts targeting Windows PowerShell 5.1 vs. PowerShell 7.x are parsed according to their exact grammar rules.
- **Oracle-verified:** Continuously tested against real `powershell.exe` (5.1) and `pwsh` (7.x) parsers via differential tests and Go's built-in fuzzer.

---

## Packages & Roadmap

| Package | Status | Purpose |
| :--- | :--- | :--- |
| `syntax` | In progress | Lexer, AST, parser, `Walk` visitor, policy helpers (`StaticName`, `StaticValue`, etc.), and version-aware validation. |
| `syntax` (`Printer`) | Planned | Lossless formatter (`pwshfmt`) built on top of the `syntax` AST. |
| `wildcard` / `interp` | Future | Optional wildcard matcher and embeddable sandboxed runtime, kept decoupled from `syntax`. |

---

## Planned Usage (`syntax`)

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

	script, err := parser.ParseString(`Get-ChildItem -Path C:\Temp | Select-Object -First 5`, "input.ps1")
	if err != nil {
		log.Fatal(err)
	}

	syntax.Walk(script, func(n syntax.Node) bool {
		if cmd, ok := n.(*syntax.Command); ok {
			name, isStatic := cmd.StaticName()
			fmt.Printf("command=%q static=%v dotSourced=%v splat=%v\n",
				name, isStatic, cmd.IsDotSourced(), cmd.HasSplat())
		}
		return true
	})
}
```

---

## Supported PowerShell Versions

| Feature | Windows PowerShell 5.1 (`LangPS51`) | PowerShell 7.x (`LangPS70` / `LangPS74`) |
| :--- | :---: | :---: |
| Commands, pipelines, redirections (`1`–`6`, `*`), `--%` | Yes | Yes |
| Variables, splatting (`@var`), strings, here-strings, `$(...)` | Yes | Yes |
| Control flow, functions, `param()`, attributes, `class`/`enum` | Yes | Yes |
| Trailing background `&`, Unicode escapes `` `u{...} `` | Strict 5.1 behavior | Yes |
| Pipeline chains (`&&`, `\|\|`), ternary (`?:`), `??` / `??=`, `?.` | Rejected (`ParseError`) | Yes |
| `clean { ... }` named block | Rejected / command | Yes (`LangPS74`) |

---

## Development & Testing

Requires **Go 1.26+**.

```sh
# Format check & static analysis
gofmt -l .
go vet ./...

# Run unit tests with race detector
go test -race -v ./...
```

### Differential Oracle Tests

Oracle tests compare `syntax` directly against PowerShell's native `[System.Management.Automation.Language.Parser]::ParseInput(...)`. They automatically detect `powershell.exe` (Windows PowerShell 5.1) and/or `pwsh` (PowerShell 7.x) on `PATH`:

```sh
go test -tags=oracle -v ./syntax/...
```

### Fuzzing

```sh
go test -fuzz=FuzzParse -fuzztime=30s ./syntax
```

---

## License

Licensed under the [BSD 3-Clause License](LICENSE).

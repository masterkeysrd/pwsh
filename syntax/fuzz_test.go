package syntax

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func FuzzParse(f *testing.F) {
	seeds := []string{
		``,
		`Get-ChildItem -Path C:\Temp | Select-Object -First 5`,
		`Inv` + "`" + `oke-Ex` + "`" + `pression 'calc'`,
		`& ([scriptblock]::Create("whoami"))`,
		`Write-Host "outer $("inner $(whoami)")" foo$(hostname)bar`,
		"Write-Output @\"\nhello $(whoami)\n\"@",
		"Write-Output @'\n$(notexec)\n'@",
		`echo > out.txt hi 2>&1 3>> warn.log`,
		`cmd --% a; b | more`,
		`[System.Diagnostics.Process]::Start("cmd.exe", "/c dir")`,
		`[System.Collections.Generic.Dictionary[string, int[]]]::new()`,
		`$a.b[0].c(1 + 2, 3 * 4).d`,
		`$a ?? $b ? 1 : 2`,
		`${a}?.Name`,
		`echo a && echo b || echo c &`,
		`:outer foreach ($i in 1..3) { break outer }`,
		`switch -Regex ($x) { '^a' { echo 1 } { $_ -eq 'b' } { echo 2 } default { echo 3 } }`,
		`try { echo 1 } catch [Exception] { throw "err" } finally { echo 2 }`,
		`[CmdletBinding()] param([Parameter(Mandatory)][string]$Name = $(whoami)) begin { echo 1 } process { echo $Name } end { echo 3 } clean { echo 4 }`,
		`class Dog : System.Object { [string]$Name; Dog([string]$n) { $this.Name = $n } [void] Bark() { Write-Host $this.Name } }`,
		`enum Color { Red = 1; Green; Blue = 3 }`,
		`Write-Host @{ a = Get-Date | Out-String; b = $(whoami) }`,
		`(((((`,
		`"unterminated $(echo`,
		`<# unterminated`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		src := string(data)
		p51 := NewParser(Variant(LangPS51), KeepComments(true), MaxDepth(64), MaxInputBytes(64<<10))
		p74 := NewParser(Variant(LangPS74), KeepComments(true), MaxDepth(64), MaxInputBytes(64<<10))
		for _, p := range []*Parser{p51, p74} {
			sb, _ := p.ParseString(src, "fuzz.ps1")
			if sb != nil {
				Walk(sb, func(n Node) bool {
					_ = n.Pos()
					_ = n.End()
					if cmd, ok := n.(*Command); ok {
						_, _ = cmd.StaticName()
						_ = cmd.HasSplat()
						_ = cmd.HasStopParsing()
					}
					return true
				})
				_ = DebugPrint(io.Discard, sb)
			}
		}
	})
}

func BenchmarkParseSimpleCommand(b *testing.B) {
	p := NewParser(Variant(LangPS74))
	src := `Get-ChildItem -Path C:\Temp -Recurse -File | Where-Object { $_.Length -gt 1024 } | Select-Object -First 10`
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.ParseString(src, "bench.ps1"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseComplexScript(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("testdata", "corpus", "advanced_function.ps1"))
	if err != nil {
		b.Fatal(err)
	}
	src := string(data)
	p := NewParser(Variant(LangPS74), KeepComments(true))
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.ParseString(src, "advanced_function.ps1"); err != nil {
			b.Fatal(err)
		}
	}
}

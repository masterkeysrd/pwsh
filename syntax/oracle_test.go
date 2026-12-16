//go:build oracle

package syntax

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

type oracleInput struct {
	Name string `json:"name"`
	Src  string `json:"src"`
}

type oracleRedir struct {
	Stream string `json:"stream"`
	Append bool   `json:"append"`
	Merge  string `json:"merge"`
}

type oracleCommand struct {
	InvOp          string        `json:"inv_op"`
	StaticName     string        `json:"static_name"`
	IsStatic       bool          `json:"is_static"`
	HasSplat       bool          `json:"has_splat"`
	HasStopParsing bool          `json:"has_stop_parsing"`
	Redirs         []oracleRedir `json:"redirs"`
}

type oracleInvoke struct {
	Static     bool   `json:"static"`
	TargetType string `json:"target_type"`
	Member     string `json:"member"`
	ArgCount   int    `json:"arg_count"`
}

type oracleResult struct {
	Name     string          `json:"name"`
	OK       bool            `json:"ok"`
	ErrorIDs []string        `json:"error_ids"`
	Commands []oracleCommand `json:"commands"`
	Invokes  []oracleInvoke  `json:"invokes"`
}

func runPowerShellOracle(t *testing.T, shellBin string, cases []oracleInput) []oracleResult {
	t.Helper()

	tmpDir := t.TempDir()
	inPath := filepath.Join(tmpDir, "in.json")
	outPath := filepath.Join(tmpDir, "out.json")

	inBytes, err := json.Marshal(cases)
	if err != nil {
		t.Fatalf("marshal oracle input: %v", err)
	}
	if err := os.WriteFile(inPath, inBytes, 0o600); err != nil {
		t.Fatalf("write oracle input: %v", err)
	}

	scriptPath := filepath.Join("testdata", "dump_ast.ps1")
	cmd := exec.Command(shellBin, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath, "-InputFile", inPath, "-OutputFile", outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run %s oracle failed: %v\noutput:\n%s", shellBin, err, string(out))
	}

	outBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read oracle output: %v", err)
	}

	var results []oracleResult
	if err := json.Unmarshal(outBytes, &results); err != nil {
		// PowerShell ConvertTo-Json emits a single object when array length == 1 in PS 5.1.
		var single oracleResult
		if err2 := json.Unmarshal(outBytes, &single); err2 != nil {
			t.Fatalf("unmarshal oracle output: %v\nraw:\n%s", err, string(outBytes))
		}
		results = []oracleResult{single}
	}
	return results
}

func extractGoOracleSummary(sb *ScriptBlock, parseErr error) oracleResult {
	res := oracleResult{
		OK:       parseErr == nil,
		Commands: []oracleCommand{},
		Invokes:  []oracleInvoke{},
	}
	if sb == nil {
		return res
	}
	Walk(sb, func(n Node) bool {
		switch node := n.(type) {
		case *Command:
			staticName, isStatic := node.StaticName()
			redirs := make([]oracleRedir, 0, len(node.Redirections))
			for _, r := range node.Redirections {
				redirs = append(redirs, oracleRedir{
					Stream: r.Stream.String(),
					Append: r.Append,
					Merge:  r.MergeTarget.String(),
				})
			}
			res.Commands = append(res.Commands, oracleCommand{
				InvOp:          node.InvocationOp.String(),
				StaticName:     staticName,
				IsStatic:       isStatic,
				HasSplat:       node.HasSplat(),
				HasStopParsing: node.HasStopParsing(),
				Redirs:         redirs,
			})
		case *InvokeMemberExpr:
			targetType, _ := node.StaticTargetType()
			memberName := ""
			if s, ok := node.StaticMemberName(); ok {
				// Only unquoted/single-quoted static member names match PowerShell's StringConstantExpressionAst.
				if _, isBW := node.Member.(*BareWord); isBW {
					memberName = s
				} else if _, isSL := node.Member.(*StringLit); isSL {
					memberName = s
				}
			}
			res.Invokes = append(res.Invokes, oracleInvoke{
				Static:     node.IsStatic(),
				TargetType: targetType,
				Member:     memberName,
				ArgCount:   len(node.Args),
			})
		}
		return true
	})
	return res
}

func TestOracleDifferential(t *testing.T) {
	type target struct {
		name    string
		bin     string
		variant LangVariant
	}

	var targets []target
	if bin, err := exec.LookPath("powershell"); err == nil {
		targets = append(targets, target{name: "PS5.1", bin: bin, variant: LangPS51})
	}
	if bin, err := exec.LookPath("pwsh"); err == nil {
		targets = append(targets, target{name: "PS7", bin: bin, variant: LangPS74})
	}
	if len(targets) == 0 {
		t.Skip("neither powershell nor pwsh found on PATH")
	}

	cases := []oracleInput{
		{Name: "simple_command", Src: `Get-ChildItem -Path C:\Temp -Recurse`},
		{Name: "pipeline", Src: `Get-Process | Select-Object -First 5 | Format-Table`},
		{Name: "multiline_pipeline", Src: "Get-Process |\n  Select-Object -First 5"},
		{Name: "backtick_continuation", Src: "Get-ChildItem `\n  -Path C:\\Temp"},
		{Name: "backtick_obfuscated_cmd", Src: "Inv`oke-Ex`pression '1+1'"},
		{Name: "backtick_escape_n_in_cmd", Src: "I`nvoke-E`xpression '1+1'"},
		{Name: "unicode_dashes_params", Src: "Get-ChildItem \u2013Path C:\\Temp \u2014Recurse \u2015Force"},
		{Name: "smart_quotes", Src: "Write-Host \u2018hello\u2019 \u201cworld\u201d"},
		{Name: "call_op_static", Src: `& "Invoke-Expression" 'calc'`},
		{Name: "call_op_dynamic_var", Src: `& $cmd arg1 arg2`},
		{Name: "dot_source", Src: `. ./script.ps1 -Force`},
		{Name: "relative_script_not_dotsource", Src: `.\script.ps1 -Force`},
		{Name: "splatting", Src: `Invoke-WebRequest @params -UseBasicParsing`},
		{Name: "mid_command_redir", Src: `Write-Output > out.txt hello`},
		{Name: "leading_gt_bareword", Src: `> out.txt echo hi`},
		{Name: "merge_redirs", Src: `cmd.exe /c dir 2>&1 *>&1`},
		{Name: "append_and_stream_redirs", Src: `Write-Output hi 1>> out.log 2> err.log 3>> warn.log`},
		{Name: "invalid_bare_merge_redir", Src: `echo >&1`},
		{Name: "invalid_merge_to_stream2", Src: `echo 1>&2`},
		{Name: "end_of_params_and_neg_num", Src: `echo -1 -foo:bar -baz -- -notparam`},
		{Name: "stop_parsing_with_pipe", Src: `cmd --% a b | more`},
		{Name: "stop_parsing_with_semicolon", Src: `cmd --% a b; echo hi`},
		{Name: "compound_word_with_subexpr", Src: `echo foo$(whoami)bar`},
		{Name: "compound_word_with_quotes_var", Src: `echo foo"bar"$env:USERNAME`},
		{Name: "nested_subexpr_in_double_string", Src: `Write-Host "outer $("inner $(whoami)")"`},
		{Name: "here_string_double_subexpr", Src: "Write-Host @\"\nhello $(whoami)\n\"@"},
		{Name: "here_string_single", Src: "Write-Host @'\n$(whoami)\n'@"},
		{Name: "comma_array_no_space", Src: `Get-Item a,b,c`},
		{Name: "comma_array_with_space", Src: `Get-Item a, b, c`},
		{Name: "comma_array_space_before_comma", Src: `Select-Object RecordId, @{n='Message';e={$_.Message}} ,Version , Id`},
		{Name: "remote_using_splat", Src: `Invoke-Command -ScriptBlock { Get-Process @using:params }`},
		{Name: "shorthand_where_foreach_and_spaced_inc", Src: `$a.Where{$_ -gt 1}.ForEach{$_}.Count; $i ++`},
		{Name: "scriptblock_arg", Src: `ForEach-Object { Remove-Item $_ }`},
		{Name: "inline_block_comment", Src: `Get-Process <# comment #> -Name pwsh`},
		{Name: "paren_multi_stmt_invalid", Src: `(echo a; echo b)`},
		{Name: "subexpr_multi_stmt_valid", Src: `$(echo a; echo b)`},
		{Name: "expr_after_pipe_invalid", Src: `echo hi | "foo"`},
		{Name: "expr_redirected", Src: `"hello" > out.txt`},
		{Name: "pipeline_chain_and", Src: `echo a && echo b`},
		{Name: "pipeline_chain_or", Src: `echo a || echo b`},
		{Name: "background_amp", Src: `Start-Sleep 1 &`},

		// Milestone 2: expressions, operators, types, member/method invocations, hashtables.
		{Name: "expr_precedence_comma_add_format", Src: `"{0}-{1}" -f 1, 2 + 3`},
		{Name: "expr_range_unary", Src: `-1..5 -contains 3`},
		{Name: "expr_logical_and_comparisons", Src: `!$a -and 1 -eq 1 -or 2 -cne 3`},
		{Name: "expr_cast_and_is", Src: `[int]"42" + 1; 1 -is [int]; $x -as [string]`},
		{Name: "expr_chained_cast_void_dotnet_call", Src: `[void][System.Math]::Max(1, 2); [int][double]"3.7"; [void][System.Management.Automation.Language.Parser]::ParseInput("Get-Date", [ref]$t, [ref]$e)`},
		{Name: "expr_dotnet_process_start", Src: `[System.Diagnostics.Process]::Start("cmd.exe", "/c dir")`},
		{Name: "expr_generic_dotnet_new", Src: `[System.Collections.Generic.Dictionary[string, int[]]]::new()`},
		{Name: "expr_chained_member_index_invoke", Src: `$a.b[0].c(1 + 2, 3 * 4).d`},
		{Name: "expr_dynamic_member_invoke", Src: `$a.("bar")(1, 2); $a.$prop`},
		{Name: "expr_cmd_call_scriptblock_create", Src: `& ([scriptblock]::Create("whoami"))`},
		{Name: "expr_cmd_arg_invoke_method", Src: `Write-Host $obj.Invoke("arg")`},
		{Name: "expr_hashtable_with_pipeline_and_subexpr", Src: "Write-Host @{ a = Get-Date | Out-String; b = $(whoami) }"},
		{Name: "expr_hashtable_multiline", Src: "@{\n  a = 1\n  b = 2\n}"},
		{Name: "expr_ps7_null_coalesce", Src: `$a ?? $b`},
		{Name: "expr_ps7_ternary", Src: `$a ? 1 : 2`},
		{Name: "expr_ps7_null_conditional_member", Src: `${a}?.Name`},
		{Name: "expr_ps7_null_conditional_index", Src: `($a)?[0]`},

		// Milestone 3: assignments, control flow, functions, param(), attributes, named blocks, using, data, class/enum.
		{Name: "stmt_assign_pipeline_and_if", Src: `$x = Get-Process | Select-Object -First 1; $y = if ($a) { echo 1 } else { echo 2 }`},
		{Name: "stmt_assign_destructure_and_cast", Src: `$a, $b = 1, 2; [int]$x += 42`},
		{Name: "stmt_assign_ps7_null_coalesce", Src: `$x ??= 1`},
		{Name: "stmt_labeled_foreach_and_alias", Src: `:outer foreach ($i in 1..3) { break outer }; Get-Process | foreach { Write-Output $_ }`},
		{Name: "stmt_switch_regex_scriptblock_default", Src: `switch -Regex -CaseSensitive ($x) { '^a' { echo 1 } { $_ -eq 'b' } { echo 2 } default { echo 3 } }`},
		{Name: "stmt_for_while_do", Src: `for ($i = 0; $i -lt 5; $i++) { echo $i }; while ($ok) { continue }; do { echo 1 } until ($done)`},
		{Name: "stmt_try_catch_finally_trap", Src: `try { echo 1 } catch [System.IO.IOException], [Exception] { throw "err" } finally { echo 2 }; trap [Exception] { continue }`},
		{Name: "stmt_return_exit_and_hyphen_cmds", Src: `return Get-Date; exit 0; return-value 123; if-test 456`},
		{Name: "stmt_function_inline_params_named_blocks", Src: `function global:Get-Foo([string]$Name = "x") { begin { echo 1 } process { Write-Output $Name } end { echo 3 } }`},
		{Name: "stmt_param_block_attrs_default_subexpr", Src: `[CmdletBinding()] param([Parameter(Mandatory, Position=0)][ValidateSet("a","b")][string]$Name = $(whoami)) Write-Output $Name`},
		{Name: "stmt_clean_block_versioned", Src: `clean { echo 1 }`},
		{Name: "stmt_using_data_class_enum", Src: "using namespace System.Collections.Generic\ndata msg { \"hello\" }\nclass Dog : System.Object { [string]$Name; static [int]$Count = 0; Dog([string]$n) { $this.Name = $n } [void] Bark() { Write-Host $this.Name } }\nenum Color { Red = 1; Green; Blue = 3 }"},
	}

	// Include real-world corpus files in the differential oracle suite.
	for _, name := range []string{"advanced_function.ps1", "class_service.ps1", "cli_automation.ps1", "ps7_modern.ps1"} {
		data, err := os.ReadFile(filepath.Join("testdata", "corpus", name))
		if err != nil {
			t.Fatalf("read corpus %s: %v", name, err)
		}
		cases = append(cases, oracleInput{
			Name: "corpus_" + name,
			Src:  string(data),
		})
	}

	for _, tgt := range targets {
		t.Run(tgt.name, func(t *testing.T) {
			expected := runPowerShellOracle(t, tgt.bin, cases)
			if len(expected) != len(cases) {
				t.Fatalf("oracle returned %d results for %d cases", len(expected), len(cases))
			}

			parser := NewParser(Variant(tgt.variant))
			for i, tc := range cases {
				t.Run(tc.Name, func(t *testing.T) {
					exp := expected[i]
					sb, err := parser.ParseString(tc.Src, tc.Name+".ps1")
					got := extractGoOracleSummary(sb, err)

					if got.OK != exp.OK {
						t.Fatalf("OK mismatch for %q:\n  go:     ok=%v err=%v\n  oracle: ok=%v error_ids=%v",
							tc.Src, got.OK, err, exp.OK, exp.ErrorIDs)
					}
					if !exp.OK {
						return
					}

					// Normalize nil slices and sort redirections canonically because PowerShell's
					// CommandAst reorders RedirectionStream.All ('*') ahead of numbered streams,
					// whereas our AST preserves exact source order.
					sortRedirs := func(rs []oracleRedir) {
						sort.Slice(rs, func(a, b int) bool {
							if rs[a].Stream != rs[b].Stream {
								return rs[a].Stream < rs[b].Stream
							}
							if rs[a].Merge != rs[b].Merge {
								return rs[a].Merge < rs[b].Merge
							}
							return !rs[a].Append && rs[b].Append
						})
					}
					for idx := range exp.Commands {
						if exp.Commands[idx].Redirs == nil {
							exp.Commands[idx].Redirs = []oracleRedir{}
						}
						sortRedirs(exp.Commands[idx].Redirs)
					}
					for idx := range got.Commands {
						sortRedirs(got.Commands[idx].Redirs)
					}
					if exp.Commands == nil {
						exp.Commands = []oracleCommand{}
					}
					if exp.Invokes == nil {
						exp.Invokes = []oracleInvoke{}
					}

					if !reflect.DeepEqual(got.Commands, exp.Commands) {
						t.Fatalf("Commands mismatch for %q:\n  go:     %+v\n  oracle: %+v",
							tc.Src, got.Commands, exp.Commands)
					}
					if !reflect.DeepEqual(got.Invokes, exp.Invokes) {
						t.Fatalf("Invokes mismatch for %q:\n  go:     %+v\n  oracle: %+v",
							tc.Src, got.Invokes, exp.Invokes)
					}
				})
			}
		})
	}
}

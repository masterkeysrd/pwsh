package syntax

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecurityDynamicDispatchNeverClaimsStatic(t *testing.T) {
	dynamicCmds := []string{
		`& $cmd arg1`,
		`& ${env:ComSpec} /c dir`,
		`& ("i" + "ex") "calc"`,
		`& ([scriptblock]::Create("whoami"))`,
		`& $(Get-Command iex) "1+1"`,
		`. $scriptPath`,
		`. ("./" + $file)`,
		`& "i$x" arg`,
	}

	p := NewParser(Variant(LangPS74))
	for _, src := range dynamicCmds {
		sb, err := p.ParseString(src, "dynamic.ps1")
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", src, err)
		}
		pipe := sb.Stmts[0].(*Pipeline)
		cmd := pipe.Elements[0].(*Command)
		if name, ok := cmd.StaticName(); ok {
			t.Errorf("SECURITY VIOLATION: %q reported StaticName=(%q, true), want (_, false)", src, name)
		}
	}
}

func TestSecurityHiddenExecutionSurfacesWalked(t *testing.T) {
	cases := []struct {
		name         string
		src          string
		wantCommands []string
		wantInvokes  int
	}{
		{
			name:         "double_quoted_nested_subexpr",
			src:          `Write-Output "prefix $("mid $(whoami)")"`,
			wantCommands: []string{"Write-Output", "whoami"},
		},
		{
			name:         "here_string_subexpr",
			src:          "Write-Output @\"\nline $(whoami)\n\"@",
			wantCommands: []string{"Write-Output", "whoami"},
		},
		{
			name:         "compound_word_subexpr",
			src:          `echo C:\Temp\$(whoami).txt`,
			wantCommands: []string{"echo", "whoami"},
		},
		{
			name:         "redirection_target_subexpr",
			src:          `echo hi > $(whoami).txt`,
			wantCommands: []string{"echo", "whoami"},
		},
		{
			name:         "hashtable_key_and_value_exec",
			src:          `Write-Host @{ $(cmd1) = $(cmd2); k = Get-Date | Out-String }`,
			wantCommands: []string{"Write-Host", "cmd1", "cmd2", "Get-Date", "Out-String"},
		},
		{
			name:         "param_default_subexpr_and_attr_scriptblock",
			src:          `param([ValidateScript({ Invoke-WebRequest $_ })][string]$Url = $(whoami)) Write-Output $Url`,
			wantCommands: []string{"Invoke-WebRequest", "whoami", "Write-Output"},
		},
		{
			name:         "switch_condition_and_clause_exec",
			src:          `switch ($x) { { $(cmd1) } { cmd2 } default { cmd3 } }`,
			wantCommands: []string{"cmd1", "cmd2", "cmd3"},
		},
		{
			name:         "trap_and_try_catch_finally_exec",
			src:          `trap { cmdTrap }; try { cmdTry } catch { cmdCatch } finally { cmdFinally }`,
			wantCommands: []string{"cmdTrap", "cmdTry", "cmdCatch", "cmdFinally"},
		},
		{
			name:         "class_property_init_and_method_exec",
			src:          `class Evil { [string]$X = $(cmdInit); [void] Run() { [System.Diagnostics.Process]::Start("cmd.exe") } }`,
			wantCommands: []string{"cmdInit"},
			wantInvokes:  1,
		},
		{
			name:         "direct_dotnet_and_dynamic_member_invoke",
			src:          `[System.IO.File]::WriteAllText("C:\a.txt", "x"); $obj.$dynMethod(1, 2)`,
			wantCommands: nil,
			wantInvokes:  2,
		},
	}

	p := NewParser(Variant(LangPS74))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sb, err := p.ParseString(tc.src, tc.name+".ps1")
			if err != nil {
				t.Fatalf("unexpected parse error for %q: %v", tc.src, err)
			}
			var gotCmds []string
			var gotInvokes int
			Walk(sb, func(n Node) bool {
				switch v := n.(type) {
				case *Command:
					name, _ := v.StaticName()
					gotCmds = append(gotCmds, name)
				case *InvokeMemberExpr:
					gotInvokes++
				}
				return true
			})
			if strings.Join(gotCmds, ",") != strings.Join(tc.wantCommands, ",") {
				t.Errorf("walked commands = %v, want %v", gotCmds, tc.wantCommands)
			}
			if gotInvokes != tc.wantInvokes {
				t.Errorf("walked InvokeMemberExpr = %d, want %d", gotInvokes, tc.wantInvokes)
			}
		})
	}
}

func TestSecurityPolicyHelpersForDotNetAndRedirections(t *testing.T) {
	sb := mustParse(t, `[System.Diagnostics.Process]::Start("cmd.exe"); [System.Environment]::UserName; $o.$dyn(); echo hi > C:\out.txt 2> $errFile 3>&1`)

	var staticInvokes int
	var dynInvokes int
	var staticMemReads int
	var redirs []*Redirection

	Walk(sb, func(n Node) bool {
		switch v := n.(type) {
		case *InvokeMemberExpr:
			if typ, ok := v.StaticTargetType(); ok {
				if m, mok := v.StaticMemberName(); mok && typ == "System.Diagnostics.Process" && m == "Start" {
					staticInvokes++
				}
			} else if _, mok := v.StaticMemberName(); !mok {
				dynInvokes++
			}
		case *MemberExpr:
			if typ, ok := v.StaticTargetType(); ok && typ == "System.Environment" {
				if m, mok := v.StaticMemberName(); mok && m == "UserName" {
					staticMemReads++
				}
			}
		case *Redirection:
			redirs = append(redirs, v)
		}
		return true
	})

	if staticInvokes != 1 || dynInvokes != 1 || staticMemReads != 1 {
		t.Fatalf("counts: staticInvokes=%d dynInvokes=%d staticMemReads=%d", staticInvokes, dynInvokes, staticMemReads)
	}
	if len(redirs) != 3 {
		t.Fatalf("expected 3 redirections, got %d", len(redirs))
	}
	if target, ok := redirs[0].StaticTarget(); !ok || target != `C:\out.txt` || redirs[0].IsMerge() {
		t.Fatalf("redir 0: target=(%q, %v) merge=%v", target, ok, redirs[0].IsMerge())
	}
	if target, ok := redirs[1].StaticTarget(); ok || redirs[1].IsMerge() {
		t.Fatalf("redir 1 ($errFile) should not be static: (%q, %v)", target, ok)
	}
	if !redirs[2].IsMerge() {
		t.Fatalf("redir 2 (3>&1) should report IsMerge=true")
	}
}

func TestSecurityDoSNestingLimits(t *testing.T) {
	deepCases := []struct {
		name string
		src  string
	}{
		{"nested_parens", strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40)},
		{"nested_subexpr", strings.Repeat("$(", 40) + "echo 1" + strings.Repeat(")", 40)},
		{"nested_scriptblocks", strings.Repeat("{", 40) + "echo 1" + strings.Repeat("}", 40)},
		{"nested_hashtables", strings.Repeat("@{a=", 40) + "1" + strings.Repeat("}", 40)},
		{"nested_generic_types", "[" + strings.Repeat("L[", 40) + "int" + strings.Repeat("]", 40) + "]"},
		{"nested_unary_bang", strings.Repeat("!", 40) + "$x"},
		{"nested_casts", strings.Repeat("[int]", 40) + "1"},
		{"nested_double_string_subexpr", strings.Repeat(`"$(`, 40) + "1" + strings.Repeat(`)"`, 40)},
	}

	p := NewParser(MaxDepth(16))
	for _, tc := range deepCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := p.ParseString(tc.src, tc.name+".ps1"); err == nil {
				t.Errorf("expected MaxDepth error for %s, got nil", tc.name)
			}
		})
	}
}

func TestCorpusFiles(t *testing.T) {
	corpus := []struct {
		file    string
		variant LangVariant
	}{
		{"advanced_function.ps1", LangPS51},
		{"advanced_function.ps1", LangPS74},
		{"class_service.ps1", LangPS51},
		{"class_service.ps1", LangPS74},
		{"cli_automation.ps1", LangPS51},
		{"cli_automation.ps1", LangPS74},
		{"ps7_modern.ps1", LangPS74},
	}

	for _, tc := range corpus {
		t.Run(tc.file+"_"+tc.variant.String(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "corpus", tc.file))
			if err != nil {
				t.Fatalf("read corpus %s: %v", tc.file, err)
			}
			p := NewParser(Variant(tc.variant), KeepComments(true))
			sb, err := p.ParseString(string(data), tc.file)
			if err != nil {
				t.Fatalf("parse %s under %s failed: %v", tc.file, tc.variant, err)
			}

			// Verify monotonic Pos <= End on every AST node.
			Walk(sb, func(n Node) bool {
				if n.Pos().IsValid() && n.End().IsValid() && n.End().Offset < n.Pos().Offset {
					t.Errorf("node %T has End (%s) < Pos (%s)", n, n.End(), n.Pos())
				}
				return true
			})
		})
	}

	// Verify PS 7 modern corpus is rejected under LangPS51 (fail-closed).
	data, err := os.ReadFile(filepath.Join("testdata", "corpus", "ps7_modern.ps1"))
	if err != nil {
		t.Fatalf("read ps7_modern.ps1: %v", err)
	}
	if _, err := NewParser(Variant(LangPS51)).ParseString(string(data), "ps7_modern.ps1"); err == nil {
		t.Fatalf("expected ps7_modern.ps1 to fail under LangPS51")
	}
}

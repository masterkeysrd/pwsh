package syntax

import (
	"errors"
	"strings"
	"testing"
)

func TestAssignments(t *testing.T) {
	t.Run("pipeline_and_statement_rhs", func(t *testing.T) {
		sb := mustParse(t, `$x = Get-Process | Select-Object -First 1; $y = if ($a) { 1 } else { 2 }`)
		if len(sb.Stmts) != 2 {
			t.Fatalf("expected 2 stmts, got %d", len(sb.Stmts))
		}
		a0, ok := sb.Stmts[0].(*AssignmentStmt)
		if !ok || a0.Op != Assign {
			t.Fatalf("stmt 0 = %#v, want AssignmentStmt(=)", sb.Stmts[0])
		}
		if _, ok := a0.Right.(*Pipeline); !ok {
			t.Fatalf("stmt 0 RHS = %T, want *Pipeline", a0.Right)
		}
		a1, ok := sb.Stmts[1].(*AssignmentStmt)
		if !ok {
			t.Fatalf("stmt 1 = %#v, want AssignmentStmt", sb.Stmts[1])
		}
		if _, ok := a1.Right.(*IfStmt); !ok {
			t.Fatalf("stmt 1 RHS = %T, want *IfStmt", a1.Right)
		}
	})

	t.Run("destructuring_and_cast_lhs", func(t *testing.T) {
		sb := mustParse(t, `$a, $b = 1, 2; [int]$x += 42`)
		a0 := sb.Stmts[0].(*AssignmentStmt)
		if _, ok := a0.Left.(*ArrayLiteral); !ok {
			t.Fatalf("LHS 0 = %T, want *ArrayLiteral", a0.Left)
		}
		a1 := sb.Stmts[1].(*AssignmentStmt)
		if a1.Op != AddAssign {
			t.Fatalf("op 1 = %s, want +=", a1.Op)
		}
		if _, ok := a1.Left.(*ConvertExpr); !ok {
			t.Fatalf("LHS 1 = %T, want *ConvertExpr", a1.Left)
		}
	})

	t.Run("null_coalesce_assign_version_gated", func(t *testing.T) {
		p51 := NewParser(Variant(LangPS51))
		if _, err := p51.ParseString(`$x ??= 1`, "ps51.ps1"); err == nil {
			t.Fatalf("expected error for ??= under LangPS51")
		} else {
			var pe *ParseError
			if !errors.As(err, &pe) || !pe.VersionRestricted {
				t.Fatalf("expected VersionRestricted error, got %v", err)
			}
		}

		sb := mustParse(t, `$x ??= 1`, Variant(LangPS70))
		a := sb.Stmts[0].(*AssignmentStmt)
		if a.Op != NullCoalesceAssign {
			t.Fatalf("op = %s, want ??=", a.Op)
		}
	})
}

func TestControlFlowStatements(t *testing.T) {
	t.Run("if_elseif_else", func(t *testing.T) {
		sb := mustParse(t, `if ($a -gt 1) { Write-Host "a" } elseif ($b) { Write-Host "b" } else { Write-Host "c" }`)
		ifStmt := sb.Stmts[0].(*IfStmt)
		if len(ifStmt.Clauses) != 2 || ifStmt.Else == nil {
			t.Fatalf("clauses=%d else=%v", len(ifStmt.Clauses), ifStmt.Else != nil)
		}
		if len(collectCommands(sb)) != 3 {
			t.Fatalf("expected 3 Write-Host commands walked")
		}
	})

	t.Run("switch_flags_scriptblock_and_default", func(t *testing.T) {
		sb := mustParse(t, `switch -Regex -CaseSensitive ($x) { '^a' { echo 1 } { $_ -eq 'b' } { echo 2 } default { echo 3 } }`)
		sw := sb.Stmts[0].(*SwitchStmt)
		if len(sw.Flags) != 2 || len(sw.Clauses) != 3 || !sw.Clauses[2].Default {
			t.Fatalf("switch = %+v", sw)
		}
		if len(collectCommands(sb)) != 3 {
			t.Fatalf("expected 3 commands inside switch, got %d", len(collectCommands(sb)))
		}
	})

	t.Run("labeled_loops_and_foreach_alias_disambiguation", func(t *testing.T) {
		sb := mustParse(t, `:outer foreach ($i in 1..3) { break outer }; Get-Process | foreach { $_.Name }`)
		if len(sb.Stmts) != 2 {
			t.Fatalf("expected 2 stmts, got %d", len(sb.Stmts))
		}
		fe, ok := sb.Stmts[0].(*ForEachStmt)
		if !ok || fe.Label != "outer" || fe.Variable.Name != "i" {
			t.Fatalf("stmt 0 = %#v", sb.Stmts[0])
		}
		// Second statement uses `foreach` as ForEach-Object alias command, not ForEachStmt.
		pipe, ok := sb.Stmts[1].(*Pipeline)
		if !ok || len(pipe.Elements) != 2 {
			t.Fatalf("stmt 1 = %#v, want 2-element Pipeline", sb.Stmts[1])
		}
		if name, ok := pipe.Elements[1].(*Command).StaticName(); !ok || name != "foreach" {
			t.Fatalf("pipe elem 1 = (%q, %v), want (foreach, true)", name, ok)
		}
	})

	t.Run("for_while_do_try_trap_flow", func(t *testing.T) {
		src := strings.Join([]string{
			`for ($i = 0; $i -lt 5; $i++) { echo $i }`,
			`while ($ok) { continue }`,
			`do { echo 1 } until ($done)`,
			`try { echo 1 } catch [System.IO.IOException], [Exception] { throw "err" } finally { echo 2 }`,
			`trap [Exception] { continue }`,
			`return Get-Date`,
			`exit 0`,
		}, "\n")
		sb := mustParse(t, src)
		if len(sb.Traps) != 1 {
			t.Fatalf("expected 1 trap, got %d", len(sb.Traps))
		}
		if len(sb.Stmts) != 6 {
			t.Fatalf("expected 6 non-trap stmts, got %d", len(sb.Stmts))
		}
		tryStmt := sb.Stmts[3].(*TryStmt)
		if len(tryStmt.Catches) != 1 || len(tryStmt.Catches[0].Types) != 2 || tryStmt.Finally == nil {
			t.Fatalf("try = %+v", tryStmt)
		}
	})

	t.Run("keyword_prefixed_command_names", func(t *testing.T) {
		sb := mustParse(t, `return-value 123; if-test 456`)
		cmds := collectCommands(sb)
		if len(cmds) != 2 {
			t.Fatalf("expected 2 commands, got %d", len(cmds))
		}
		n0, _ := cmds[0].StaticName()
		n1, _ := cmds[1].StaticName()
		if n0 != "return-value" || n1 != "if-test" {
			t.Fatalf("names = (%q, %q), want (return-value, if-test)", n0, n1)
		}
	})
}

func TestFunctionsParamsAttributesAndNamedBlocks(t *testing.T) {
	t.Run("param_block_with_attributes_and_default_subexpr", func(t *testing.T) {
		src := `[CmdletBinding()] param([Parameter(Mandatory, Position=0)][ValidateSet("a","b")][string]$Name = $(whoami)) Write-Output $Name`
		sb := mustParse(t, src)
		if sb.ParamBlock == nil {
			t.Fatalf("expected ParamBlock")
		}
		if len(sb.ParamBlock.Attributes) != 1 || len(sb.ParamBlock.Params) != 1 {
			t.Fatalf("paramBlock = %+v", sb.ParamBlock)
		}
		p0 := sb.ParamBlock.Params[0]
		if len(p0.Attributes) != 2 || p0.Type == nil || p0.Type.Name != "string" || p0.Name.Name != "Name" || p0.Default == nil {
			t.Fatalf("param 0 = %+v", p0)
		}
		// Walk MUST find hidden command `whoami` inside parameter default value!
		cmds := collectCommands(sb)
		var names []string
		for _, c := range cmds {
			n, _ := c.StaticName()
			names = append(names, n)
		}
		if strings.Join(names, ",") != "whoami,Write-Output" {
			t.Fatalf("walked commands = %v, want [whoami Write-Output]", names)
		}
	})

	t.Run("function_and_named_blocks", func(t *testing.T) {
		src := `function global:Get-Foo([string]$Name = "x") { begin { echo 1 } process { Write-Output $Name } end { echo 3 } }`
		sb := mustParse(t, src)
		fn := sb.Stmts[0].(*FunctionDef)
		if fn.Name != "global:Get-Foo" || len(fn.Params) != 1 {
			t.Fatalf("fn = %+v", fn)
		}
		if fn.Body.Begin == nil || fn.Body.Process == nil || fn.Body.EndBlock == nil {
			t.Fatalf("expected begin/process/end blocks on function body")
		}
	})

	t.Run("clean_block_ps51_vs_ps74", func(t *testing.T) {
		src := `clean { echo 1 }`

		sb51 := mustParse(t, src, Variant(LangPS51))
		if sb51.Clean != nil {
			t.Fatalf("LangPS51: clean should be a command, not NamedBlock")
		}
		if len(sb51.Stmts) != 1 {
			t.Fatalf("LangPS51: expected 1 stmt, got %d", len(sb51.Stmts))
		}

		sb74 := mustParse(t, src, Variant(LangPS74))
		if sb74.Clean == nil || len(sb74.Clean.Stmts) != 1 {
			t.Fatalf("LangPS74: expected Clean NamedBlock with 1 stmt")
		}
	})
}

func TestUsingDataClassesAndEnums(t *testing.T) {
	src := strings.Join([]string{
		`using namespace System.Collections.Generic`,
		`data msg -SupportedCommand ConvertFrom-StringData { "hello" }`,
		`class Dog : System.Object {`,
		`  [string]$Name`,
		`  static [int]$Count = 0`,
		`  Dog([string]$n) { $this.Name = $n }`,
		`  [void] Bark() { Write-Host $this.Name }`,
		`}`,
		`enum Color { Red = 1; Green; Blue = 3 }`,
	}, "\n")

	sb := mustParse(t, src)
	if len(sb.Using) != 1 || sb.Using[0].Kind != UsingNamespace {
		t.Fatalf("using = %+v", sb.Using)
	}
	if len(sb.Stmts) != 3 {
		t.Fatalf("expected 3 stmts (data, class, enum), got %d", len(sb.Stmts))
	}

	dataStmt := sb.Stmts[0].(*DataStmt)
	if dataStmt.Variable != "msg" || len(dataStmt.Commands) != 1 {
		t.Fatalf("data = %+v", dataStmt)
	}

	cls := sb.Stmts[1].(*TypeDef)
	if cls.Kind != TypeClass || cls.Name != "Dog" || len(cls.BaseTypes) != 1 || len(cls.Members) != 4 {
		t.Fatalf("class = %+v", cls)
	}
	if cls.Members[2].Kind != MemberConstructor || cls.Members[3].Kind != MemberMethod {
		t.Fatalf("members 2/3 kinds = (%v, %v)", cls.Members[2].Kind, cls.Members[3].Kind)
	}
	// Walk MUST discover Write-Host inside class method body!
	cmds := collectCommands(sb)
	if len(cmds) != 1 {
		t.Fatalf("expected 1 command inside class method, got %d", len(cmds))
	}
	if name, _ := cmds[0].StaticName(); name != "Write-Host" {
		t.Fatalf("walked method cmd = %q, want Write-Host", name)
	}

	en := sb.Stmts[2].(*TypeDef)
	if en.Kind != TypeEnum || en.Name != "Color" || len(en.Members) != 3 {
		t.Fatalf("enum = %+v", en)
	}
}

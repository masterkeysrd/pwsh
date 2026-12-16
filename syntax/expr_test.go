package syntax

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func mustParseExpr(t *testing.T, src string, opts ...ParserOption) Expr {
	t.Helper()
	sb := mustParse(t, src, opts...)
	if len(sb.Stmts) != 1 {
		t.Fatalf("expected 1 stmt for %q, got %d", src, len(sb.Stmts))
	}
	pipe, ok := sb.Stmts[0].(*Pipeline)
	if !ok || len(pipe.Elements) != 1 {
		t.Fatalf("expected single-element *Pipeline for %q, got %#v", src, sb.Stmts[0])
	}
	ce, ok := pipe.Elements[0].(*CommandExpr)
	if !ok {
		t.Fatalf("expected *CommandExpr for %q, got %T", src, pipe.Elements[0])
	}
	return ce.Expr
}

func TestOperatorPrecedence(t *testing.T) {
	t.Run("comma_tighter_than_plus_and_format", func(t *testing.T) {
		e := mustParseExpr(t, `1, 2 + 3`)
		b, ok := e.(*BinaryExpr)
		if !ok || b.Op != Add {
			t.Fatalf("got %#v, want BinaryExpr(+)", e)
		}
		if _, ok := b.X.(*ArrayLiteral); !ok {
			t.Fatalf("left of + = %T, want *ArrayLiteral", b.X)
		}

		e2 := mustParseExpr(t, `"{0}-{1}" -f 1, 2`)
		b2, ok := e2.(*BinaryExpr)
		if !ok || b2.Op != Format {
			t.Fatalf("got %#v, want BinaryExpr(-f)", e2)
		}
		if _, ok := b2.Y.(*ArrayLiteral); !ok {
			t.Fatalf("right of -f = %T, want *ArrayLiteral", b2.Y)
		}
	})

	t.Run("format_tighter_than_add", func(t *testing.T) {
		e := mustParseExpr(t, `"{0}" -f 1 + 2`)
		b, ok := e.(*BinaryExpr)
		if !ok || b.Op != Add {
			t.Fatalf("got %#v, want BinaryExpr(+)", e)
		}
		left, ok := b.X.(*BinaryExpr)
		if !ok || left.Op != Format {
			t.Fatalf("left of + = %#v, want BinaryExpr(-f)", b.X)
		}
	})

	t.Run("unary_tighter_than_range_and_logical", func(t *testing.T) {
		e := mustParseExpr(t, `-1..5`)
		b, ok := e.(*BinaryExpr)
		if !ok || b.Op != Range {
			t.Fatalf("got %#v, want BinaryExpr(..)", e)
		}
		u, ok := b.X.(*UnaryExpr)
		if !ok || u.Op != UnaryMinus {
			t.Fatalf("left of .. = %#v, want UnaryExpr(-)", b.X)
		}

		e2 := mustParseExpr(t, `!$a -and $b`)
		b2, ok := e2.(*BinaryExpr)
		if !ok || b2.Op != And {
			t.Fatalf("got %#v, want BinaryExpr(-and)", e2)
		}
		if u2, ok := b2.X.(*UnaryExpr); !ok || u2.Op != UnaryBang {
			t.Fatalf("left of -and = %#v, want UnaryExpr(!)", b2.X)
		}
	})

	t.Run("comparison_and_case_insensitive_dash_ops", func(t *testing.T) {
		e := mustParseExpr(t, `1 -EQ 1 -AND 2 -cNe 3`)
		b, ok := e.(*BinaryExpr)
		if !ok || b.Op != And {
			t.Fatalf("got %#v, want BinaryExpr(-and)", e)
		}
		lhs := b.X.(*BinaryExpr)
		rhs := b.Y.(*BinaryExpr)
		if lhs.Op != Eq || rhs.Op != CNe {
			t.Fatalf("ops = (%s, %s), want (-eq, -cne)", lhs.Op, rhs.Op)
		}
	})

	t.Run("unicode_dash_in_operators", func(t *testing.T) {
		e := mustParseExpr(t, "1 \u2013eq 1 \u2014and \u2015not $false")
		b, ok := e.(*BinaryExpr)
		if !ok || b.Op != And {
			t.Fatalf("got %#v, want BinaryExpr(-and)", e)
		}
		if b.X.(*BinaryExpr).Op != Eq {
			t.Fatalf("left op = %s, want -eq", b.X.(*BinaryExpr).Op)
		}
		if b.Y.(*UnaryExpr).Op != UnaryNot {
			t.Fatalf("right op = %s, want -not", b.Y.(*UnaryExpr).Op)
		}
	})
}

func TestTypesCastsAndDotNetInvocations(t *testing.T) {
	t.Run("static_dotnet_process_start", func(t *testing.T) {
		e := mustParseExpr(t, `[System.Diagnostics.Process]::Start("cmd.exe", "/c dir")`)
		inv, ok := e.(*InvokeMemberExpr)
		if !ok || !inv.IsStatic() {
			t.Fatalf("got %#v, want static *InvokeMemberExpr", e)
		}
		typ, ok := inv.Target.(*TypeExpr)
		if !ok || typ.Name != "System.Diagnostics.Process" {
			t.Fatalf("target = %#v, want TypeExpr(System.Diagnostics.Process)", inv.Target)
		}
		if name, ok := StaticValue(inv.Member); !ok || name != "Start" {
			t.Fatalf("member = (%q, %v), want (Start, true)", name, ok)
		}
		if len(inv.Args) != 2 {
			t.Fatalf("expected 2 args, got %d", len(inv.Args))
		}
	})

	t.Run("generic_and_array_type", func(t *testing.T) {
		e := mustParseExpr(t, `[System.Collections.Generic.Dictionary[string, int[]]]::new()`)
		inv := e.(*InvokeMemberExpr)
		typ := inv.Target.(*TypeExpr)
		if typ.Name != "System.Collections.Generic.Dictionary" || len(typ.GenericArgs) != 2 {
			t.Fatalf("type = %+v", typ)
		}
		if typ.GenericArgs[1].Name != "int" || len(typ.GenericArgs[1].ArrayRanks) != 1 || typ.GenericArgs[1].ArrayRanks[0] != 1 {
			t.Fatalf("generic arg 1 = %+v", typ.GenericArgs[1])
		}
	})

	t.Run("cast_and_is_operator", func(t *testing.T) {
		e := mustParseExpr(t, `[int]"42" + 1`)
		b := e.(*BinaryExpr)
		cast, ok := b.X.(*ConvertExpr)
		if !ok || cast.Type.Name != "int" {
			t.Fatalf("left = %#v, want ConvertExpr(int)", b.X)
		}

		e2 := mustParseExpr(t, `1 -is [int]`)
		b2 := e2.(*BinaryExpr)
		if b2.Op != Is {
			t.Fatalf("op = %s, want -is", b2.Op)
		}
		if typ, ok := b2.Y.(*TypeExpr); !ok || typ.Name != "int" {
			t.Fatalf("right = %#v, want TypeExpr(int)", b2.Y)
		}

		// Chained casts: [void][Type]::Method(...) and [int][double]"3.7".
		e3 := mustParseExpr(t, `[void][System.Math]::Max(1, 2)`)
		c3, ok := e3.(*ConvertExpr)
		if !ok || c3.Type.Name != "void" {
			t.Fatalf("got %#v, want ConvertExpr(void, InvokeMemberExpr)", e3)
		}
		inv3, ok := c3.X.(*InvokeMemberExpr)
		if !ok || !inv3.IsStatic() {
			t.Fatalf("cast operand = %#v, want static *InvokeMemberExpr", c3.X)
		}
		e4 := mustParseExpr(t, `[int][double]"3.7"`)
		c4, ok := e4.(*ConvertExpr)
		if !ok || c4.Type.Name != "int" {
			t.Fatalf("got %#v, want ConvertExpr(int, ConvertExpr(double, ...))", e4)
		}
		if inner, ok := c4.X.(*ConvertExpr); !ok || inner.Type.Name != "double" {
			t.Fatalf("inner cast = %#v, want ConvertExpr(double)", c4.X)
		}
	})

	t.Run("chained_member_index_invoke_and_dynamic_member", func(t *testing.T) {
		e := mustParseExpr(t, `$a.b[0].c(1 + 2, 3 * 4).d`)
		m, ok := e.(*MemberExpr)
		if !ok {
			t.Fatalf("got %T, want *MemberExpr", e)
		}
		inv, ok := m.Target.(*InvokeMemberExpr)
		if !ok || len(inv.Args) != 2 {
			t.Fatalf("target = %#v, want InvokeMemberExpr with 2 args", m.Target)
		}
		if _, ok := inv.Args[0].(*BinaryExpr); !ok {
			t.Fatalf("arg 0 = %T, want *BinaryExpr", inv.Args[0])
		}
		if _, ok := inv.Target.(*IndexExpr); !ok {
			t.Fatalf("invoke target = %T, want *IndexExpr", inv.Target)
		}

		e2 := mustParseExpr(t, `$a.("bar")(1, 2)`)
		inv2, ok := e2.(*InvokeMemberExpr)
		if !ok || len(inv2.Args) != 2 {
			t.Fatalf("dynamic invoke = %#v", e2)
		}
		if _, ok := inv2.Member.(*ParenExpr); !ok {
			t.Fatalf("member = %T, want *ParenExpr", inv2.Member)
		}

		// Shorthand scriptblock method invocation (.Where{...} / .ForEach{...}) and spaced postfix ++ / --.
		e3 := mustParseExpr(t, `$line[0..$cursor].Where{$_ -eq $quote}.Count`)
		m3, ok := e3.(*MemberExpr)
		if !ok {
			t.Fatalf("got %T, want *MemberExpr(.Count)", e3)
		}
		inv3, ok := m3.Target.(*InvokeMemberExpr)
		if !ok || len(inv3.Args) != 1 {
			t.Fatalf("target = %#v, want InvokeMemberExpr(.Where{...}) with 1 scriptblock arg", m3.Target)
		}
		if _, ok := inv3.Args[0].(*ScriptBlockExpr); !ok {
			t.Fatalf("arg 0 = %T, want *ScriptBlockExpr", inv3.Args[0])
		}

		e4 := mustParseExpr(t, `$leftBrace ++`)
		u4, ok := e4.(*UnaryExpr)
		if !ok || !u4.Postfix || u4.Op != UnaryInc {
			t.Fatalf("got %#v, want postfix UnaryExpr(++)", e4)
		}
	})

	t.Run("command_mode_postfix_and_scriptblock_create", func(t *testing.T) {
		sb := mustParse(t, `Write-Host $obj.Invoke("arg"); & ([scriptblock]::Create("whoami"))`)
		var invokes []*InvokeMemberExpr
		Walk(sb, func(n Node) bool {
			if inv, ok := n.(*InvokeMemberExpr); ok {
				invokes = append(invokes, inv)
			}
			return true
		})
		if len(invokes) != 2 {
			t.Fatalf("expected 2 InvokeMemberExpr nodes walked, got %d", len(invokes))
		}
		if !invokes[1].IsStatic() {
			t.Fatalf("expected invoke 1 ([scriptblock]::Create) to be static")
		}
	})
}

func TestHashtables(t *testing.T) {
	sb := mustParse(t, "Write-Host @{ a = 1; b = Get-Date | Out-String\n  'c' = $(whoami) }")
	cmds := collectCommands(sb)
	var names []string
	for _, c := range cmds {
		n, _ := c.StaticName()
		names = append(names, n)
	}
	want := []string{"Write-Host", "Get-Date", "Out-String", "whoami"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("walked commands inside hashtable = %v, want %v", names, want)
	}

	// Empty hashtable
	h := mustParseExpr(t, `@{}`).(*HashtableExpr)
	if len(h.Entries) != 0 {
		t.Fatalf("expected 0 entries in @{}, got %d", len(h.Entries))
	}
}

func TestPS7OperatorsAndVersionGating(t *testing.T) {
	ps7Exprs := []string{
		`$a ?? $b`,
		`$a ? 1 : 2`,
		`${a}?.Name`,
		`($a)?[0]`,
		`$a.Method[int](1)`,
	}

	p51 := NewParser(Variant(LangPS51))
	p74 := NewParser(Variant(LangPS74))

	for _, src := range ps7Exprs {
		if _, err := p51.ParseString(src, "ps51.ps1"); err == nil {
			t.Errorf("LangPS51: expected VersionRestricted error for %q, got nil", src)
		} else {
			var pe *ParseError
			if !errors.As(err, &pe) || !pe.VersionRestricted {
				t.Errorf("LangPS51: expected VersionRestricted ParseError for %q, got %v", src, err)
			}
		}

		if _, err := p74.ParseString(src, "ps74.ps1"); err != nil {
			t.Errorf("LangPS74: unexpected error for %q: %v", src, err)
		}
	}

	// Verify PS7 ternary & null-coalescing AST shape.
	tern := mustParseExpr(t, `$x -gt 0 ? "pos" : "neg"`, Variant(LangPS74)).(*TernaryExpr)
	if _, ok := tern.Cond.(*BinaryExpr); !ok {
		t.Fatalf("ternary cond = %T, want *BinaryExpr", tern.Cond)
	}
	coal := mustParseExpr(t, `$a ?? $b ?? $c`, Variant(LangPS74)).(*BinaryExpr)
	if coal.Op != NullCoalesce {
		t.Fatalf("op = %s, want ??", coal.Op)
	}
	// Right-associative: $a ?? ($b ?? $c)
	if rhs, ok := coal.Y.(*BinaryExpr); !ok || rhs.Op != NullCoalesce {
		t.Fatalf("right of ?? = %#v, want right-associative ??", coal.Y)
	}
}

func TestOperatorTextMarshaling(t *testing.T) {
	var op BinaryOperator
	if err := json.Unmarshal([]byte(`"-EQ"`), &op); err != nil {
		t.Fatalf("UnmarshalText -EQ: %v", err)
	}
	if op != Eq {
		t.Fatalf("got %v, want Eq", op)
	}
	data, err := json.Marshal(op)
	if err != nil {
		t.Fatalf("MarshalText: %v", err)
	}
	if string(data) != `"-eq"` {
		t.Fatalf("marshaled = %s, want \"-eq\"", data)
	}

	var chain ChainOperator
	if err := chain.UnmarshalText([]byte("&&")); err != nil || chain != AndStmt {
		t.Fatalf("ChainOperator UnmarshalText = (%v, %v)", chain, err)
	}
}

package syntax

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string, opts ...ParserOption) *ScriptBlock {
	t.Helper()
	p := NewParser(opts...)
	sb, err := p.ParseString(src, "test.ps1")
	if err != nil {
		t.Fatalf("unexpected parse error for %q: %v", src, err)
	}
	return sb
}

func collectCommands(sb *ScriptBlock) []*Command {
	var cmds []*Command
	Walk(sb, func(n Node) bool {
		if c, ok := n.(*Command); ok {
			cmds = append(cmds, c)
		}
		return true
	})
	return cmds
}

func TestSimpleCommandsAndPipelines(t *testing.T) {
	sb := mustParse(t, "Get-ChildItem -Path C:\\Temp | Select-Object -First 5")
	if len(sb.Stmts) != 1 {
		t.Fatalf("expected 1 stmt, got %d", len(sb.Stmts))
	}
	pipe, ok := sb.Stmts[0].(*Pipeline)
	if !ok {
		t.Fatalf("expected *Pipeline, got %T", sb.Stmts[0])
	}
	if len(pipe.Elements) != 2 {
		t.Fatalf("expected 2 pipeline elements, got %d", len(pipe.Elements))
	}

	c0 := pipe.Elements[0].(*Command)
	if name, ok := c0.StaticName(); !ok || name != "Get-ChildItem" {
		t.Fatalf("cmd 0 StaticName = (%q, %v), want (Get-ChildItem, true)", name, ok)
	}
	c1 := pipe.Elements[1].(*Command)
	if name, ok := c1.StaticName(); !ok || name != "Select-Object" {
		t.Fatalf("cmd 1 StaticName = (%q, %v), want (Select-Object, true)", name, ok)
	}
}

func TestVersionGatingPS51VsPS7(t *testing.T) {
	ps7Only := []string{
		`echo a && echo b`,
		`echo a || echo b`,
		`Start-Sleep 1 &`,
	}

	p51 := NewParser(Variant(LangPS51))
	p70 := NewParser(Variant(LangPS70))
	p74 := NewParser(Variant(LangPS74))

	for _, src := range ps7Only {
		if _, err := p51.ParseString(src, "test.ps1"); err == nil {
			t.Errorf("LangPS51: expected error for %q, got nil", src)
		} else {
			var pe *ParseError
			if !errors.As(err, &pe) || !pe.VersionRestricted {
				t.Errorf("LangPS51: expected VersionRestricted ParseError for %q, got %v", src, err)
			}
		}

		if _, err := p70.ParseString(src, "test.ps1"); err != nil {
			t.Errorf("LangPS70: unexpected error for %q: %v", src, err)
		}
		if _, err := p74.ParseString(src, "test.ps1"); err != nil {
			t.Errorf("LangPS74: unexpected error for %q: %v", src, err)
		}
	}
}

func TestUnicodeEscapePS51VsPS7(t *testing.T) {
	src := `Write-Output "` + "`u{41}" + `"`

	sb51 := mustParse(t, src, Variant(LangPS51))
	c51 := collectCommands(sb51)[0]
	val51, ok51 := StaticValue(c51.Elements[1])
	if !ok51 || val51 != "u{41}" {
		t.Fatalf("PS5.1 `u{41}: got (%q, %v), want (\"u{41}\", true)", val51, ok51)
	}

	sb70 := mustParse(t, src, Variant(LangPS70))
	c70 := collectCommands(sb70)[0]
	val70, ok70 := StaticValue(c70.Elements[1])
	if !ok70 || val70 != "A" {
		t.Fatalf("PS7.0 `u{41}: got (%q, %v), want (\"A\", true)", val70, ok70)
	}
}

func TestObfuscationAndPolicyHelpers(t *testing.T) {
	t.Run("backtick_obfuscated_command", func(t *testing.T) {
		sb := mustParse(t, "Inv`oke-Ex`pression 'calc'")
		cmd := collectCommands(sb)[0]
		name, isStatic := cmd.StaticName()
		if !isStatic || name != "Invoke-Expression" {
			t.Fatalf("StaticName = (%q, %v), want (Invoke-Expression, true)", name, isStatic)
		}

		// Verify `n in a bareword expands to newline, matching native PowerShell.
		sbEsc := mustParse(t, "I`nvoke 'calc'")
		cmdEsc := collectCommands(sbEsc)[0]
		if escName, ok := cmdEsc.StaticName(); !ok || escName != "I\nvoke" {
			t.Fatalf("StaticName = (%q, %v), want (\"I\\nvoke\", true)", escName, ok)
		}
	})

	t.Run("unicode_dashes_and_smart_quotes", func(t *testing.T) {
		sb := mustParse(t, "Get-ChildItem \u2013Path \u2018C:\\Temp\u2019 \u2014Recurse")
		cmd := collectCommands(sb)[0]
		if len(cmd.Elements) != 4 {
			t.Fatalf("expected 4 elements, got %d", len(cmd.Elements))
		}
		p1, ok := cmd.Elements[1].(*CommandParameter)
		if !ok || p1.Name != "Path" {
			t.Fatalf("elem 1 = %#v, want CommandParameter(Path)", cmd.Elements[1])
		}
		if s, ok := StaticValue(cmd.Elements[2]); !ok || s != `C:\Temp` {
			t.Fatalf("elem 2 StaticValue = (%q, %v), want (C:\\Temp, true)", s, ok)
		}
		p3, ok := cmd.Elements[3].(*CommandParameter)
		if !ok || p3.Name != "Recurse" {
			t.Fatalf("elem 3 = %#v, want CommandParameter(Recurse)", cmd.Elements[3])
		}
	})

	t.Run("dynamic_call_and_dot_source_and_splat", func(t *testing.T) {
		sb := mustParse(t, "& $cmd @args; . ./helper.ps1")
		cmds := collectCommands(sb)
		if len(cmds) != 2 {
			t.Fatalf("expected 2 commands, got %d", len(cmds))
		}
		if !cmds[0].IsCallOperator() || cmds[0].IsDotSourced() {
			t.Fatalf("cmd 0 ops: call=%v dot=%v", cmds[0].IsCallOperator(), cmds[0].IsDotSourced())
		}
		if name, ok := cmds[0].StaticName(); ok {
			t.Fatalf("cmd 0 StaticName should be false, got (%q, true)", name)
		}
		if !cmds[0].HasSplat() {
			t.Fatalf("cmd 0 HasSplat should be true")
		}
		if !cmds[1].IsDotSourced() {
			t.Fatalf("cmd 1 IsDotSourced should be true")
		}
		if name, ok := cmds[1].StaticName(); !ok || name != "./helper.ps1" {
			t.Fatalf("cmd 1 StaticName = (%q, %v), want (./helper.ps1, true)", name, ok)
		}
	})

	t.Run("nested_subexpressions_in_strings_and_compound_words", func(t *testing.T) {
		sb := mustParse(t, `Write-Host "outer $("inner $(whoami)")" foo$(hostname)bar`)
		cmds := collectCommands(sb)
		var names []string
		for _, c := range cmds {
			n, _ := c.StaticName()
			names = append(names, n)
		}
		want := []string{"Write-Host", "whoami", "hostname"}
		if strings.Join(names, ",") != strings.Join(want, ",") {
			t.Fatalf("walked commands = %v, want %v", names, want)
		}
	})
}

func TestRedirections(t *testing.T) {
	sb := mustParse(t, `Write-Output > out.txt hello 2>&1 3>> warn.log`)
	cmd := collectCommands(sb)[0]
	if len(cmd.Elements) != 2 {
		t.Fatalf("expected 2 elements (Write-Output, hello), got %d", len(cmd.Elements))
	}
	if len(cmd.Redirections) != 3 {
		t.Fatalf("expected 3 redirections, got %d", len(cmd.Redirections))
	}
	if cmd.Redirections[0].Stream != RedirOutput || cmd.Redirections[0].Append {
		t.Fatalf("redir 0 = %+v", cmd.Redirections[0])
	}
	if cmd.Redirections[1].Stream != RedirError || cmd.Redirections[1].MergeTarget != RedirOutput {
		t.Fatalf("redir 1 = %+v", cmd.Redirections[1])
	}
	if cmd.Redirections[2].Stream != RedirWarning || !cmd.Redirections[2].Append {
		t.Fatalf("redir 2 = %+v", cmd.Redirections[2])
	}

	// Leading '>' is a bareword command name in PowerShell, not a redirection.
	sbLead := mustParse(t, `> out.txt echo hi`)
	leadCmd := collectCommands(sbLead)[0]
	if name, ok := leadCmd.StaticName(); !ok || name != ">" {
		t.Fatalf("leading '>' command StaticName = (%q, %v), want (\">\", true)", name, ok)
	}
	if len(leadCmd.Redirections) != 0 {
		t.Fatalf("leading '>' should have 0 redirections, got %d", len(leadCmd.Redirections))
	}

	// Invalid redirections must fail closed.
	invalid := []string{
		`echo >&1`,
		`echo 1>&2`,
		`echo 2>&3`,
		`echo >`,
	}
	p := NewParser()
	for _, src := range invalid {
		if _, err := p.ParseString(src, "test.ps1"); err == nil {
			t.Errorf("expected parse error for invalid redirection %q, got nil", src)
		}
	}
}

func TestStopParsingAndEndOfParams(t *testing.T) {
	t.Run("stop_parsing_ends_at_pipe", func(t *testing.T) {
		sb := mustParse(t, `cmd --% a; b | more`)
		cmds := collectCommands(sb)
		if len(cmds) != 2 {
			t.Fatalf("expected 2 commands, got %d", len(cmds))
		}
		if !cmds[0].HasStopParsing() {
			t.Fatalf("expected cmd 0 HasStopParsing=true")
		}
		if name, ok := cmds[1].StaticName(); !ok || name != "more" {
			t.Fatalf("cmd 1 StaticName = (%q, %v), want (more, true)", name, ok)
		}
	})

	t.Run("end_of_params", func(t *testing.T) {
		sb := mustParse(t, `echo -1 -foo:bar -- -notparam`)
		cmd := collectCommands(sb)[0]
		if len(cmd.Elements) != 5 {
			t.Fatalf("expected 5 elements, got %d", len(cmd.Elements))
		}
		if _, ok := cmd.Elements[1].(*BareWord); !ok {
			t.Fatalf("-1 should be *BareWord, got %T", cmd.Elements[1])
		}
		p2, ok := cmd.Elements[2].(*CommandParameter)
		if !ok || p2.Name != "foo" || !p2.HasColon || p2.Arg == nil {
			t.Fatalf("-foo:bar = %#v", cmd.Elements[2])
		}
		if _, ok := cmd.Elements[3].(*CommandParameter); !ok {
			t.Fatalf("-- should be *CommandParameter, got %T", cmd.Elements[3])
		}
		if _, ok := cmd.Elements[4].(*BareWord); !ok {
			t.Fatalf("-notparam after -- should be *BareWord, got %T", cmd.Elements[4])
		}
	})
}

func TestCommentsAndBacktickContinuation(t *testing.T) {
	src := "# leading comment\nGet-Process <# inline #> `\n  -Name pwsh # trailing\n"
	sb := mustParse(t, src, KeepComments(true))
	if len(sb.Comments) != 3 {
		t.Fatalf("expected 3 comments, got %d", len(sb.Comments))
	}
	if !sb.Comments[1].Block {
		t.Fatalf("expected comment 1 to be a block comment")
	}
	cmds := collectCommands(sb)
	if len(cmds) != 1 || len(cmds[0].Elements) != 3 {
		t.Fatalf("expected 1 command with 3 elements, got %d commands", len(cmds))
	}
}

func TestHereStrings(t *testing.T) {
	src := "Write-Output @\"\nline1 $(whoami)\nline2\n\"@\nWrite-Output @'\n$(notexec)\n'@"
	sb := mustParse(t, src)
	cmds := collectCommands(sb)
	if len(cmds) != 3 {
		t.Fatalf("expected 3 commands (Write-Output, whoami, Write-Output), got %d", len(cmds))
	}
	val, ok := StaticValue(cmds[2].Elements[1])
	if !ok || val != "$(notexec)" {
		t.Fatalf("single here-string value = (%q, %v), want (\"$(notexec)\", true)", val, ok)
	}
}

func TestBoundsAndErrors(t *testing.T) {
	t.Run("max_depth", func(t *testing.T) {
		src := strings.Repeat("$(", 20) + "echo hi" + strings.Repeat(")", 20)
		p := NewParser(MaxDepth(10))
		if _, err := p.ParseString(src, "deep.ps1"); err == nil {
			t.Fatalf("expected MaxDepth error, got nil")
		}
	})

	t.Run("max_input_bytes", func(t *testing.T) {
		p := NewParser(MaxInputBytes(10))
		if _, err := p.ParseString("Write-Output 'too long'", "big.ps1"); err == nil {
			t.Fatalf("expected MaxInputBytes error, got nil")
		}
	})

	t.Run("unterminated_constructs", func(t *testing.T) {
		bad := []string{
			`'unterminated`,
			`"unterminated`,
			`<# unterminated`,
			`$(echo hi`,
			`{ echo hi`,
			`(echo a; echo b)`,
			`echo hi |`,
			`echo hi &&`,
			`echo hi | "expr"`,
		}
		p := NewParser(Variant(LangPS74))
		for _, src := range bad {
			if _, err := p.ParseString(src, "bad.ps1"); err == nil {
				t.Errorf("expected error for %q, got nil", src)
			}
		}
	})
}

func TestDebugPrintAndUTF8BOM(t *testing.T) {
	sb := mustParse(t, "\xef\xbb\xbfGet-Date | Out-Null")
	var buf bytes.Buffer
	if err := DebugPrint(&buf, sb); err != nil {
		t.Fatalf("DebugPrint error: %v", err)
	}
	if !strings.Contains(buf.String(), `staticName="Get-Date"`) {
		t.Fatalf("unexpected DebugPrint output:\n%s", buf.String())
	}
}

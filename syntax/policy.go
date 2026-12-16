package syntax

import "strings"

// StaticValue returns the statically resolved string value of a command element
// or expression node when it contains no dynamic interpolation, variables, or
// runtime evaluation. Returns ("", false) for any dynamic or non-string node.
func StaticValue(n Node) (string, bool) {
	switch v := n.(type) {
	case *BareWord:
		return v.Value, true
	case *StringLit:
		return v.Value, true
	case *ExpandableString:
		var b strings.Builder
		for _, part := range v.Parts {
			lit, ok := part.(*StringLit)
			if !ok {
				return "", false
			}
			b.WriteString(lit.Value)
		}
		return b.String(), true
	case *CompoundWord:
		var b strings.Builder
		for _, part := range v.Parts {
			s, ok := StaticValue(part)
			if !ok {
				return "", false
			}
			b.WriteString(s)
		}
		return b.String(), true
	default:
		return "", false
	}
}

// StaticName returns the statically resolved command name (Element 0) of c,
// unescaping backticks and static string quotes. Returns ("", false) if the
// command name is dynamic (e.g. & $cmd, & ("i"+"ex"), & $(...)) or missing.
func (c *Command) StaticName() (string, bool) {
	if c == nil || len(c.Elements) == 0 {
		return "", false
	}
	return StaticValue(c.Elements[0])
}

// IsDotSourced reports whether the command is invoked via the dot-source operator (`.`).
func (c *Command) IsDotSourced() bool {
	return c != nil && c.InvocationOp == InvokeDot
}

// IsCallOperator reports whether the command is invoked via the call operator (`&`).
func (c *Command) IsCallOperator() bool {
	return c != nil && c.InvocationOp == InvokeCall
}

// HasSplat reports whether any command argument uses variable splatting (`@var`).
func (c *Command) HasSplat() bool {
	if c == nil {
		return false
	}
	for _, elem := range c.Elements {
		if v, ok := elem.(*VariableExpr); ok && v.Splat {
			return true
		}
	}
	return false
}

// HasStopParsing reports whether the command uses the stop-parsing token (`--%`).
func (c *Command) HasStopParsing() bool {
	if c == nil {
		return false
	}
	for _, elem := range c.Elements {
		if _, ok := elem.(*StopParsingArg); ok {
			return true
		}
	}
	return false
}

// FullName returns the canonical PowerShell full type name (including generic arguments
// and array ranks), such as "System.Collections.Generic.Dictionary[string,int[]]".
func (t *TypeExpr) FullName() string {
	if t == nil {
		return ""
	}
	var b strings.Builder
	writeTypeFullName(&b, t)
	return b.String()
}

func writeTypeFullName(b *strings.Builder, t *TypeExpr) {
	b.WriteString(t.Name)
	if len(t.GenericArgs) > 0 {
		b.WriteByte('[')
		for i, a := range t.GenericArgs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeTypeFullName(b, a)
		}
		b.WriteByte(']')
	}
	for _, r := range t.ArrayRanks {
		b.WriteByte('[')
		for i := 1; i < r; i++ {
			b.WriteByte(',')
		}
		b.WriteByte(']')
	}
	if t.Assembly != "" {
		b.WriteByte(',')
		b.WriteString(t.Assembly)
	}
}

// StaticTargetType returns the canonical target type name if the invocation targets
// a type literal (e.g. `[System.Diagnostics.Process]::Start(...)`).
func (m *InvokeMemberExpr) StaticTargetType() (string, bool) {
	if m == nil {
		return "", false
	}
	typ, ok := m.Target.(*TypeExpr)
	if !ok {
		return "", false
	}
	return typ.FullName(), true
}

// StaticMemberName returns the statically resolved method name, or ("", false)
// if the method name is dynamically computed (e.g. `$obj.$method()` or `$obj.("St"+"art")()`).
func (m *InvokeMemberExpr) StaticMemberName() (string, bool) {
	if m == nil {
		return "", false
	}
	return StaticValue(m.Member)
}

// StaticTargetType returns the canonical target type name if the member access targets
// a type literal (e.g. `[System.Environment]::UserName`).
func (m *MemberExpr) StaticTargetType() (string, bool) {
	if m == nil {
		return "", false
	}
	typ, ok := m.Target.(*TypeExpr)
	if !ok {
		return "", false
	}
	return typ.FullName(), true
}

// StaticMemberName returns the statically resolved member name, or ("", false)
// if the member name is dynamic (e.g. `$obj.$prop`).
func (m *MemberExpr) StaticMemberName() (string, bool) {
	if m == nil {
		return "", false
	}
	return StaticValue(m.Member)
}

// IsMerge reports whether the redirection merges one stream into another (e.g. `2>&1`, `*>&1`).
func (r *Redirection) IsMerge() bool {
	return r != nil && r.MergeTarget != RedirNone
}

// StaticTarget returns the statically resolved destination file path for a file redirection,
// or ("", false) for stream merges or dynamic targets (e.g. `> $path` or `> $(whoami).txt`).
func (r *Redirection) StaticTarget() (string, bool) {
	if r == nil || r.Target == nil {
		return "", false
	}
	return StaticValue(r.Target)
}

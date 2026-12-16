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

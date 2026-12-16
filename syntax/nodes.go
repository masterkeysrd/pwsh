package syntax

// Node is implemented by all PowerShell AST nodes.
type Node interface {
	Pos() Pos
	End() Pos
}

// Stmt is implemented by all statement nodes.
type Stmt interface {
	Node
	stmtNode()
}

// PipelineElement is implemented by elements that can appear inside a Pipeline
// (either a *Command or a *CommandExpr).
type PipelineElement interface {
	Node
	pipelineElemNode()
}

// CommandElement is implemented by elements that can appear inside a Command.
type CommandElement interface {
	Node
	cmdElemNode()
}

// Expr is implemented by all expression nodes.
type Expr interface {
	Node
	CommandElement
	exprNode()
}

// Comment represents a line comment (# ...) or inline block comment (<# ... #>).
type Comment struct {
	StartPos Pos
	EndPos   Pos
	Text     string
	Block    bool
}

func (c *Comment) Pos() Pos { return c.StartPos }
func (c *Comment) End() Pos { return c.EndPos }

// ScriptBlock is the root AST node of a PowerShell script or scriptblock literal.
type ScriptBlock struct {
	StartPos Pos
	EndPos   Pos
	Stmts    []Stmt
	Comments []*Comment
}

func (s *ScriptBlock) Pos() Pos { return s.StartPos }
func (s *ScriptBlock) End() Pos { return s.EndPos }

// PipelineChain represents a PS 7+ pipeline chain (Left && Right or Left || Right).
type PipelineChain struct {
	Left          Stmt // *Pipeline or nested *PipelineChain
	Op            ChainOperator
	OpPos         Pos
	Right         *Pipeline
	Background    bool
	BackgroundPos Pos
}

func (p *PipelineChain) stmtNode() {}
func (p *PipelineChain) Pos() Pos {
	if p.Left != nil {
		return p.Left.Pos()
	}
	return p.OpPos
}
func (p *PipelineChain) End() Pos {
	if p.Background && p.BackgroundPos.IsValid() {
		return Pos{
			Offset: p.BackgroundPos.Offset + 1,
			Line:   p.BackgroundPos.Line,
			Col:    p.BackgroundPos.Col + 1,
		}
	}
	if p.Right != nil {
		return p.Right.End()
	}
	return p.OpPos
}

// Pipeline represents one or more pipeline elements connected by '|',
// optionally followed by the PS 6+ background operator '&'.
type Pipeline struct {
	Elements      []PipelineElement
	Background    bool
	BackgroundPos Pos
}

func (p *Pipeline) stmtNode() {}
func (p *Pipeline) Pos() Pos {
	if len(p.Elements) > 0 {
		return p.Elements[0].Pos()
	}
	return p.BackgroundPos
}
func (p *Pipeline) End() Pos {
	if p.Background && p.BackgroundPos.IsValid() {
		return Pos{
			Offset: p.BackgroundPos.Offset + 1,
			Line:   p.BackgroundPos.Line,
			Col:    p.BackgroundPos.Col + 1,
		}
	}
	if len(p.Elements) > 0 {
		return p.Elements[len(p.Elements)-1].End()
	}
	return p.BackgroundPos
}

// Command represents a PowerShell command invocation (CommandAst).
type Command struct {
	InvocationOp  InvocationOp
	InvocationPos Pos
	Elements      []CommandElement
	Redirections  []*Redirection
}

func (c *Command) pipelineElemNode() {}
func (c *Command) Pos() Pos {
	if c.InvocationOp != InvokeNone && c.InvocationPos.IsValid() {
		return c.InvocationPos
	}
	if len(c.Elements) > 0 {
		return c.Elements[0].Pos()
	}
	if len(c.Redirections) > 0 {
		return c.Redirections[0].Pos()
	}
	return Pos{}
}
func (c *Command) End() Pos {
	var end Pos
	if len(c.Elements) > 0 {
		end = c.Elements[len(c.Elements)-1].End()
	}
	if len(c.Redirections) > 0 {
		if rEnd := c.Redirections[len(c.Redirections)-1].End(); rEnd.Offset > end.Offset {
			end = rEnd
		}
	}
	if !end.IsValid() && c.InvocationPos.IsValid() {
		return Pos{
			Offset: c.InvocationPos.Offset + 1,
			Line:   c.InvocationPos.Line,
			Col:    c.InvocationPos.Col + 1,
		}
	}
	return end
}

// CommandExpr represents an expression used as a pipeline element (CommandExpressionAst).
type CommandExpr struct {
	Expr         Expr
	Redirections []*Redirection
}

func (c *CommandExpr) pipelineElemNode() {}
func (c *CommandExpr) Pos() Pos {
	if c.Expr != nil {
		return c.Expr.Pos()
	}
	if len(c.Redirections) > 0 {
		return c.Redirections[0].Pos()
	}
	return Pos{}
}
func (c *CommandExpr) End() Pos {
	var end Pos
	if c.Expr != nil {
		end = c.Expr.End()
	}
	if len(c.Redirections) > 0 {
		if rEnd := c.Redirections[len(c.Redirections)-1].End(); rEnd.Offset > end.Offset {
			end = rEnd
		}
	}
	return end
}

// CommandParameter represents a named command parameter (-Name, -Name:Arg, or --).
type CommandParameter struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
	Name     string // parameter name without leading dash or trailing colon; "-" for "--"
	HasColon bool
	Arg      CommandElement // non-nil when bound via -Name:Arg
}

func (p *CommandParameter) cmdElemNode() {}
func (p *CommandParameter) Pos() Pos     { return p.StartPos }
func (p *CommandParameter) End() Pos {
	if p.Arg != nil && p.Arg.End().Offset > p.EndPos.Offset {
		return p.Arg.End()
	}
	return p.EndPos
}

// BareWord represents an unquoted static word in command mode.
type BareWord struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
	Value    string // unescaped static value
}

func (w *BareWord) cmdElemNode() {}
func (w *BareWord) exprNode()    {}
func (w *BareWord) Pos() Pos     { return w.StartPos }
func (w *BareWord) End() Pos     { return w.EndPos }

// CompoundWord represents adjacent unspaced command argument fragments
// (such as foo"bar"$x or foo$(whoami)bar) merged into one argument.
type CompoundWord struct {
	Parts []CommandElement
}

func (w *CompoundWord) cmdElemNode() {}
func (w *CompoundWord) exprNode()    {}
func (w *CompoundWord) Pos() Pos {
	if len(w.Parts) > 0 {
		return w.Parts[0].Pos()
	}
	return Pos{}
}
func (w *CompoundWord) End() Pos {
	if len(w.Parts) > 0 {
		return w.Parts[len(w.Parts)-1].End()
	}
	return Pos{}
}

// StopParsingArg represents the verbatim argument tail following `--%`.
type StopParsingArg struct {
	StartPos Pos
	EndPos   Pos
	Raw      string // includes leading "--%" or verbatim tail text
	Value    string // verbatim tail text after "--%"
}

func (s *StopParsingArg) cmdElemNode() {}
func (s *StopParsingArg) Pos() Pos     { return s.StartPos }
func (s *StopParsingArg) End() Pos     { return s.EndPos }

// Redirection represents a file redirection (> file, 2>> err.log)
// or a stream-merging redirection (2>&1, *>&1).
type Redirection struct {
	StartPos    Pos
	EndPos      Pos
	Stream      RedirStream
	Append      bool
	MergeTarget RedirStream    // non-zero for merging redirections (e.g. RedirOutput for 2>&1)
	Target      CommandElement // non-nil for file redirections
}

func (r *Redirection) Pos() Pos { return r.StartPos }
func (r *Redirection) End() Pos {
	if r.Target != nil && r.Target.End().Offset > r.EndPos.Offset {
		return r.Target.End()
	}
	return r.EndPos
}

// StringLit represents a single-quoted string, single-quoted here-string,
// or a static text fragment inside an ExpandableString.
type StringLit struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
	Value    string
	Kind     StringKind
}

func (s *StringLit) cmdElemNode() {}
func (s *StringLit) exprNode()    {}
func (s *StringLit) Pos() Pos     { return s.StartPos }
func (s *StringLit) End() Pos     { return s.EndPos }

// ExpandableString represents a double-quoted string or double-quoted here-string
// that may contain interpolated variables ($x) and subexpressions ($(...)).
type ExpandableString struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
	Kind     StringKind
	Parts    []Node // *StringLit, *VariableExpr, *SubExpr
}

func (s *ExpandableString) cmdElemNode() {}
func (s *ExpandableString) exprNode()    {}
func (s *ExpandableString) Pos() Pos     { return s.StartPos }
func (s *ExpandableString) End() Pos     { return s.EndPos }

// VariableExpr represents a variable reference ($x, $env:PATH, ${name}, @splat).
type VariableExpr struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
	Scope    string // e.g. "local", "script", "global", "private", "env", "using", drive name
	Name     string
	Braced   bool
	Splat    bool
}

func (v *VariableExpr) cmdElemNode() {}
func (v *VariableExpr) exprNode()    {}
func (v *VariableExpr) Pos() Pos     { return v.StartPos }
func (v *VariableExpr) End() Pos     { return v.EndPos }

// NumberLit represents a numeric literal token.
type NumberLit struct {
	StartPos Pos
	EndPos   Pos
	Raw      string
}

func (n *NumberLit) cmdElemNode() {}
func (n *NumberLit) exprNode()    {}
func (n *NumberLit) Pos() Pos     { return n.StartPos }
func (n *NumberLit) End() Pos     { return n.EndPos }

// ParenExpr represents a parenthesized pipeline expression (...).
type ParenExpr struct {
	LParen   Pos
	Pipeline Stmt // *Pipeline or *PipelineChain
	RParen   Pos
}

func (p *ParenExpr) cmdElemNode() {}
func (p *ParenExpr) exprNode()    {}
func (p *ParenExpr) Pos() Pos     { return p.LParen }
func (p *ParenExpr) End() Pos {
	return Pos{Offset: p.RParen.Offset + 1, Line: p.RParen.Line, Col: p.RParen.Col + 1}
}

// SubExpr represents a subexpression $( ... ).
type SubExpr struct {
	StartPos Pos
	EndPos   Pos
	Stmts    []Stmt
}

func (s *SubExpr) cmdElemNode() {}
func (s *SubExpr) exprNode()    {}
func (s *SubExpr) Pos() Pos     { return s.StartPos }
func (s *SubExpr) End() Pos     { return s.EndPos }

// ArrayExpr represents an array subexpression @( ... ).
type ArrayExpr struct {
	StartPos Pos
	EndPos   Pos
	Stmts    []Stmt
}

func (a *ArrayExpr) cmdElemNode() {}
func (a *ArrayExpr) exprNode()    {}
func (a *ArrayExpr) Pos() Pos     { return a.StartPos }
func (a *ArrayExpr) End() Pos     { return a.EndPos }

// ArrayLiteral represents a comma-separated list of elements (a, b, c).
type ArrayLiteral struct {
	Elements []Expr
}

func (a *ArrayLiteral) cmdElemNode() {}
func (a *ArrayLiteral) exprNode()    {}
func (a *ArrayLiteral) Pos() Pos {
	if len(a.Elements) > 0 {
		return a.Elements[0].Pos()
	}
	return Pos{}
}
func (a *ArrayLiteral) End() Pos {
	if len(a.Elements) > 0 {
		return a.Elements[len(a.Elements)-1].End()
	}
	return Pos{}
}

// ScriptBlockExpr represents a scriptblock literal { ... }.
type ScriptBlockExpr struct {
	LBrace Pos
	Block  *ScriptBlock
	RBrace Pos
}

func (s *ScriptBlockExpr) cmdElemNode() {}
func (s *ScriptBlockExpr) exprNode()    {}
func (s *ScriptBlockExpr) Pos() Pos     { return s.LBrace }
func (s *ScriptBlockExpr) End() Pos {
	return Pos{Offset: s.RBrace.Offset + 1, Line: s.RBrace.Line, Col: s.RBrace.Col + 1}
}

// BinaryExpr represents a binary operator expression (X Op Y).
type BinaryExpr struct {
	X     Expr
	Op    BinaryOperator
	OpPos Pos
	Y     Expr
}

func (b *BinaryExpr) cmdElemNode() {}
func (b *BinaryExpr) exprNode()    {}
func (b *BinaryExpr) Pos() Pos {
	if b.X != nil {
		return b.X.Pos()
	}
	return b.OpPos
}
func (b *BinaryExpr) End() Pos {
	if b.Y != nil {
		return b.Y.End()
	}
	return b.OpPos
}

// UnaryExpr represents a prefix or postfix unary expression (e.g. !$x, -not $x, -$n, ++$i, $i++).
type UnaryExpr struct {
	Op      UnaryOperator
	OpPos   Pos
	X       Expr
	Postfix bool
}

func (u *UnaryExpr) cmdElemNode() {}
func (u *UnaryExpr) exprNode()    {}
func (u *UnaryExpr) Pos() Pos {
	if u.Postfix && u.X != nil {
		return u.X.Pos()
	}
	return u.OpPos
}
func (u *UnaryExpr) End() Pos {
	if u.Postfix {
		n := uint32(len(u.Op.String()))
		return Pos{Offset: u.OpPos.Offset + n, Line: u.OpPos.Line, Col: u.OpPos.Col + n}
	}
	if u.X != nil {
		return u.X.End()
	}
	return u.OpPos
}

// TernaryExpr represents a PS 7+ conditional ternary expression (Cond ? True : False).
type TernaryExpr struct {
	Cond     Expr
	Question Pos
	True     Expr
	Colon    Pos
	False    Expr
}

func (t *TernaryExpr) cmdElemNode() {}
func (t *TernaryExpr) exprNode()    {}
func (t *TernaryExpr) Pos() Pos {
	if t.Cond != nil {
		return t.Cond.Pos()
	}
	return t.Question
}
func (t *TernaryExpr) End() Pos {
	if t.False != nil {
		return t.False.End()
	}
	return t.Colon
}

// TypeExpr represents a PowerShell type literal such as [int], [string[]], or
// [System.Collections.Generic.Dictionary[string, int[]]].
type TypeExpr struct {
	StartPos    Pos
	EndPos      Pos
	Raw         string
	Name        string
	GenericArgs []*TypeExpr
	ArrayRanks  []int // each entry is the number of dimensions (1 for [], 2 for [,], ...)
}

func (t *TypeExpr) cmdElemNode() {}
func (t *TypeExpr) exprNode()    {}
func (t *TypeExpr) Pos() Pos     { return t.StartPos }
func (t *TypeExpr) End() Pos     { return t.EndPos }

// ConvertExpr represents a type cast expression ([Type]Expr).
type ConvertExpr struct {
	Type *TypeExpr
	X    Expr
}

func (c *ConvertExpr) cmdElemNode() {}
func (c *ConvertExpr) exprNode()    {}
func (c *ConvertExpr) Pos() Pos {
	if c.Type != nil {
		return c.Type.Pos()
	}
	if c.X != nil {
		return c.X.Pos()
	}
	return Pos{}
}
func (c *ConvertExpr) End() Pos {
	if c.X != nil {
		return c.X.End()
	}
	if c.Type != nil {
		return c.Type.End()
	}
	return Pos{}
}

// MemberExpr represents property or static member access (Target.Member, Target?.Member, Target::Member).
type MemberExpr struct {
	Target Expr
	Op     MemberOperator
	OpPos  Pos
	Member Expr
}

func (m *MemberExpr) cmdElemNode() {}
func (m *MemberExpr) exprNode()    {}
func (m *MemberExpr) IsStatic() bool {
	return m.Op == MemberStatic
}
func (m *MemberExpr) IsNullConditional() bool {
	return m.Op == MemberNullDot
}
func (m *MemberExpr) Pos() Pos {
	if m.Target != nil {
		return m.Target.Pos()
	}
	return m.OpPos
}
func (m *MemberExpr) End() Pos {
	if m.Member != nil {
		return m.Member.End()
	}
	return m.OpPos
}

// InvokeMemberExpr represents a method invocation (Target.Method(args), Target::Method(args), Target?.Method(args)).
type InvokeMemberExpr struct {
	Target   Expr
	Op       MemberOperator
	OpPos    Pos
	Member   Expr
	TypeArgs []*TypeExpr // optional PS 7.3+ generic method type arguments
	LParen   Pos
	Args     []Expr
	RParen   Pos
}

func (m *InvokeMemberExpr) cmdElemNode() {}
func (m *InvokeMemberExpr) exprNode()    {}
func (m *InvokeMemberExpr) IsStatic() bool {
	return m.Op == MemberStatic
}
func (m *InvokeMemberExpr) IsNullConditional() bool {
	return m.Op == MemberNullDot
}
func (m *InvokeMemberExpr) Pos() Pos {
	if m.Target != nil {
		return m.Target.Pos()
	}
	return m.OpPos
}
func (m *InvokeMemberExpr) End() Pos {
	return Pos{Offset: m.RParen.Offset + 1, Line: m.RParen.Line, Col: m.RParen.Col + 1}
}

// IndexExpr represents an indexing expression (Target[Index] or PS 7+ Target?[Index]).
type IndexExpr struct {
	Target          Expr
	NullConditional bool
	LBrack          Pos
	Index           Expr
	RBrack          Pos
}

func (ix *IndexExpr) cmdElemNode() {}
func (ix *IndexExpr) exprNode()    {}
func (ix *IndexExpr) Pos() Pos {
	if ix.Target != nil {
		return ix.Target.Pos()
	}
	return ix.LBrack
}
func (ix *IndexExpr) End() Pos {
	return Pos{Offset: ix.RBrack.Offset + 1, Line: ix.RBrack.Line, Col: ix.RBrack.Col + 1}
}

// HashtableEntry represents one `Key = Value` pair inside a HashtableExpr.
type HashtableEntry struct {
	Key       Expr
	AssignPos Pos
	Value     Stmt
}

func (e *HashtableEntry) Pos() Pos {
	if e.Key != nil {
		return e.Key.Pos()
	}
	return e.AssignPos
}
func (e *HashtableEntry) End() Pos {
	if e.Value != nil {
		return e.Value.End()
	}
	return e.AssignPos
}

// HashtableExpr represents a hashtable literal (@{ Key = Value; ... }).
type HashtableExpr struct {
	StartPos Pos
	EndPos   Pos
	Entries  []*HashtableEntry
}

func (h *HashtableExpr) cmdElemNode() {}
func (h *HashtableExpr) exprNode()    {}
func (h *HashtableExpr) Pos() Pos     { return h.StartPos }
func (h *HashtableExpr) End() Pos     { return h.EndPos }

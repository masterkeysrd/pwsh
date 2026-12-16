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
	StartPos     Pos
	EndPos       Pos
	Using        []*UsingStmt
	ParamBlock   *ParamBlock
	DynamicParam *NamedBlock
	Begin        *NamedBlock
	Process      *NamedBlock
	EndBlock     *NamedBlock
	Clean        *NamedBlock
	Traps        []*TrapStmt
	Stmts        []Stmt
	Comments     []*Comment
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

// TypeExpr represents a PowerShell type literal such as [int], [string[]],
// [System.Collections.Generic.Dictionary[string, int[]]], or an assembly-qualified
// type such as [System.Collections.Generic.List[string], System.Private.CoreLib].
type TypeExpr struct {
	StartPos    Pos
	EndPos      Pos
	Raw         string
	Name        string
	GenericArgs []*TypeExpr
	ArrayRanks  []int  // each entry is the number of dimensions (1 for [], 2 for [,], ...)
	Assembly    string // optional assembly qualifier following ',' inside '[...]'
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

// NamedBlockKind identifies a PowerShell scriptblock section.
type NamedBlockKind uint8

const (
	BlockImplicit NamedBlockKind = iota
	BlockDynamicParam
	BlockBegin
	BlockProcess
	BlockEnd
	BlockClean
)

func (k NamedBlockKind) String() string {
	switch k {
	case BlockImplicit:
		return "implicit"
	case BlockDynamicParam:
		return "dynamicparam"
	case BlockBegin:
		return "begin"
	case BlockProcess:
		return "process"
	case BlockEnd:
		return "end"
	case BlockClean:
		return "clean"
	default:
		return ""
	}
}

// NamedBlock represents a named scriptblock section (begin/process/end/clean/dynamicparam).
type NamedBlock struct {
	Kind    NamedBlockKind
	NamePos Pos
	LBrace  Pos
	Traps   []*TrapStmt
	Stmts   []Stmt
	RBrace  Pos
}

func (b *NamedBlock) Pos() Pos { return b.NamePos }
func (b *NamedBlock) End() Pos {
	return Pos{Offset: b.RBrace.Offset + 1, Line: b.RBrace.Line, Col: b.RBrace.Col + 1}
}

// StmtBlock represents a braced statement block `{ ... }` used by control-flow constructs.
type StmtBlock struct {
	LBrace Pos
	Traps  []*TrapStmt
	Stmts  []Stmt
	RBrace Pos
}

func (b *StmtBlock) Pos() Pos { return b.LBrace }
func (b *StmtBlock) End() Pos {
	return Pos{Offset: b.RBrace.Offset + 1, Line: b.RBrace.Line, Col: b.RBrace.Col + 1}
}

// NamedAttrArg represents a `Name = Value` (or shorthand `Name`) argument inside an Attribute.
type NamedAttrArg struct {
	Name    string
	NamePos Pos
	Value   Expr // nil for shorthand flags like `[Parameter(Mandatory)]`
}

func (a *NamedAttrArg) Pos() Pos { return a.NamePos }
func (a *NamedAttrArg) End() Pos {
	if a.Value != nil {
		return a.Value.End()
	}
	n := uint32(len(a.Name))
	return Pos{Offset: a.NamePos.Offset + n, Line: a.NamePos.Line, Col: a.NamePos.Col + n}
}

// Attribute represents a PowerShell attribute such as `[CmdletBinding()]` or `[Parameter(Mandatory, Position=0)]`.
type Attribute struct {
	StartPos  Pos
	EndPos    Pos
	Type      *TypeExpr
	PosArgs   []Expr
	NamedArgs []*NamedAttrArg
}

func (a *Attribute) Pos() Pos { return a.StartPos }
func (a *Attribute) End() Pos { return a.EndPos }

// Parameter represents a parameter declaration inside `param(...)`, a function signature, or a class method.
type Parameter struct {
	StartPos   Pos
	EndPos     Pos
	Attributes []*Attribute
	Type       *TypeExpr
	Name       *VariableExpr
	Default    Expr
}

func (p *Parameter) Pos() Pos { return p.StartPos }
func (p *Parameter) End() Pos { return p.EndPos }

// ParamBlock represents a `param(...)` block with optional preceding attributes (e.g. `[CmdletBinding()]`).
type ParamBlock struct {
	StartPos   Pos
	EndPos     Pos
	Attributes []*Attribute
	Params     []*Parameter
}

func (p *ParamBlock) Pos() Pos { return p.StartPos }
func (p *ParamBlock) End() Pos { return p.EndPos }

// AssignmentStmt represents an assignment (`Left Op Right`), where Right may be any statement or pipeline.
type AssignmentStmt struct {
	Left  Expr
	Op    AssignOperator
	OpPos Pos
	Right Stmt
}

func (a *AssignmentStmt) stmtNode() {}
func (a *AssignmentStmt) Pos() Pos {
	if a.Left != nil {
		return a.Left.Pos()
	}
	return a.OpPos
}
func (a *AssignmentStmt) End() Pos {
	if a.Right != nil {
		return a.Right.End()
	}
	return a.OpPos
}

// IfClause represents one `if (...) { ... }` or `elseif (...) { ... }` branch.
type IfClause struct {
	KeywordPos Pos
	Cond       Stmt
	Body       *StmtBlock
}

func (c *IfClause) Pos() Pos { return c.KeywordPos }
func (c *IfClause) End() Pos {
	if c.Body != nil {
		return c.Body.End()
	}
	return c.KeywordPos
}

// IfStmt represents an `if / elseif / else` statement.
type IfStmt struct {
	Clauses []*IfClause
	ElsePos Pos
	Else    *StmtBlock
}

func (s *IfStmt) stmtNode() {}
func (s *IfStmt) Pos() Pos {
	if len(s.Clauses) > 0 {
		return s.Clauses[0].Pos()
	}
	return s.ElsePos
}
func (s *IfStmt) End() Pos {
	if s.Else != nil {
		return s.Else.End()
	}
	if len(s.Clauses) > 0 {
		return s.Clauses[len(s.Clauses)-1].End()
	}
	return s.ElsePos
}

// SwitchClause represents one condition-action pair (or `default { ... }`) in a SwitchStmt.
type SwitchClause struct {
	StartPos  Pos
	Condition Expr // nil when Default is true
	Default   bool
	Body      *StmtBlock
}

func (c *SwitchClause) Pos() Pos { return c.StartPos }
func (c *SwitchClause) End() Pos {
	if c.Body != nil {
		return c.Body.End()
	}
	return c.StartPos
}

// SwitchStmt represents a PowerShell `switch` statement.
type SwitchStmt struct {
	Label     string
	LabelPos  Pos
	SwitchPos Pos
	Flags     []string // e.g. "regex", "wildcard", "exact", "casesensitive", "parallel"
	File      Expr     // non-nil when `-File <expr>` is used
	Condition Stmt     // non-nil when `(<pipeline>)` is used
	LBrace    Pos
	Clauses   []*SwitchClause
	RBrace    Pos
}

func (s *SwitchStmt) stmtNode() {}
func (s *SwitchStmt) Pos() Pos {
	if s.Label != "" && s.LabelPos.IsValid() {
		return s.LabelPos
	}
	return s.SwitchPos
}
func (s *SwitchStmt) End() Pos {
	return Pos{Offset: s.RBrace.Offset + 1, Line: s.RBrace.Line, Col: s.RBrace.Col + 1}
}

// ForStmt represents a `for (Init; Cond; Iter) { Body }` loop.
type ForStmt struct {
	Label    string
	LabelPos Pos
	ForPos   Pos
	Init     Stmt
	Cond     Stmt
	Iter     Stmt
	Body     *StmtBlock
}

func (s *ForStmt) stmtNode() {}
func (s *ForStmt) Pos() Pos {
	if s.Label != "" && s.LabelPos.IsValid() {
		return s.LabelPos
	}
	return s.ForPos
}
func (s *ForStmt) End() Pos {
	if s.Body != nil {
		return s.Body.End()
	}
	return s.ForPos
}

// ForEachStmt represents a `foreach ($var in $collection) { Body }` loop (including PS 7 `-Parallel`).
type ForEachStmt struct {
	Label         string
	LabelPos      Pos
	ForEachPos    Pos
	Parallel      bool
	ThrottleLimit Expr
	Variable      *VariableExpr
	InPos         Pos
	Collection    Stmt
	Body          *StmtBlock
}

func (s *ForEachStmt) stmtNode() {}
func (s *ForEachStmt) Pos() Pos {
	if s.Label != "" && s.LabelPos.IsValid() {
		return s.LabelPos
	}
	return s.ForEachPos
}
func (s *ForEachStmt) End() Pos {
	if s.Body != nil {
		return s.Body.End()
	}
	return s.ForEachPos
}

// WhileStmt represents a `while (Cond) { Body }` loop.
type WhileStmt struct {
	Label    string
	LabelPos Pos
	WhilePos Pos
	Cond     Stmt
	Body     *StmtBlock
}

func (s *WhileStmt) stmtNode() {}
func (s *WhileStmt) Pos() Pos {
	if s.Label != "" && s.LabelPos.IsValid() {
		return s.LabelPos
	}
	return s.WhilePos
}
func (s *WhileStmt) End() Pos {
	if s.Body != nil {
		return s.Body.End()
	}
	return s.WhilePos
}

// DoStmt represents a `do { Body } while (Cond)` or `do { Body } until (Cond)` loop.
type DoStmt struct {
	Label    string
	LabelPos Pos
	DoPos    Pos
	Body     *StmtBlock
	Until    bool
	CondPos  Pos
	Cond     Stmt
	EndPos   Pos
}

func (s *DoStmt) stmtNode() {}
func (s *DoStmt) Pos() Pos {
	if s.Label != "" && s.LabelPos.IsValid() {
		return s.LabelPos
	}
	return s.DoPos
}
func (s *DoStmt) End() Pos { return s.EndPos }

// CatchClause represents a `catch [Type1], [Type2] { Body }` handler in a TryStmt.
type CatchClause struct {
	CatchPos Pos
	Types    []*TypeExpr
	Body     *StmtBlock
}

func (c *CatchClause) Pos() Pos { return c.CatchPos }
func (c *CatchClause) End() Pos {
	if c.Body != nil {
		return c.Body.End()
	}
	return c.CatchPos
}

// TryStmt represents a `try { ... } catch ... { ... } finally { ... }` statement.
type TryStmt struct {
	TryPos     Pos
	Body       *StmtBlock
	Catches    []*CatchClause
	FinallyPos Pos
	Finally    *StmtBlock
}

func (s *TryStmt) stmtNode() {}
func (s *TryStmt) Pos() Pos  { return s.TryPos }
func (s *TryStmt) End() Pos {
	if s.Finally != nil {
		return s.Finally.End()
	}
	if len(s.Catches) > 0 {
		return s.Catches[len(s.Catches)-1].End()
	}
	if s.Body != nil {
		return s.Body.End()
	}
	return s.TryPos
}

// TrapStmt represents a `trap [Type] { Body }` error handler.
type TrapStmt struct {
	TrapPos Pos
	Type    *TypeExpr
	Body    *StmtBlock
}

func (s *TrapStmt) stmtNode() {}
func (s *TrapStmt) Pos() Pos  { return s.TrapPos }
func (s *TrapStmt) End() Pos {
	if s.Body != nil {
		return s.Body.End()
	}
	return s.TrapPos
}

// FlowControlKind identifies a flow-control statement keyword.
type FlowControlKind uint8

const (
	FlowBreak FlowControlKind = iota
	FlowContinue
	FlowReturn
	FlowThrow
	FlowExit
)

func (k FlowControlKind) String() string {
	switch k {
	case FlowBreak:
		return "break"
	case FlowContinue:
		return "continue"
	case FlowReturn:
		return "return"
	case FlowThrow:
		return "throw"
	case FlowExit:
		return "exit"
	default:
		return ""
	}
}

// FlowControlStmt represents `break`, `continue`, `return`, `throw`, or `exit`.
type FlowControlStmt struct {
	Kind     FlowControlKind
	StartPos Pos
	EndPos   Pos
	Label    Expr // optional label for break / continue
	Pipeline Stmt // optional expression/pipeline for return / throw / exit
}

func (s *FlowControlStmt) stmtNode() {}
func (s *FlowControlStmt) Pos() Pos  { return s.StartPos }
func (s *FlowControlStmt) End() Pos {
	if s.Pipeline != nil && s.Pipeline.End().Offset > s.EndPos.Offset {
		return s.Pipeline.End()
	}
	if s.Label != nil && s.Label.End().Offset > s.EndPos.Offset {
		return s.Label.End()
	}
	return s.EndPos
}

// FunctionKind identifies the declaration keyword of a FunctionDef.
type FunctionKind uint8

const (
	FuncFunction FunctionKind = iota
	FuncFilter
	FuncWorkflow
	FuncConfiguration
)

func (k FunctionKind) String() string {
	switch k {
	case FuncFunction:
		return "function"
	case FuncFilter:
		return "filter"
	case FuncWorkflow:
		return "workflow"
	case FuncConfiguration:
		return "configuration"
	default:
		return ""
	}
}

// FunctionDef represents a `function`, `filter`, `workflow`, or `configuration` definition.
type FunctionDef struct {
	Kind     FunctionKind
	StartPos Pos
	Name     string
	NamePos  Pos
	Params   []*Parameter // inline parameters `function Foo($a, $b) { ... }`
	Body     *ScriptBlock
	EndPos   Pos
}

func (f *FunctionDef) stmtNode() {}
func (f *FunctionDef) Pos() Pos  { return f.StartPos }
func (f *FunctionDef) End() Pos  { return f.EndPos }

// UsingKind identifies the target kind of a `using` directive.
type UsingKind uint8

const (
	UsingNamespace UsingKind = iota
	UsingModule
	UsingAssembly
	UsingCommand
)

func (k UsingKind) String() string {
	switch k {
	case UsingNamespace:
		return "namespace"
	case UsingModule:
		return "module"
	case UsingAssembly:
		return "assembly"
	case UsingCommand:
		return "command"
	default:
		return ""
	}
}

// UsingStmt represents a `using namespace|module|assembly|command ...` directive.
type UsingStmt struct {
	StartPos Pos
	EndPos   Pos
	Kind     UsingKind
	Name     Expr
	Alias    string
}

func (u *UsingStmt) stmtNode() {}
func (u *UsingStmt) Pos() Pos  { return u.StartPos }
func (u *UsingStmt) End() Pos  { return u.EndPos }

// DataStmt represents a `data [Variable] [-SupportedCommand ...] { Body }` section.
type DataStmt struct {
	StartPos Pos
	Variable string
	Commands []Expr
	Body     *StmtBlock
}

func (d *DataStmt) stmtNode() {}
func (d *DataStmt) Pos() Pos  { return d.StartPos }
func (d *DataStmt) End() Pos {
	if d.Body != nil {
		return d.Body.End()
	}
	return d.StartPos
}

// TypeDefKind distinguishes `class` vs `enum` type definitions.
type TypeDefKind uint8

const (
	TypeClass TypeDefKind = iota
	TypeEnum
)

func (k TypeDefKind) String() string {
	switch k {
	case TypeClass:
		return "class"
	case TypeEnum:
		return "enum"
	default:
		return ""
	}
}

// MemberDefKind identifies a class/enum member kind.
type MemberDefKind uint8

const (
	MemberProperty MemberDefKind = iota
	MemberMethod
	MemberConstructor
	MemberEnumValue
)

// MemberDef represents a property, method, constructor, or enum value inside a TypeDef.
type MemberDef struct {
	StartPos   Pos
	EndPos     Pos
	Kind       MemberDefKind
	Attributes []*Attribute
	Static     bool
	Hidden     bool
	Type       *TypeExpr
	Name       string
	Params     []*Parameter
	Init       Expr
	Body       *ScriptBlock
}

func (m *MemberDef) Pos() Pos { return m.StartPos }
func (m *MemberDef) End() Pos { return m.EndPos }

// TypeDef represents a PowerShell 5+ `class` or `enum` definition.
type TypeDef struct {
	StartPos   Pos
	EndPos     Pos
	Kind       TypeDefKind
	Attributes []*Attribute
	Name       string
	BaseTypes  []*TypeExpr
	Members    []*MemberDef
}

func (t *TypeDef) stmtNode() {}
func (t *TypeDef) Pos() Pos  { return t.StartPos }
func (t *TypeDef) End() Pos  { return t.EndPos }

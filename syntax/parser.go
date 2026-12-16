package syntax

import (
	"fmt"
	"io"
	"strings"
)

const (
	defaultMaxDepth      = 128
	defaultMaxInputBytes = 16 << 20 // 16 MiB
)

// ParserOption configures a Parser created with NewParser.
type ParserOption func(*Parser)

// Variant selects the PowerShell language version to target (default: LangLatest).
func Variant(v LangVariant) ParserOption {
	return func(p *Parser) {
		p.lang = v
	}
}

// KeepComments controls whether line and block comments are preserved on ScriptBlock.Comments.
func KeepComments(enabled bool) ParserOption {
	return func(p *Parser) {
		p.keepComments = enabled
	}
}

// RecoverErrors allows the parser to collect up to maxErrors parse errors before aborting.
// A value of 0 (the default) fails closed on the first error.
func RecoverErrors(maxErrors int) ParserOption {
	return func(p *Parser) {
		if maxErrors < 0 {
			maxErrors = 0
		}
		p.maxErrors = maxErrors
	}
}

// MaxDepth sets the maximum nesting depth for grouped expressions, scriptblocks,
// and interpolated subexpressions. Default is 128.
func MaxDepth(depth int) ParserOption {
	return func(p *Parser) {
		if depth > 0 {
			p.maxDepth = depth
		}
	}
}

// MaxInputBytes sets the maximum allowed input size in bytes. Default is 16 MiB.
func MaxInputBytes(n int64) ParserOption {
	return func(p *Parser) {
		if n > 0 {
			p.maxInputBytes = n
		}
	}
}

// Parser parses PowerShell source code into a *ScriptBlock AST.
// A Parser instance may be reused sequentially across multiple Parse calls,
// but is not safe for concurrent use by multiple goroutines.
type Parser struct {
	lang          LangVariant
	keepComments  bool
	maxErrors     int
	maxDepth      int
	maxInputBytes int64

	// Per-parse state
	filename string
	lex      lexer
	arena    nodeArena
	depth    int
	errs     ErrorList
}

// NewParser constructs a Parser with the provided options.
func NewParser(opts ...ParserOption) *Parser {
	p := &Parser{
		lang:          LangLatest,
		maxDepth:      defaultMaxDepth,
		maxInputBytes: defaultMaxInputBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Parse reads PowerShell source from r and parses it into a *ScriptBlock.
func (p *Parser) Parse(r io.Reader, name string) (*ScriptBlock, error) {
	lr := io.LimitReader(r, p.maxInputBytes+1)
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > p.maxInputBytes {
		return nil, &ParseError{
			Filename: name,
			Pos:      Pos{Offset: 0, Line: 1, Col: 1},
			Message:  fmt.Sprintf("input exceeds maximum allowed size of %d bytes", p.maxInputBytes),
		}
	}
	return p.ParseString(string(data), name)
}

// ParseString parses PowerShell source from src into a *ScriptBlock.
func (p *Parser) ParseString(src, name string) (*ScriptBlock, error) {
	if int64(len(src)) > p.maxInputBytes {
		return nil, &ParseError{
			Filename: name,
			Pos:      Pos{Offset: 0, Line: 1, Col: 1},
			Message:  fmt.Sprintf("input exceeds maximum allowed size of %d bytes", p.maxInputBytes),
		}
	}

	p.filename = name
	p.arena = nodeArena{}
	p.lex.reset(src, p.lang, p.keepComments, &p.arena)
	p.depth = 0
	p.errs = nil
	defer func() {
		// Release arena slab references so each returned AST is independently GC-eligible.
		p.arena = nodeArena{}
		p.lex.arena = nil
		p.lex.src = ""
		p.lex.comments = nil
	}()

	sb := p.parseScriptBlock(0)
	if len(p.errs) > 0 {
		return sb, p.errs.Err()
	}
	return sb, nil
}

func (p *Parser) addError(pos, end Pos, msg string, incomplete, versionRestricted bool) {
	if !end.IsValid() {
		end = pos
	}
	p.errs = append(p.errs, &ParseError{
		Filename:          p.filename,
		Pos:               pos,
		End:               end,
		Message:           msg,
		Incomplete:        incomplete,
		VersionRestricted: versionRestricted,
	})
}

func (p *Parser) shouldAbort() bool {
	if p.maxErrors == 0 {
		return len(p.errs) > 0
	}
	return len(p.errs) >= p.maxErrors
}

func (p *Parser) enterDepth(pos Pos) bool {
	p.depth++
	if p.depth > p.maxDepth {
		p.addError(pos, pos, fmt.Sprintf("maximum nesting depth of %d exceeded", p.maxDepth), false, false)
		return false
	}
	return true
}

func (p *Parser) leaveDepth() {
	if p.depth > 0 {
		p.depth--
	}
}

// parseScriptBlock parses optional using directives, optional param() block,
// optional named blocks (dynamicparam/begin/process/end/clean), or an implicit
// statement list until EOF or stopDelim (')' or '}').
func (p *Parser) parseScriptBlock(stopDelim byte) *ScriptBlock {
	start := p.lex.curPos()
	sb := p.arena.newScriptBlock()
	sb.StartPos = start

	// 1. Optional leading `using` statements (only at script root or before param/body).
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			sb.EndPos = p.lex.curPos()
			return sb
		}
		if p.lex.eof() {
			break
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if stopDelim != 0 && p.lex.peekByte(0) == stopDelim {
			break
		}
		if kw, kwLen, ok := p.peekKeyword(); ok && kw == "using" {
			u := p.parseUsingStmt(kwLen, stopDelim)
			if u != nil {
				sb.Using = append(sb.Using, u)
			}
			continue
		}
		break
	}

	// 2. Optional `[Attrs]* param(...)` block.
	if !p.shouldAbort() && !p.lex.eof() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			sb.EndPos = p.lex.curPos()
			return sb
		}
		if kw, kwLen, ok := p.peekKeyword(); ok && kw == "param" {
			sb.ParamBlock = p.parseParamBlock(nil, kwLen)
		} else if declKw, ok := p.looksLikeAttributedDecl(); ok && declKw == "param" {
			attrs := p.parseLeadingAttributes()
			if !p.shouldAbort() {
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					sb.EndPos = p.lex.curPos()
					return sb
				}
				if kw, kwLen, ok := p.peekKeyword(); ok && kw == "param" {
					sb.ParamBlock = p.parseParamBlock(attrs, kwLen)
				}
			}
		}
	}

	// 3. Optional named blocks (`dynamicparam`, `begin`, `process`, `end`, PS 7.3+ `clean`).
	hasNamedBlocks := false
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			sb.EndPos = p.lex.curPos()
			return sb
		}
		if p.lex.eof() {
			break
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if stopDelim != 0 && p.lex.peekByte(0) == stopDelim {
			break
		}
		kind, kwLen, ok := p.peekNamedBlock()
		if !ok {
			break
		}
		hasNamedBlocks = true
		nb := p.parseNamedBlock(kind, kwLen)
		if nb == nil {
			break
		}
		switch kind {
		case BlockDynamicParam:
			if sb.DynamicParam != nil {
				p.addError(nb.Pos(), nb.End(), "duplicate 'dynamicparam' block", false, false)
			}
			sb.DynamicParam = nb
		case BlockBegin:
			if sb.Begin != nil {
				p.addError(nb.Pos(), nb.End(), "duplicate 'begin' block", false, false)
			}
			sb.Begin = nb
		case BlockProcess:
			if sb.Process != nil {
				p.addError(nb.Pos(), nb.End(), "duplicate 'process' block", false, false)
			}
			sb.Process = nb
		case BlockEnd:
			if sb.EndBlock != nil {
				p.addError(nb.Pos(), nb.End(), "duplicate 'end' block", false, false)
			}
			sb.EndBlock = nb
		case BlockClean:
			if sb.Clean != nil {
				p.addError(nb.Pos(), nb.End(), "duplicate 'clean' block", false, false)
			}
			sb.Clean = nb
		}
	}

	// 4. Implicit statement list (unless named blocks consumed the scriptblock).
	var stmtBuf [8]Stmt
	stmts := stmtBuf[:0]
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			break
		}
		if p.lex.eof() {
			break
		}
		b0 := p.lex.peekByte(0)
		if b0 == ';' {
			p.lex.nextRune()
			continue
		}
		if stopDelim != 0 && b0 == stopDelim {
			break
		}
		if hasNamedBlocks {
			pos := p.lex.curPos()
			p.addError(pos, pos, "unexpected statement outside named block", false, false)
			break
		}
		if stopDelim == 0 && (b0 == ')' || b0 == '}') {
			pos := p.lex.curPos()
			p.lex.nextRune()
			p.addError(pos, p.lex.curPos(), fmt.Sprintf("unexpected closing '%c'", b0), false, false)
			continue
		}

		stmt := p.parseStmt(stopDelim)
		if stmt != nil {
			if tr, ok := stmt.(*TrapStmt); ok {
				sb.Traps = append(sb.Traps, tr)
			} else {
				stmts = append(stmts, stmt)
			}
		}
		if p.shouldAbort() {
			break
		}

		if stmtEndsWithBlock(stmt) {
			continue
		}

		// After a statement, expect statement terminator (newline, ';', comment, stopDelim, or EOF).
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			break
		}
		if p.lex.eof() {
			break
		}
		r, _ := p.lex.peekRune()
		if r == '#' {
			p.lex.scanLineComment()
			continue
		}
		if isNewline(r) || r == ';' {
			p.lex.nextRune()
			continue
		}
		if stopDelim != 0 && byte(r) == stopDelim {
			break
		}
		// Unexpected trailing token on the same line.
		pos := p.lex.curPos()
		p.lex.nextRune()
		p.addError(pos, p.lex.curPos(), fmt.Sprintf("unexpected token %q after statement", string(r)), false, false)
	}

	if len(stmts) > 0 {
		sb.Stmts = p.arena.copyStmts(stmts)
	}
	sb.EndPos = p.lex.curPos()
	if stopDelim == 0 && p.keepComments {
		sb.Comments = p.lex.comments
	}
	return sb
}

func stmtEndsWithBlock(stmt Stmt) bool {
	switch stmt.(type) {
	case *IfStmt, *SwitchStmt, *ForStmt, *ForEachStmt, *WhileStmt, *TryStmt, *TrapStmt, *FunctionDef, *DataStmt, *TypeDef:
		return true
	default:
		return false
	}
}

// parseStmt parses control-flow statements, declarations, assignments, pipelines,
// PS 7+ pipeline chains (&& / ||), and PS 6+ trailing background operator (&).
func (p *Parser) parseStmt(stopDelim byte) Stmt {
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() {
		return nil
	}

	// Labeled loop or switch: `:label foreach|for|while|do|switch`
	if p.lex.peekByte(0) == ':' {
		r1, _ := p.lex.peekRuneAt(1)
		if isVarNameChar(r1) {
			return p.parseLabeledStmt(stopDelim)
		}
	}

	// Attributed `class` or `enum` declaration: `[Attr(...)] class Foo { ... }`
	if declKw, ok := p.looksLikeAttributedDecl(); ok && (declKw == "class" || declKw == "enum") {
		attrs := p.parseLeadingAttributes()
		if p.shouldAbort() {
			return nil
		}
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if kw, kwLen, ok := p.peekKeyword(); ok {
			if kw == "class" {
				if td := p.parseTypeDef(attrs, TypeClass, kwLen); td != nil {
					return td
				}
				return nil
			}
			if kw == "enum" {
				if td := p.parseTypeDef(attrs, TypeEnum, kwLen); td != nil {
					return td
				}
				return nil
			}
		}
	}

	// Statement-introducing keywords (only when followed by a keyword boundary).
	if kw, kwLen, ok := p.peekKeyword(); ok {
		switch kw {
		case "if":
			if s := p.parseIfStmt(kwLen); s != nil {
				return s
			}
			return nil
		case "switch":
			if s := p.parseSwitchStmt("", Pos{}, kwLen); s != nil {
				return s
			}
			return nil
		case "for":
			if s := p.parseForStmt("", Pos{}, kwLen); s != nil {
				return s
			}
			return nil
		case "foreach":
			if p.isForEachStatement(kwLen) {
				if s := p.parseForEachStmt("", Pos{}, kwLen); s != nil {
					return s
				}
				return nil
			}
		case "while":
			if s := p.parseWhileStmt("", Pos{}, kwLen); s != nil {
				return s
			}
			return nil
		case "do":
			if s := p.parseDoStmt("", Pos{}, kwLen); s != nil {
				return s
			}
			return nil
		case "try":
			if s := p.parseTryStmt(kwLen); s != nil {
				return s
			}
			return nil
		case "trap":
			if s := p.parseTrapStmt(kwLen); s != nil {
				return s
			}
			return nil
		case "break":
			return p.parseFlowControlStmt(FlowBreak, kwLen, stopDelim)
		case "continue":
			return p.parseFlowControlStmt(FlowContinue, kwLen, stopDelim)
		case "return":
			return p.parseFlowControlStmt(FlowReturn, kwLen, stopDelim)
		case "throw":
			return p.parseFlowControlStmt(FlowThrow, kwLen, stopDelim)
		case "exit":
			return p.parseFlowControlStmt(FlowExit, kwLen, stopDelim)
		case "function":
			if f := p.parseFunctionDef(FuncFunction, kwLen); f != nil {
				return f
			}
			return nil
		case "filter":
			if f := p.parseFunctionDef(FuncFilter, kwLen); f != nil {
				return f
			}
			return nil
		case "workflow":
			if f := p.parseFunctionDef(FuncWorkflow, kwLen); f != nil {
				return f
			}
			return nil
		case "configuration":
			if f := p.parseFunctionDef(FuncConfiguration, kwLen); f != nil {
				return f
			}
			return nil
		case "data":
			if d := p.parseDataStmt(kwLen); d != nil {
				return d
			}
			return nil
		case "class":
			if td := p.parseTypeDef(nil, TypeClass, kwLen); td != nil {
				return td
			}
			return nil
		case "enum":
			if td := p.parseTypeDef(nil, TypeEnum, kwLen); td != nil {
				return td
			}
			return nil
		}
	}

	pipe := p.parsePipeline(stopDelim)
	if pipe == nil {
		return nil
	}
	if p.shouldAbort() {
		return pipe
	}

	// Assignment statement: single expression pipeline element followed by `=`, `+=`, `-=`, `*=`, `/=`, `%=`, or `??=`.
	if len(pipe.Elements) == 1 {
		if ce, ok := pipe.Elements[0].(*CommandExpr); ok && len(ce.Redirections) == 0 {
			if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return pipe
			}
			if op, opLen, ok := p.peekAssignOp(); ok {
				opPos := p.lex.curPos()
				p.lex.advanceBytes(opLen)
				if op == NullCoalesceAssign && !p.lang.supportsPS7() {
					p.addError(opPos, p.lex.curPos(), fmt.Sprintf("null-coalescing assignment operator '%s' is not supported in %s", op, p.lang), false, true)
					return pipe
				}
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return pipe
				}
				if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
					p.addError(opPos, p.lex.curPos(), fmt.Sprintf("expected expression or statement after '%s'", op), true, false)
					return pipe
				}
				right := p.parseStmt(stopDelim)
				a := p.arena.newAssignStmt()
				*a = AssignmentStmt{
					Left:  ce.Expr,
					Op:    op,
					OpPos: opPos,
					Right: right,
				}
				return a
			}
		}
	}

	var stmt Stmt = pipe

	for !p.shouldAbort() {
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		if p.lex.eof() {
			break
		}
		b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
		if (b0 == '&' && b1 == '&') || (b0 == '|' && b1 == '|') {
			opPos := p.lex.curPos()
			op := AndStmt
			if b0 == '|' {
				op = OrStmt
			}
			p.lex.advanceBytes(2)
			if !p.lang.supportsPS7() {
				p.addError(opPos, p.lex.curPos(), fmt.Sprintf("pipeline chain operator '%s' is not supported in %s", op, p.lang), false, true)
				return stmt
			}
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return stmt
			}
			if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
				p.addError(opPos, p.lex.curPos(), fmt.Sprintf("expected pipeline after '%s'", op), true, false)
				return stmt
			}
			right := p.parsePipeline(stopDelim)
			if right == nil {
				return stmt
			}
			stmt = &PipelineChain{
				Left:  stmt,
				Op:    op,
				OpPos: opPos,
				Right: right,
			}
			continue
		}

		// Trailing background operator '&' (not '&&').
		if b0 == '&' {
			bgPos := p.lex.curPos()
			p.lex.nextRune()
			if !p.lang.supportsPS6() {
				p.addError(bgPos, p.lex.curPos(), fmt.Sprintf("background operator '&' is not supported in %s", p.lang), false, true)
				return stmt
			}
			switch s := stmt.(type) {
			case *Pipeline:
				s.Background = true
				s.BackgroundPos = bgPos
			case *PipelineChain:
				s.Background = true
				s.BackgroundPos = bgPos
			}
			break
		}
		break
	}

	return stmt
}

// parsePipeline parses one or more PipelineElements separated by '|'.
func (p *Parser) parsePipeline(stopDelim byte) *Pipeline {
	elem := p.parsePipelineElement(false, stopDelim)
	if elem == nil {
		return nil
	}
	pipe := p.arena.newPipeline()
	var elemBuf [4]PipelineElement
	elems := append(elemBuf[:0], elem)

	for !p.shouldAbort() {
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			break
		}
		if p.lex.eof() {
			break
		}
		// Single '|' (not '||').
		if p.lex.peekByte(0) == '|' && p.lex.peekByte(1) != '|' {
			pipePos := p.lex.curPos()
			p.lex.nextRune()
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				break
			}
			if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
				p.addError(pipePos, p.lex.curPos(), "expected command after '|'", true, false)
				break
			}
			nextElem := p.parsePipelineElement(true, stopDelim)
			if nextElem == nil {
				break
			}
			elems = append(elems, nextElem)
			continue
		}
		break
	}

	pipe.Elements = p.arena.copyPipeElems(elems)
	return pipe
}

// parsePipelineElement classifies Command Mode vs. Expression Mode at element start.
func (p *Parser) parsePipelineElement(afterPipe bool, stopDelim byte) PipelineElement {
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() {
		return nil
	}

	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	// Explicit invocation operators: '&' (call) or '.' (dot-source when followed by space/command).
	if b0 == '&' && b1 != '&' {
		invPos := p.lex.curPos()
		p.lex.nextRune()
		if cmd := p.parseCommand(InvokeCall, invPos, stopDelim); cmd != nil {
			return cmd
		}
		return nil
	}
	if b0 == '.' && p.isDotSourceOperator() {
		invPos := p.lex.curPos()
		p.lex.nextRune()
		if cmd := p.parseCommand(InvokeDot, invPos, stopDelim); cmd != nil {
			return cmd
		}
		return nil
	}

	// Expression-mode starters at the beginning of a pipeline element.
	if p.startsExpression(r0, b0, b1) {
		if afterPipe {
			pos := p.lex.curPos()
			p.addError(pos, pos, "expressions are only allowed as the first element of a pipeline", false, false)
			return nil
		}
		if ce := p.parseCommandExpr(stopDelim); ce != nil {
			return ce
		}
		return nil
	}

	if cmd := p.parseCommand(InvokeNone, Pos{}, stopDelim); cmd != nil {
		return cmd
	}
	return nil
}

// isDotSourceOperator reports whether '.' at l.pos is the dot-source invocation operator
// (e.g. `. ./script.ps1`, `. $script`, `. "foo.ps1"`) rather than a relative path (`.\script.ps1`, `./script.ps1`).
func (l *Parser) isDotSourceOperator() bool {
	r1, _ := l.lex.peekRuneAt(1)
	if r1 == 0 {
		return false
	}
	if isHorizontalSpace(r1) || r1 == '<' || r1 == '`' {
		return true
	}
	// `. "foo"` or `.$cmd` or `.$(...)` or `.{...}`
	if isSingleQuote(r1) || isDoubleQuote(r1) || r1 == '$' || r1 == '(' || r1 == '{' {
		return true
	}
	return false
}

func (p *Parser) startsExpression(r0 rune, b0, b1 byte) bool {
	if isSingleQuote(r0) || isDoubleQuote(r0) {
		return true
	}
	// Check for valid PowerShell numeric literal at l.pos (including `.01`, not digit-prefixed commands like `7z.exe` or `2?3:4`).
	if isASCIIDigit(b0) || (b0 == '.' && isASCIIDigit(b1)) {
		return p.lex.startsNumberLiteral()
	}
	switch b0 {
	case '$', '(', '{', '[', '!', ',':
		return true
	case '+':
		if b1 == '+' {
			return true
		}
		return p.signedStartsExpression(1)
	case '@':
		if b1 == '(' || b1 == '{' {
			return true
		}
		r1, _ := p.lex.peekRuneAt(1)
		if isSingleQuote(r1) || isDoubleQuote(r1) {
			return true
		}
	}
	if isDash(r0) {
		if op, opLen, ok := p.peekPrefixUnaryOp(); ok {
			if op == UnaryMinus {
				return p.signedStartsExpression(opLen)
			}
			return true
		}
	}
	return false
}

// signedStartsExpression reports whether a leading '+' or '-' at statement start
// is followed by a valid expression or number (not a bareword like `+10n` or `-0b10` in PS 5.1).
func (p *Parser) signedStartsExpression(signLen int) bool {
	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	defer func() {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
	}()
	p.lex.advanceBytes(signLen)
	if p.lex.eof() {
		return false
	}
	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if isHorizontalSpace(r0) {
		return true
	}
	if isASCIIDigit(b0) || (b0 == '.' && isASCIIDigit(b1)) {
		return p.lex.startsNumberLiteral()
	}
	return p.startsExpression(r0, b0, b1)
}

// parseCommandExpr parses an expression-mode pipeline element with optional comma array literal
// and optional trailing redirections (e.g., `"hello" > out.txt`).
func (p *Parser) parseCommandExpr(stopDelim byte) *CommandExpr {
	expr := p.parseExpr(stopDelim)
	if expr == nil {
		return nil
	}
	ce := p.arena.newCommandExpr()
	ce.Expr = expr

	for !p.shouldAbort() {
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return ce
		}
		if p.lex.eof() || !p.lex.isRedirectionStart() {
			break
		}
		redir := p.parseRedirection(stopDelim)
		if redir == nil {
			return ce
		}
		ce.Redirections = append(ce.Redirections, redir)
	}

	return ce
}

// parseCommand parses a PowerShell command invocation, its elements, and any mid-command
// or trailing redirections.
func (p *Parser) parseCommand(invOp InvocationOp, invPos Pos, stopDelim byte) *Command {
	cmd := p.arena.newCommand()
	cmd.InvocationOp = invOp
	cmd.InvocationPos = invPos

	// Skip whitespace after '&' or '.'.
	if invOp != InvokeNone {
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return cmd
		}
		if p.lex.eof() || p.isCommandEnd(stopDelim) {
			p.addError(invPos, p.lex.curPos(), fmt.Sprintf("missing expression after '%s'", invOp), true, false)
			return cmd
		}
	}

	// Element 0: command name.
	// When invOp == InvokeNone, '>' is allowed as part of a bareword command name (matches native PS).
	firstElem := p.parseCommandElement(invOp != InvokeNone, true, false, stopDelim)
	if firstElem == nil {
		return cmd
	}
	var elemBuf [8]CommandElement
	elems := append(elemBuf[:0], firstElem)

	endOfParams := false

	for !p.shouldAbort() {
		skipped, errPos, errMsg := p.lex.skipHorizontalSpace()
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			break
		}
		if p.lex.eof() || p.isCommandEnd(stopDelim) {
			break
		}

		// Redirections can appear anywhere after element 0 (mid-command or trailing).
		if p.lex.isRedirectionStart() {
			redir := p.parseRedirection(stopDelim)
			if redir == nil {
				break
			}
			cmd.Redirections = append(cmd.Redirections, redir)
			continue
		}

		// Named parameter, '--', or '--%' (only when preceded by whitespace and before '--').
		if !endOfParams && skipped {
			if param, isEnd, isStop, ok := p.lex.tryScanParameter(); ok {
				if isStop {
					rawStart := int(p.lex.pos) - 3 // "--%"
					stopStart := Pos{
						Offset: uint32(rawStart),
						Line:   p.lex.line,
						Col:    p.lex.col - 3,
					}
					stopArg := p.lex.scanStopParsingTail(stopStart, rawStart)
					elems = append(elems, stopArg)
					// Stop-parsing consumes until '|' or newline/EOF.
					break
				}
				if isEnd {
					endOfParams = true
					elems = append(elems, param)
					continue
				}
				if param.HasColon && !p.lex.eof() && !p.isCommandEnd(stopDelim) {
					r, _ := p.lex.peekRune()
					if !isHorizontalSpace(r) {
						arg := p.parseCommandArgWithCommas(endOfParams, stopDelim)
						if arg == nil {
							elems = append(elems, param)
							break
						}
						param.Arg = arg
					}
				}
				elems = append(elems, param)
				continue
			}
		}

		// Regular command argument (possibly compound and/or comma-separated ArrayLiteral).
		arg := p.parseCommandArgWithCommas(endOfParams, stopDelim)
		if arg == nil {
			break
		}
		elems = append(elems, arg)
	}

	cmd.Elements = p.arena.copyCmdElems(elems)
	return cmd
}

func (p *Parser) isCommandEnd(stopDelim byte) bool {
	if p.lex.eof() {
		return true
	}
	r, _ := p.lex.peekRune()
	if isNewline(r) {
		return true
	}
	switch r {
	case ';', '|', '&', '#':
		return true
	case ')', '}':
		if stopDelim != 0 && byte(r) == stopDelim {
			return true
		}
		// Unmatched ')' or '}' terminates the command so outer scriptblock reports it.
		return true
	}
	return false
}

// parseCommandArgWithCommas parses a command argument and, if followed by ','
// (with or without horizontal space before/after ','), builds an *ArrayLiteral
// (handling `a,b`, `a, b`, `a , b`, and `@{...} ,Version`).
func (p *Parser) parseCommandArgWithCommas(endOfParams bool, stopDelim byte) CommandElement {
	first := p.parseCommandElement(true, false, endOfParams, stopDelim)
	if first == nil {
		return nil
	}

	// Peek past horizontal whitespace to see if ',' continues an array argument.
	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return first
	}
	if p.lex.peekByte(0) != ',' {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		return first
	}

	firstExpr, ok := first.(Expr)
	if !ok {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		return first
	}
	elems := []Expr{firstExpr}

	for !p.shouldAbort() && p.lex.peekByte(0) == ',' {
		commaPos := p.lex.curPos()
		p.lex.nextRune() // consume ','
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return &ArrayLiteral{Elements: elems}
		}
		if p.lex.eof() || p.isCommandEnd(stopDelim) {
			p.addError(commaPos, p.lex.curPos(), "expected expression after ','", true, false)
			return &ArrayLiteral{Elements: elems}
		}
		next := p.parseCommandElement(true, false, endOfParams, stopDelim)
		if next == nil {
			return &ArrayLiteral{Elements: elems}
		}
		nextExpr, ok := next.(Expr)
		if !ok {
			p.addError(next.Pos(), next.End(), "invalid element in comma-separated list", false, false)
			return &ArrayLiteral{Elements: elems}
		}
		elems = append(elems, nextExpr)

		// Peek past horizontal space for another ','.
		savePos, saveLine, saveCol = p.lex.pos, p.lex.line, p.lex.col
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return &ArrayLiteral{Elements: elems}
		}
		if p.lex.peekByte(0) != ',' {
			p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
			break
		}
	}

	return &ArrayLiteral{Elements: elems}
}

// parseCommandElement parses one command element, merging adjacent unspaced fragments
// into a *CompoundWord (e.g. foo"bar"$x or foo$(whoami)bar).
func (p *Parser) parseCommandElement(allowExprFirst bool, isCmdName bool, endOfParams bool, stopDelim byte) CommandElement {
	part := p.parseCommandFragment(allowExprFirst, isCmdName, stopDelim)
	if part == nil {
		return nil
	}

	// Expression-headed command elements ($var.Prop, $obj.Invoke(), ($x).Prop, @{...}.Keys)
	// consume immediate postfix chains before deciding whether to compound.
	switch v := part.(type) {
	case *ScriptBlockExpr, *ParenExpr, *ArrayExpr, *HashtableExpr:
		return p.parsePostfixExpr(v.(Expr))
	case *VariableExpr:
		if v.Splat {
			return v
		}
		if p.hasImmediatePostfix() {
			return p.parsePostfixExpr(v)
		}
	}

	// Check if another fragment follows immediately with NO whitespace.
	var parts []CommandElement
	for !p.shouldAbort() && !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isCommandDelimiter(r, !isCmdName) && !isSingleQuote(r) && !isDoubleQuote(r) {
			break
		}
		if r == '`' && p.lex.isLineContinuationAt(p.lex.pos) {
			break
		}
		// Inline block comment '<#' acts as whitespace separator.
		if r == '<' && p.lex.peekByte(1) == '#' {
			break
		}
		next := p.parseCommandFragment(true, isCmdName, stopDelim)
		if next == nil {
			break
		}
		if parts == nil {
			parts = []CommandElement{part}
		}
		parts = append(parts, next)
	}

	if parts != nil {
		return &CompoundWord{Parts: parts}
	}
	return part
}

func (p *Parser) parseCommandFragment(allowExpr bool, isCmdName bool, stopDelim byte) CommandElement {
	if p.lex.eof() {
		return nil
	}
	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	// Single-quoted string
	if isSingleQuote(r0) {
		lit, errPos, errMsg := p.lex.scanSingleString()
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		return lit
	}

	// Double-quoted expandable string
	if isDoubleQuote(r0) {
		if s := p.parseDoubleString(); s != nil {
			return s
		}
		return nil
	}

	// Here-strings, @( ... ), or @splat
	if b0 == '@' {
		r1, _ := p.lex.peekRuneAt(1)
		if isSingleQuote(r1) {
			lit, errPos, errMsg := p.lex.scanHereSingleString()
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			return lit
		}
		if isDoubleQuote(r1) {
			if s := p.parseHereDoubleString(); s != nil {
				return s
			}
			return nil
		}
		if b1 == '(' {
			if arr := p.parseArrayExpr(); arr != nil {
				return arr
			}
			return nil
		}
		if b1 == '{' {
			if h := p.parseHashtableExpr(); h != nil {
				return h
			}
			return nil
		}
		if !isCmdName && p.lex.canStartSplatVariable() {
			v, errPos, errMsg := p.lex.scanVariable(true)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, false, false)
				return nil
			}
			return v
		}
	}

	// $(...) subexpression or $var variable
	if b0 == '$' {
		if b1 == '(' {
			if sub := p.parseSubExpr(); sub != nil {
				return sub
			}
			return nil
		}
		if p.lex.canStartVariable() {
			v, errPos, errMsg := p.lex.scanVariable(false)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			return v
		}
	}

	if allowExpr {
		if b0 == '(' {
			if pe := p.parseParenExpr(); pe != nil {
				return pe
			}
			return nil
		}
		if b0 == '{' {
			if sb := p.parseScriptBlockExpr(); sb != nil {
				return sb
			}
			return nil
		}
	}

	bw, errPos, errMsg := p.lex.scanBareWord(!isCmdName)
	if errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, false, false)
		return nil
	}
	return bw
}

func (p *Parser) parseRedirection(stopDelim byte) *Redirection {
	start, end, stream, appendMode, mergeTarget, errMsg := p.lex.scanRedirOperator()
	if errMsg != "" {
		p.addError(start, end, errMsg, false, false)
		return nil
	}
	r := &Redirection{
		StartPos:    start,
		EndPos:      end,
		Stream:      stream,
		Append:      appendMode,
		MergeTarget: mergeTarget,
	}
	if mergeTarget != RedirNone {
		return r
	}

	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.isCommandEnd(stopDelim) || p.lex.isRedirectionStart() {
		p.addError(start, p.lex.curPos(), "missing file specification after redirection operator", true, false)
		return nil
	}
	target := p.parseCommandElement(true, false, true, stopDelim)
	if target == nil {
		return nil
	}
	r.Target = target
	return r
}

// parsePrimaryExpr parses primary expression atoms; full operator precedence is handled in expr.go.
func (p *Parser) parsePrimaryExpr(stopDelim byte) Expr {
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() {
		return nil
	}

	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	if isSingleQuote(r0) {
		lit, errPos, errMsg := p.lex.scanSingleString()
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		return lit
	}
	if isDoubleQuote(r0) {
		if s := p.parseDoubleString(); s != nil {
			return s
		}
		return nil
	}
	if isASCIIDigit(b0) || (b0 == '.' && isASCIIDigit(b1)) {
		lit, ok := p.lex.scanNumberChecked(true)
		if !ok {
			p.addError(lit.StartPos, lit.EndPos, fmt.Sprintf("invalid numeric constant %q", lit.Raw), false, false)
			return nil
		}
		return lit
	}
	switch b0 {
	case '$':
		if b1 == '(' {
			if sub := p.parseSubExpr(); sub != nil {
				return sub
			}
			return nil
		}
		if p.lex.canStartVariable() {
			v, errPos, errMsg := p.lex.scanVariable(false)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			return v
		}
		pos := p.lex.curPos()
		p.lex.nextRune()
		p.addError(pos, p.lex.curPos(), "unexpected '$' in expression", false, false)
		return nil
	case '@':
		r1, _ := p.lex.peekRuneAt(1)
		if isSingleQuote(r1) {
			lit, errPos, errMsg := p.lex.scanHereSingleString()
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			return lit
		}
		if isDoubleQuote(r1) {
			if s := p.parseHereDoubleString(); s != nil {
				return s
			}
			return nil
		}
		if b1 == '(' {
			if arr := p.parseArrayExpr(); arr != nil {
				return arr
			}
			return nil
		}
		if b1 == '{' {
			if h := p.parseHashtableExpr(); h != nil {
				return h
			}
			return nil
		}
	case '(':
		if pe := p.parseParenExpr(); pe != nil {
			return pe
		}
		return nil
	case '{':
		if sb := p.parseScriptBlockExpr(); sb != nil {
			return sb
		}
		return nil
	}

	pos := p.lex.curPos()
	p.addError(pos, pos, fmt.Sprintf("unexpected token %q in expression", string(r0)), false, false)
	return nil
}

// parseParenExpr parses a parenthesized pipeline: `(...)`.
// In PowerShell, `(...)` holds a single pipeline/chain, not semicolon-separated statements.
func (p *Parser) parseParenExpr() *ParenExpr {
	lparen := p.lex.curPos()
	if !p.enterDepth(lparen) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '('
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() {
		p.addError(lparen, p.lex.curPos(), "unterminated '('", true, false)
		return nil
	}
	if p.lex.peekByte(0) == ')' {
		rparen := p.lex.curPos()
		p.lex.nextRune()
		p.addError(lparen, rparen, "missing expression inside '()'", false, false)
		return nil
	}

	stmt := p.parseStmt(')')
	if p.shouldAbort() {
		return nil
	}
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != ')' {
		p.addError(lparen, p.lex.curPos(), "missing closing ')'", true, false)
		return nil
	}
	rparen := p.lex.curPos()
	p.lex.nextRune() // consume ')'
	return &ParenExpr{
		LParen:   lparen,
		Pipeline: stmt,
		RParen:   rparen,
	}
}

// parseSubExpr parses `$( ... )`, which accepts a full statement list.
func (p *Parser) parseSubExpr() *SubExpr {
	start := p.lex.curPos()
	if !p.enterDepth(start) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.advanceBytes(2) // consume '$('
	sb := p.parseScriptBlock(')')
	if p.shouldAbort() {
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != ')' {
		p.addError(start, p.lex.curPos(), "unterminated subexpression '$('", true, false)
		return nil
	}
	p.lex.nextRune() // consume ')'
	return &SubExpr{
		StartPos: start,
		EndPos:   p.lex.curPos(),
		Stmts:    sb.Stmts,
	}
}

// parseArrayExpr parses `@( ... )`, which accepts a full statement list.
func (p *Parser) parseArrayExpr() *ArrayExpr {
	start := p.lex.curPos()
	if !p.enterDepth(start) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.advanceBytes(2) // consume '@('
	sb := p.parseScriptBlock(')')
	if p.shouldAbort() {
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != ')' {
		p.addError(start, p.lex.curPos(), "unterminated array subexpression '@('", true, false)
		return nil
	}
	p.lex.nextRune() // consume ')'
	return &ArrayExpr{
		StartPos: start,
		EndPos:   p.lex.curPos(),
		Stmts:    sb.Stmts,
	}
}

// parseScriptBlockExpr parses `{ ... }`.
func (p *Parser) parseScriptBlockExpr() *ScriptBlockExpr {
	lbrace := p.lex.curPos()
	if !p.enterDepth(lbrace) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '{'
	sb := p.parseScriptBlock('}')
	if p.shouldAbort() {
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != '}' {
		p.addError(lbrace, p.lex.curPos(), "unterminated scriptblock '{'", true, false)
		return nil
	}
	rbrace := p.lex.curPos()
	p.lex.nextRune() // consume '}'
	return &ScriptBlockExpr{
		LBrace: lbrace,
		Block:  sb,
		RBrace: rbrace,
	}
}

// parseDoubleString parses a double-quoted expandable string ("..."),
// including smart quotes, doubled-quote escapes, backtick escapes, $var, and nested $(...).
func (p *Parser) parseDoubleString() *ExpandableString {
	start := p.lex.curPos()
	startIdx := p.lex.pos
	p.lex.nextRune() // consume opening double quote
	contentStart := p.lex.pos
	contentStartPos := p.lex.curPos()

	// Fast path for static ASCII double-quoted strings with no escapes, variables, or CR/LF.
	src := p.lex.src
	n := len(src)
	pos := p.lex.pos
	for pos < n {
		b := src[pos]
		if b == '"' {
			if pos+1 < n && (src[pos+1] == '"' || src[pos+1] >= 0x80) {
				break
			}
			p.lex.col += uint32(pos - p.lex.pos)
			p.lex.pos = pos
			endContentPos := p.lex.curPos()
			p.lex.pos++
			p.lex.col++
			es := p.arena.newExpString()
			*es = ExpandableString{
				StartPos: start,
				EndPos:   p.lex.curPos(),
				Raw:      src[startIdx:p.lex.pos],
				Kind:     StringDouble,
			}
			if pos > contentStart {
				lit := p.arena.newStringLit()
				*lit = StringLit{
					StartPos: contentStartPos,
					EndPos:   endContentPos,
					Raw:      src[contentStart:pos],
					Value:    src[contentStart:pos],
					Kind:     StringDouble,
				}
				var one [1]Node
				one[0] = lit
				es.Parts = p.arena.copyNodes(one[:])
			}
			return es
		}
		if b == '`' || b == '$' || b == '\r' || b == '\n' || b >= 0x80 {
			break
		}
		pos++
	}

	var partBuf [4]Node
	parts := partBuf[:0]
	var litRaw strings.Builder
	segStartIdx := contentStart
	litStart := contentStartPos
	if pos > p.lex.pos {
		p.lex.col += uint32(pos - p.lex.pos)
		p.lex.pos = pos
	}

	flushLit := func() {
		if litRaw.Len() == 0 {
			if p.lex.pos <= segStartIdx {
				return
			}
			raw := src[segStartIdx:p.lex.pos]
			lit := p.arena.newStringLit()
			*lit = StringLit{
				StartPos: litStart,
				EndPos:   p.lex.curPos(),
				Raw:      raw,
				Value:    raw,
				Kind:     StringDouble,
			}
			parts = append(parts, lit)
			segStartIdx = p.lex.pos
			return
		}
		raw := litRaw.String()
		unesc, errMsg := unescapePowerShellString(raw, p.lang, true)
		if errMsg != "" {
			p.addError(litStart, p.lex.curPos(), errMsg, false, false)
			litRaw.Reset()
			segStartIdx = p.lex.pos
			return
		}
		lit := p.arena.newStringLit()
		*lit = StringLit{
			StartPos: litStart,
			EndPos:   p.lex.curPos(),
			Raw:      raw,
			Value:    unesc,
			Kind:     StringDouble,
		}
		parts = append(parts, lit)
		litRaw.Reset()
		segStartIdx = p.lex.pos
	}

	ensureBuilder := func() {
		if litRaw.Len() == 0 && p.lex.pos > segStartIdx {
			litRaw.WriteString(src[segStartIdx:p.lex.pos])
		}
	}

	for p.lex.pos < n && !p.shouldAbort() {
		// Fast ASCII literal run between interpolations/escapes.
		runPos := p.lex.pos
		for runPos < n {
			b := src[runPos]
			if b == '"' || b == '`' || b == '$' || b == '\r' || b == '\n' || b >= 0x80 {
				break
			}
			runPos++
		}
		if runPos > p.lex.pos {
			if litRaw.Len() > 0 {
				litRaw.WriteString(src[p.lex.pos:runPos])
			} else if segStartIdx == p.lex.pos {
				litStart = p.lex.curPos()
			}
			p.lex.col += uint32(runPos - p.lex.pos)
			p.lex.pos = runPos
			if p.lex.pos >= n {
				break
			}
		}

		r, _ := p.lex.peekRune()
		if isDoubleQuote(r) {
			quoteStart := p.lex.pos
			p.lex.nextRune()
			next, _ := p.lex.peekRune()
			if isDoubleQuote(next) {
				if litRaw.Len() == 0 {
					if quoteStart > segStartIdx {
						litRaw.WriteString(src[segStartIdx:quoteStart])
					} else {
						litStart = p.lex.curPos()
					}
				}
				p.lex.nextRune()
				litRaw.WriteRune(r)
				segStartIdx = p.lex.pos
				continue
			}
			// Temporarily back up end offset to quoteStart for zero-alloc slice flush.
			if litRaw.Len() == 0 && quoteStart > segStartIdx {
				raw := src[segStartIdx:quoteStart]
				lit := p.arena.newStringLit()
				*lit = StringLit{
					StartPos: litStart,
					EndPos:   Pos{Offset: uint32(quoteStart), Line: p.lex.line, Col: p.lex.col - 1},
					Raw:      raw,
					Value:    raw,
					Kind:     StringDouble,
				}
				parts = append(parts, lit)
			} else {
				flushLit()
			}
			es := p.arena.newExpString()
			*es = ExpandableString{
				StartPos: start,
				EndPos:   p.lex.curPos(),
				Raw:      src[startIdx:p.lex.pos],
				Kind:     StringDouble,
				Parts:    p.arena.copyNodes(parts),
			}
			return es
		}

		if r == '`' {
			ensureBuilder()
			if litRaw.Len() == 0 {
				litStart = p.lex.curPos()
			}
			p.lex.nextRune()
			litRaw.WriteByte('`')
			if !p.lex.eof() {
				esc := p.lex.nextRune()
				litRaw.WriteRune(esc)
			}
			segStartIdx = p.lex.pos
			continue
		}

		if r == '$' {
			if p.lex.peekByte(1) == '(' {
				flushLit()
				sub := p.parseSubExpr()
				if sub == nil {
					return nil
				}
				parts = append(parts, sub)
				segStartIdx = p.lex.pos
				litStart = p.lex.curPos()
				continue
			}
			if p.lex.canStartVariable() {
				flushLit()
				v, errPos, errMsg := p.lex.scanVariable(false)
				if errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return nil
				}
				parts = append(parts, v)
				segStartIdx = p.lex.pos
				litStart = p.lex.curPos()
				continue
			}
		}

		ensureBuilder()
		if litRaw.Len() == 0 {
			litStart = p.lex.curPos()
		}
		ch := p.lex.nextRune()
		litRaw.WriteRune(ch)
		segStartIdx = p.lex.pos
	}

	if !p.shouldAbort() {
		p.addError(start, p.lex.curPos(), "unterminated double-quoted string", true, false)
	}
	return nil
}

// parseHereDoubleString parses a double-quoted expandable here-string (@"\n...\n"@).
func (p *Parser) parseHereDoubleString() *ExpandableString {
	start := p.lex.curPos()
	startIdx := p.lex.pos
	p.lex.nextRune() // '@'
	p.lex.nextRune() // opening double quote

	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isHorizontalSpace(r) {
			p.lex.nextRune()
			continue
		}
		break
	}
	if p.lex.eof() {
		p.addError(start, p.lex.curPos(), "unterminated double-quoted here-string", true, false)
		return nil
	}
	r, _ := p.lex.peekRune()
	if !isNewline(r) {
		p.addError(p.lex.curPos(), p.lex.curPos(), "unexpected characters after here-string opening delimiter", false, false)
		return nil
	}
	p.lex.nextRune() // consume newline after opening delimiter

	var parts []Node
	var litRaw strings.Builder
	litStart := p.lex.curPos()

	flushLit := func(trimTrailingNewline bool) {
		raw := litRaw.String()
		if trimTrailingNewline && strings.HasSuffix(raw, "\n") {
			raw = raw[:len(raw)-1]
		}
		if raw == "" {
			litRaw.Reset()
			return
		}
		unesc, errMsg := unescapePowerShellString(raw, p.lang, true)
		if errMsg != "" {
			p.addError(litStart, p.lex.curPos(), errMsg, false, false)
			litRaw.Reset()
			return
		}
		parts = append(parts, &StringLit{
			StartPos: litStart,
			EndPos:   p.lex.curPos(),
			Raw:      raw,
			Value:    unesc,
			Kind:     StringHereDouble,
		})
		litRaw.Reset()
	}

	for !p.lex.eof() && !p.shouldAbort() {
		if p.lex.col == 1 {
			r0, w0 := p.lex.peekRune()
			if isDoubleQuote(r0) && p.lex.peekByte(w0) == '@' {
				flushLit(true)
				p.lex.nextRune() // closing quote
				p.lex.nextRune() // '@'
				return &ExpandableString{
					StartPos: start,
					EndPos:   p.lex.curPos(),
					Raw:      p.lex.src[startIdx:p.lex.pos],
					Kind:     StringHereDouble,
					Parts:    parts,
				}
			}
		}

		r, _ := p.lex.peekRune()
		if r == '`' {
			if litRaw.Len() == 0 {
				litStart = p.lex.curPos()
			}
			p.lex.nextRune()
			litRaw.WriteByte('`')
			if !p.lex.eof() {
				litRaw.WriteRune(p.lex.nextRune())
			}
			continue
		}

		if r == '$' {
			if p.lex.peekByte(1) == '(' {
				flushLit(false)
				sub := p.parseSubExpr()
				if sub == nil {
					return nil
				}
				parts = append(parts, sub)
				litStart = p.lex.curPos()
				continue
			}
			if p.lex.canStartVariable() {
				flushLit(false)
				v, errPos, errMsg := p.lex.scanVariable(false)
				if errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return nil
				}
				parts = append(parts, v)
				litStart = p.lex.curPos()
				continue
			}
		}

		if litRaw.Len() == 0 {
			litStart = p.lex.curPos()
		}
		litRaw.WriteRune(p.lex.nextRune())
	}

	if !p.shouldAbort() {
		p.addError(start, p.lex.curPos(), "unterminated double-quoted here-string", true, false)
	}
	return nil
}

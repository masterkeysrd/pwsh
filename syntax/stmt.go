package syntax

import (
	"fmt"
	"strings"
)

// peekKeyword checks if l.pos starts with an ASCII keyword followed by a word boundary
// (never followed by '-', letters, digits, '_', '.', '/', or '\', so hyphenated command
// names like `return-value` or `if-test` are not misclassified as keywords).
func (p *Parser) peekKeyword() (lower string, length int, ok bool) {
	if p.lex.eof() {
		return "", 0, false
	}
	b0 := p.lex.peekByte(0)
	if !isASCIIAlpha(rune(b0)) {
		return "", 0, false
	}
	end := 1
	for p.lex.pos+end < len(p.lex.src) {
		b := p.lex.src[p.lex.pos+end]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			end++
			continue
		}
		break
	}
	if p.lex.pos+end < len(p.lex.src) {
		nextR, _ := p.lex.peekRuneAt(end)
		if !isKeywordBoundary(nextR) {
			return "", 0, false
		}
	}
	return strings.ToLower(p.lex.src[p.lex.pos : p.lex.pos+end]), end, true
}

func isKeywordBoundary(r rune) bool {
	if r == 0 || isHorizontalSpace(r) || isNewline(r) {
		return true
	}
	switch r {
	case '(', ')', '{', '}', ';', '#', '<':
		return true
	}
	return false
}

// peekAssignOp checks if l.pos starts with an assignment operator (=, +=, -=, *=, /=, %=, ??=).
func (p *Parser) peekAssignOp() (AssignOperator, int, bool) {
	if p.lex.eof() {
		return 0, 0, false
	}
	b0, b1, b2 := p.lex.peekByte(0), p.lex.peekByte(1), p.lex.peekByte(2)
	switch b0 {
	case '=':
		return Assign, 1, true
	case '+':
		if b1 == '=' {
			return AddAssign, 2, true
		}
	case '-':
		if b1 == '=' {
			return SubAssign, 2, true
		}
	case '*':
		if b1 == '=' {
			return MulAssign, 2, true
		}
	case '/':
		if b1 == '=' {
			return QuoAssign, 2, true
		}
	case '%':
		if b1 == '=' {
			return RemAssign, 2, true
		}
	case '?':
		if b1 == '?' && b2 == '=' {
			return NullCoalesceAssign, 3, true
		}
	}
	return 0, 0, false
}

// parseStmtBlock parses a braced statement block `{ ... }`.
func (p *Parser) parseStmtBlock() *StmtBlock {
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != '{' {
		pos := p.lex.curPos()
		p.addError(pos, pos, "expected '{' to start statement block", true, false)
		return nil
	}
	lbrace := p.lex.curPos()
	if !p.enterDepth(lbrace) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '{'
	block := p.arena.newStmtBlock()
	block.LBrace = lbrace
	var stmtBuf [8]Stmt
	stmts := stmtBuf[:0]
	defer func() {
		if len(stmts) > 0 {
			block.Stmts = p.arena.copyStmts(stmts)
		}
	}()

	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return block
		}
		if p.lex.eof() {
			p.addError(lbrace, p.lex.curPos(), "unterminated statement block '{'", true, false)
			return block
		}
		b0 := p.lex.peekByte(0)
		if b0 == ';' {
			p.lex.nextRune()
			continue
		}
		if b0 == '}' {
			block.RBrace = p.lex.curPos()
			p.lex.nextRune()
			return block
		}

		stmt := p.parseStmt('}')
		if stmt != nil {
			if tr, ok := stmt.(*TrapStmt); ok {
				block.Traps = append(block.Traps, tr)
			} else {
				stmts = append(stmts, stmt)
			}
		}
		if p.shouldAbort() {
			return block
		}
		if stmtEndsWithBlock(stmt) {
			continue
		}

		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return block
		}
		if p.lex.eof() {
			p.addError(lbrace, p.lex.curPos(), "unterminated statement block '{'", true, false)
			return block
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
		if r == '}' {
			continue
		}
		pos := p.lex.curPos()
		p.lex.nextRune()
		p.addError(pos, p.lex.curPos(), fmt.Sprintf("unexpected token %q after statement", string(r)), false, false)
	}

	return block
}

// parseConditionParen parses `( <stmt> )` used by `if`, `elseif`, `while`, `until`, `switch`.
func (p *Parser) parseConditionParen(ctx string) Stmt {
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != '(' {
		pos := p.lex.curPos()
		p.addError(pos, pos, fmt.Sprintf("expected '(' after '%s'", ctx), true, false)
		return nil
	}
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
	if p.lex.eof() || p.lex.peekByte(0) == ')' {
		p.addError(lparen, p.lex.curPos(), fmt.Sprintf("missing condition inside '%s (...)'", ctx), false, false)
		return nil
	}
	cond := p.parseStmt(')')
	if p.shouldAbort() {
		return cond
	}
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return cond
	}
	if p.lex.eof() || p.lex.peekByte(0) != ')' {
		p.addError(lparen, p.lex.curPos(), fmt.Sprintf("missing closing ')' in '%s' condition", ctx), true, false)
		return cond
	}
	p.lex.nextRune() // consume ')'
	return cond
}

// parseLabeledStmt parses `:label <loop|switch>`.
func (p *Parser) parseLabeledStmt(stopDelim byte) Stmt {
	labelPos := p.lex.curPos()
	p.lex.nextRune() // consume ':'
	nameStart := p.lex.pos
	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isVarNameChar(r) {
			p.lex.nextRune()
			continue
		}
		break
	}
	label := p.lex.src[nameStart:p.lex.pos]
	if label == "" {
		p.addError(labelPos, p.lex.curPos(), "expected label name after ':'", false, false)
		return nil
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	kw, kwLen, ok := p.peekKeyword()
	if !ok {
		p.addError(labelPos, p.lex.curPos(), fmt.Sprintf("expected loop or switch statement after label ':%s'", label), false, false)
		return nil
	}
	switch kw {
	case "for":
		return p.parseForStmt(label, labelPos, kwLen)
	case "foreach":
		return p.parseForEachStmt(label, labelPos, kwLen)
	case "while":
		return p.parseWhileStmt(label, labelPos, kwLen)
	case "do":
		return p.parseDoStmt(label, labelPos, kwLen)
	case "switch":
		return p.parseSwitchStmt(label, labelPos, kwLen)
	default:
		p.addError(labelPos, p.lex.curPos(), fmt.Sprintf("label ':%s' can only precede a loop or switch statement", label), false, false)
		return nil
	}
}

func (p *Parser) parseIfStmt(kwLen int) *IfStmt {
	ifPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "if"
	cond := p.parseConditionParen("if")
	if p.shouldAbort() {
		return nil
	}
	body := p.parseStmtBlock()
	if p.shouldAbort() {
		return nil
	}
	stmt := &IfStmt{
		Clauses: []*IfClause{{
			KeywordPos: ifPos,
			Cond:       cond,
			Body:       body,
		}},
	}

	for !p.shouldAbort() {
		savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		kw, l, ok := p.peekKeyword()
		if ok && kw == "elseif" {
			elPos := p.lex.curPos()
			p.lex.advanceBytes(l)
			c := p.parseConditionParen("elseif")
			if p.shouldAbort() {
				return stmt
			}
			b := p.parseStmtBlock()
			stmt.Clauses = append(stmt.Clauses, &IfClause{
				KeywordPos: elPos,
				Cond:       c,
				Body:       b,
			})
			continue
		}
		if ok && kw == "else" {
			stmt.ElsePos = p.lex.curPos()
			p.lex.advanceBytes(l)
			stmt.Else = p.parseStmtBlock()
			break
		}
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		break
	}
	return stmt
}

func (p *Parser) parseSwitchStmt(label string, labelPos Pos, kwLen int) *SwitchStmt {
	swPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "switch"
	sw := &SwitchStmt{
		Label:     label,
		LabelPos:  labelPos,
		SwitchPos: swPos,
	}

	// Optional switch flags: -Regex, -Wildcard, -Exact, -CaseSensitive, -Parallel, -File <expr>
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return sw
		}
		if p.lex.eof() {
			break
		}
		r0, w0 := p.lex.peekRune()
		if !isDash(r0) {
			break
		}
		// Scan switch flag name.
		savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
		p.lex.advanceBytes(w0)
		flagStart := p.lex.pos
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isASCIIAlpha(r) {
				p.lex.nextRune()
				continue
			}
			break
		}
		flag := strings.ToLower(p.lex.src[flagStart:p.lex.pos])
		switch flag {
		case "regex", "wildcard", "exact", "casesensitive", "parallel":
			sw.Flags = append(sw.Flags, flag)
		case "file":
			sw.Flags = append(sw.Flags, flag)
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return sw
			}
			sw.File = p.parseSwitchFileArg()
			if p.shouldAbort() {
				return sw
			}
		default:
			p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
			p.addError(p.lex.curPos(), p.lex.curPos(), fmt.Sprintf("unknown switch flag '-%s'", flag), false, false)
			return sw
		}
	}

	if sw.File == nil {
		sw.Condition = p.parseConditionParen("switch")
		if p.shouldAbort() {
			return sw
		}
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return sw
	}
	if p.lex.eof() || p.lex.peekByte(0) != '{' {
		p.addError(swPos, p.lex.curPos(), "expected '{' for switch body", true, false)
		return sw
	}
	sw.LBrace = p.lex.curPos()
	if !p.enterDepth(sw.LBrace) {
		return sw
	}
	defer p.leaveDepth()
	p.lex.nextRune() // consume '{'

	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return sw
		}
		if p.lex.eof() {
			p.addError(sw.LBrace, p.lex.curPos(), "unterminated switch block '{'", true, false)
			return sw
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == '}' {
			sw.RBrace = p.lex.curPos()
			p.lex.nextRune()
			return sw
		}

		clauseStart := p.lex.curPos()
		kw, l, ok := p.peekKeyword()
		if ok && kw == "default" {
			p.lex.advanceBytes(l)
			body := p.parseStmtBlock()
			sw.Clauses = append(sw.Clauses, &SwitchClause{
				StartPos: clauseStart,
				Default:  true,
				Body:     body,
			})
			continue
		}

		condExpr := p.parseSwitchClauseCondition()
		if condExpr == nil || p.shouldAbort() {
			return sw
		}
		body := p.parseStmtBlock()
		sw.Clauses = append(sw.Clauses, &SwitchClause{
			StartPos:  clauseStart,
			Condition: condExpr,
			Body:      body,
		})
	}
	return sw
}

func (p *Parser) parseSwitchFileArg() Expr {
	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if p.startsExpression(r0, b0, b1) {
		return p.parsePrimaryExpr('{')
	}
	bw, errPos, errMsg := p.lex.scanBareWord(false)
	if errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, false, false)
		return nil
	}
	return bw
}

func (p *Parser) parseSwitchClauseCondition() Expr {
	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if b0 == '{' {
		if sb := p.parseScriptBlockExpr(); sb != nil {
			return sb
		}
		return nil
	}
	if p.startsExpression(r0, b0, b1) {
		return p.parseExpr('{')
	}
	bw, errPos, errMsg := p.lex.scanBareWord(false)
	if errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, false, false)
		return nil
	}
	return bw
}

func (p *Parser) parseForStmt(label string, labelPos Pos, kwLen int) *ForStmt {
	forPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "for"
	stmt := &ForStmt{
		Label:    label,
		LabelPos: labelPos,
		ForPos:   forPos,
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if p.lex.eof() || p.lex.peekByte(0) != '(' {
		p.addError(forPos, p.lex.curPos(), "expected '(' after 'for'", true, false)
		return stmt
	}
	lparen := p.lex.curPos()
	if !p.enterDepth(lparen) {
		return stmt
	}
	p.lex.nextRune() // consume '('

	// Init
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if !p.lex.eof() && p.lex.peekByte(0) != ';' && p.lex.peekByte(0) != ')' {
		stmt.Init = p.parseStmt(')')
	}
	if !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.leaveDepth()
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			// Cond
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.leaveDepth()
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return stmt
			}
			if !p.lex.eof() && p.lex.peekByte(0) != ';' && p.lex.peekByte(0) != ')' {
				stmt.Cond = p.parseStmt(')')
			}
			if !p.shouldAbort() {
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.leaveDepth()
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return stmt
				}
				if p.lex.peekByte(0) == ';' {
					p.lex.nextRune()
					// Iter
					if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
						p.leaveDepth()
						p.addError(errPos, p.lex.curPos(), errMsg, true, false)
						return stmt
					}
					if !p.lex.eof() && p.lex.peekByte(0) != ')' {
						stmt.Iter = p.parseStmt(')')
					}
				}
			}
		}
	}

	if !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.leaveDepth()
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		if p.lex.eof() || p.lex.peekByte(0) != ')' {
			p.leaveDepth()
			p.addError(lparen, p.lex.curPos(), "missing closing ')' in 'for' header", true, false)
			return stmt
		}
		p.lex.nextRune() // consume ')'
	}
	p.leaveDepth()
	if p.shouldAbort() {
		return stmt
	}
	stmt.Body = p.parseStmtBlock()
	return stmt
}

// isForEachStatement reports whether `foreach` at l.pos starts a ForEachStmt
// (`foreach ($x in ...)` or `foreach -Parallel (...)`) rather than the `ForEach-Object` alias command (`foreach { ... }`).
func (p *Parser) isForEachStatement(kwLen int) bool {
	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	defer func() {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
	}()
	p.lex.advanceBytes(kwLen)
	_, _, errMsg := p.lex.skipHorizontalSpace()
	if errMsg != "" || p.lex.eof() {
		return false
	}
	if p.lex.peekByte(0) == '(' {
		return true
	}
	r0, w0 := p.lex.peekRune()
	if isDash(r0) {
		p.lex.advanceBytes(w0)
		start := p.lex.pos
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isASCIIAlpha(r) {
				p.lex.nextRune()
				continue
			}
			break
		}
		flag := strings.ToLower(p.lex.src[start:p.lex.pos])
		if flag == "parallel" || flag == "throttlelimit" {
			return true
		}
	}
	return false
}

func (p *Parser) parseForEachStmt(label string, labelPos Pos, kwLen int) *ForEachStmt {
	fePos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "foreach"
	stmt := &ForEachStmt{
		Label:      label,
		LabelPos:   labelPos,
		ForEachPos: fePos,
	}

	// Optional `-Parallel` / `-ThrottleLimit <expr>` flags.
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		r0, w0 := p.lex.peekRune()
		if !isDash(r0) {
			break
		}
		p.lex.advanceBytes(w0)
		start := p.lex.pos
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isASCIIAlpha(r) {
				p.lex.nextRune()
				continue
			}
			break
		}
		flag := strings.ToLower(p.lex.src[start:p.lex.pos])
		switch flag {
		case "parallel":
			stmt.Parallel = true
		case "throttlelimit":
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return stmt
			}
			stmt.ThrottleLimit = p.parsePrimaryExpr('(')
		default:
			p.addError(fePos, p.lex.curPos(), fmt.Sprintf("unknown foreach flag '-%s'", flag), false, false)
			return stmt
		}
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if p.lex.eof() || p.lex.peekByte(0) != '(' {
		p.addError(fePos, p.lex.curPos(), "expected '(' after 'foreach'", true, false)
		return stmt
	}
	lparen := p.lex.curPos()
	if !p.enterDepth(lparen) {
		return stmt
	}
	p.lex.nextRune() // consume '('

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if !p.lex.canStartVariable() {
		p.leaveDepth()
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected loop variable after 'foreach ('", false, false)
		return stmt
	}
	v, errPos, errMsg := p.lex.scanVariable(false)
	if errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	stmt.Variable = v

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	inKw, inLen, ok := p.peekKeyword()
	if !ok || inKw != "in" {
		p.leaveDepth()
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected 'in' after foreach variable", false, false)
		return stmt
	}
	stmt.InPos = p.lex.curPos()
	p.lex.advanceBytes(inLen)

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	stmt.Collection = p.parseStmt(')')
	if p.shouldAbort() {
		p.leaveDepth()
		return stmt
	}
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.leaveDepth()
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if p.lex.eof() || p.lex.peekByte(0) != ')' {
		p.leaveDepth()
		p.addError(lparen, p.lex.curPos(), "missing closing ')' in 'foreach' header", true, false)
		return stmt
	}
	p.lex.nextRune() // consume ')'
	p.leaveDepth()

	stmt.Body = p.parseStmtBlock()
	return stmt
}

func (p *Parser) parseWhileStmt(label string, labelPos Pos, kwLen int) *WhileStmt {
	wPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "while"
	cond := p.parseConditionParen("while")
	if p.shouldAbort() {
		return nil
	}
	body := p.parseStmtBlock()
	return &WhileStmt{
		Label:    label,
		LabelPos: labelPos,
		WhilePos: wPos,
		Cond:     cond,
		Body:     body,
	}
}

func (p *Parser) parseDoStmt(label string, labelPos Pos, kwLen int) *DoStmt {
	doPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "do"
	body := p.parseStmtBlock()
	if p.shouldAbort() {
		return nil
	}
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	kw, l, ok := p.peekKeyword()
	if !ok || (kw != "while" && kw != "until") {
		p.addError(doPos, p.lex.curPos(), "expected 'while' or 'until' after 'do' block", true, false)
		return nil
	}
	condPos := p.lex.curPos()
	p.lex.advanceBytes(l)
	cond := p.parseConditionParen(kw)
	return &DoStmt{
		Label:    label,
		LabelPos: labelPos,
		DoPos:    doPos,
		Body:     body,
		Until:    kw == "until",
		CondPos:  condPos,
		Cond:     cond,
		EndPos:   p.lex.curPos(),
	}
}

func (p *Parser) parseTryStmt(kwLen int) *TryStmt {
	tryPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "try"
	body := p.parseStmtBlock()
	if p.shouldAbort() {
		return nil
	}
	stmt := &TryStmt{
		TryPos: tryPos,
		Body:   body,
	}

	for !p.shouldAbort() {
		savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		kw, l, ok := p.peekKeyword()
		if ok && kw == "catch" {
			catchPos := p.lex.curPos()
			p.lex.advanceBytes(l)
			var types []*TypeExpr
			for !p.shouldAbort() {
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return stmt
				}
				if p.lex.peekByte(0) != '[' {
					break
				}
				typ := p.parseTypeExpr()
				if typ == nil {
					return stmt
				}
				types = append(types, typ)
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return stmt
				}
				if p.lex.peekByte(0) == ',' {
					p.lex.nextRune()
					continue
				}
				break
			}
			cBody := p.parseStmtBlock()
			stmt.Catches = append(stmt.Catches, &CatchClause{
				CatchPos: catchPos,
				Types:    types,
				Body:     cBody,
			})
			continue
		}
		if ok && kw == "finally" {
			stmt.FinallyPos = p.lex.curPos()
			p.lex.advanceBytes(l)
			stmt.Finally = p.parseStmtBlock()
			break
		}
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		break
	}

	if !p.shouldAbort() && len(stmt.Catches) == 0 && stmt.Finally == nil {
		p.addError(tryPos, p.lex.curPos(), "try statement must have at least one catch or finally block", true, false)
	}
	return stmt
}

func (p *Parser) parseTrapStmt(kwLen int) *TrapStmt {
	trapPos := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "trap"
	var typ *TypeExpr
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.peekByte(0) == '[' {
		typ = p.parseTypeExpr()
		if p.shouldAbort() {
			return nil
		}
	}
	body := p.parseStmtBlock()
	return &TrapStmt{
		TrapPos: trapPos,
		Type:    typ,
		Body:    body,
	}
}

func (p *Parser) parseFlowControlStmt(kind FlowControlKind, kwLen int, stopDelim byte) *FlowControlStmt {
	start := p.lex.curPos()
	p.lex.advanceBytes(kwLen)
	stmt := &FlowControlStmt{
		Kind:     kind,
		StartPos: start,
		EndPos:   p.lex.curPos(),
	}

	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return stmt
	}
	if p.lex.eof() || p.isCommandEnd(stopDelim) {
		return stmt
	}

	if kind == FlowBreak || kind == FlowContinue {
		r0, _ := p.lex.peekRune()
		b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
		if p.startsExpression(r0, b0, b1) {
			stmt.Label = p.parseExpr(stopDelim)
		} else {
			bw, errPos, errMsg := p.lex.scanBareWord(false)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, false, false)
				return stmt
			}
			stmt.Label = bw
		}
		return stmt
	}

	// return, throw, exit take an optional pipeline/statement.
	stmt.Pipeline = p.parseStmt(stopDelim)
	return stmt
}

func (p *Parser) parseUsingStmt(kwLen int, stopDelim byte) *UsingStmt {
	start := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "using"
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	kindKw, kindLen, ok := p.peekKeyword()
	if !ok {
		p.addError(start, p.lex.curPos(), "expected 'namespace', 'module', 'assembly', or 'command' after 'using'", false, false)
		return nil
	}
	var kind UsingKind
	switch kindKw {
	case "namespace":
		kind = UsingNamespace
	case "module":
		kind = UsingModule
	case "assembly":
		kind = UsingAssembly
	case "command":
		kind = UsingCommand
	default:
		p.addError(start, p.lex.curPos(), fmt.Sprintf("unsupported using kind %q", kindKw), false, false)
		return nil
	}
	p.lex.advanceBytes(kindLen)
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.isCommandEnd(stopDelim) {
		p.addError(start, p.lex.curPos(), fmt.Sprintf("expected target after 'using %s'", kindKw), true, false)
		return nil
	}

	var name Expr
	r0, _ := p.lex.peekRune()
	b0 := p.lex.peekByte(0)
	if isSingleQuote(r0) || isDoubleQuote(r0) || (b0 == '@' && p.lex.peekByte(1) == '{') {
		name = p.parsePrimaryExpr(stopDelim)
	} else {
		bw, errPos, errMsg := p.lex.scanBareWord(false)
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, false, false)
			return nil
		}
		name = bw
	}

	u := &UsingStmt{
		StartPos: start,
		EndPos:   p.lex.curPos(),
		Kind:     kind,
		Name:     name,
	}

	// Optional alias syntax (`using namespace alias = Target` / `using module ...`).
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return u
	}
	if p.lex.peekByte(0) == '=' {
		eqPos := p.lex.curPos()
		p.lex.nextRune() // consume '='
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return u
		}
		if p.lex.eof() || p.isCommandEnd(stopDelim) {
			p.addError(eqPos, p.lex.curPos(), "expected target after '=' in using statement", true, false)
			return u
		}
		if s, ok := StaticValue(name); ok {
			u.Alias = s
		}
		r1, _ := p.lex.peekRune()
		if isSingleQuote(r1) || isDoubleQuote(r1) {
			u.Name = p.parsePrimaryExpr(stopDelim)
		} else {
			bw, errPos, errMsg := p.lex.scanBareWord(false)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, false, false)
				return u
			}
			u.Name = bw
		}
		u.EndPos = p.lex.curPos()
	}
	return u
}

func (p *Parser) parseDataStmt(kwLen int) *DataStmt {
	start := p.lex.curPos()
	p.lex.advanceBytes(kwLen) // consume "data"
	stmt := &DataStmt{StartPos: start}

	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return stmt
		}
		if p.lex.eof() || p.lex.peekByte(0) == '{' {
			break
		}
		r0, w0 := p.lex.peekRune()
		if isDash(r0) {
			p.lex.advanceBytes(w0)
			flagStart := p.lex.pos
			for !p.lex.eof() {
				r, _ := p.lex.peekRune()
				if isASCIIAlpha(r) {
					p.lex.nextRune()
					continue
				}
				break
			}
			flag := strings.ToLower(p.lex.src[flagStart:p.lex.pos])
			if flag != "supportedcommand" {
				p.addError(start, p.lex.curPos(), fmt.Sprintf("unexpected parameter '-%s' in data statement", flag), false, false)
				return stmt
			}
			// Parse comma-separated supported command names.
			for !p.shouldAbort() {
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return stmt
				}
				if p.lex.eof() || p.lex.peekByte(0) == '{' {
					break
				}
				r, _ := p.lex.peekRune()
				var cmdExpr Expr
				if isSingleQuote(r) || isDoubleQuote(r) {
					cmdExpr = p.parsePrimaryExpr('{')
				} else {
					bw, errPos, errMsg := p.lex.scanBareWord(false)
					if errMsg != "" {
						p.addError(errPos, p.lex.curPos(), errMsg, false, false)
						return stmt
					}
					cmdExpr = bw
				}
				stmt.Commands = append(stmt.Commands, cmdExpr)
				if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return stmt
				}
				if p.lex.peekByte(0) == ',' {
					p.lex.nextRune()
					continue
				}
				break
			}
			continue
		}
		// Optional variable name (without '$'): `data msg { ... }`
		if stmt.Variable == "" && isMemberIdentStart(r0) {
			vStart := p.lex.pos
			for !p.lex.eof() {
				r, _ := p.lex.peekRune()
				if isMemberIdentChar(r) {
					p.lex.nextRune()
					continue
				}
				break
			}
			stmt.Variable = p.lex.src[vStart:p.lex.pos]
			continue
		}
		break
	}

	stmt.Body = p.parseStmtBlock()
	return stmt
}

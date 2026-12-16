package syntax

import (
	"fmt"
	"strings"
)

const (
	precLowest   = 0
	precTernary  = 1  // ?: (PS 7+, right-assoc)
	precOr       = 2  // -or, -xor
	precAnd      = 3  // -and
	precBitwise  = 4  // -bor, -bxor, -band
	precCompare  = 5  // -eq, -ne, -gt, -ge, -lt, -le, -like, -match, -replace, -contains, -in, -is, -isnot, -as, -shl, -shr, -split, -join
	precAdd      = 6  // +, -
	precMul      = 7  // *, /, %
	precFormat   = 8  // -f
	precCoalesce = 9  // ?? (PS 7+, right-assoc)
	precRange    = 10 // ..
	precComma    = 11 // , (binds tighter than -f, +, *, comparisons in PowerShell)
	precUnary    = 12 // -not, !, -bnot, unary +/-, ++/--, unary ',', -split, -join, [Type] cast
)

func binaryPrecedence(op BinaryOperator) int {
	switch op {
	case Or, Xor:
		return precOr
	case And:
		return precAnd
	case BOr, BXor, BAnd:
		return precBitwise
	case Add, Sub:
		return precAdd
	case Mul, Quo, Rem:
		return precMul
	case Format:
		return precFormat
	case NullCoalesce:
		return precCoalesce
	case Range:
		return precRange
	default:
		return precCompare
	}
}

// parseExpr parses a full PowerShell expression (comma allowed).
func (p *Parser) parseExpr(stopDelim byte) Expr {
	return p.parseExprPrec(precLowest, true, stopDelim)
}

// parseExprPrec implements a Pratt expression parser matching PowerShell's
// operator precedence and associativity rules across PS 5.1 and PS 7.x.
func (p *Parser) parseExprPrec(minPrec int, allowComma bool, stopDelim byte) Expr {
	left := p.parseUnaryExpr(allowComma, stopDelim)
	if left == nil || p.shouldAbort() {
		return left
	}

	for !p.shouldAbort() {
		skipped, errPos, errMsg := p.lex.skipHorizontalSpace()
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return left
		}
		if p.lex.eof() {
			break
		}
		hadSpace := skipped || uint32(p.lex.pos) > left.End().Offset
		b0 := p.lex.peekByte(0)
		if stopDelim != 0 && b0 == stopDelim {
			break
		}

		// Comma array literal (precedence precComma, tighter than -f, +, *, comparisons).
		if allowComma && b0 == ',' && precComma >= minPrec {
			elems := []Expr{left}
			for !p.shouldAbort() && p.lex.peekByte(0) == ',' {
				commaPos := p.lex.curPos()
				p.lex.nextRune() // consume ','
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return &ArrayLiteral{Elements: elems}
				}
				if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
					p.addError(commaPos, p.lex.curPos(), "expected expression after ','", true, false)
					return &ArrayLiteral{Elements: elems}
				}
				next := p.parseExprPrec(precComma+1, false, stopDelim)
				if next == nil {
					return &ArrayLiteral{Elements: elems}
				}
				elems = append(elems, next)
				if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return &ArrayLiteral{Elements: elems}
				}
			}
			left = &ArrayLiteral{Elements: elems}
			continue
		}

		// PS 7+ ternary operator: cond ? trueExpr : falseExpr (requires space before '?').
		if b0 == '?' && hadSpace && p.lex.peekByte(1) != '?' && p.lex.peekByte(1) != '.' && p.lex.peekByte(1) != '[' && precTernary >= minPrec {
			qPos := p.lex.curPos()
			p.lex.nextRune() // consume '?'
			if !p.lang.supportsPS7() {
				p.addError(qPos, p.lex.curPos(), fmt.Sprintf("ternary operator '?:' is not supported in %s", p.lang), false, true)
				return left
			}
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return left
			}
			if p.lex.eof() || p.lex.peekByte(0) == ':' || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
				p.addError(qPos, p.lex.curPos(), "expected expression after '?' in ternary expression", true, false)
				return left
			}
			trueExpr := p.parseExprPrec(precTernary, allowComma, ':')
			if trueExpr == nil || p.shouldAbort() {
				if !p.shouldAbort() {
					p.addError(qPos, p.lex.curPos(), "expected expression after '?' in ternary expression", true, false)
				}
				return left
			}
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return left
			}
			if p.lex.eof() || p.lex.peekByte(0) != ':' {
				p.addError(qPos, p.lex.curPos(), "expected ':' in ternary expression", true, false)
				return left
			}
			cPos := p.lex.curPos()
			p.lex.nextRune() // consume ':'
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return left
			}
			if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
				p.addError(cPos, p.lex.curPos(), "expected expression after ':' in ternary expression", true, false)
				return left
			}
			falseExpr := p.parseExprPrec(precTernary, allowComma, stopDelim)
			if falseExpr == nil {
				if !p.shouldAbort() {
					p.addError(cPos, p.lex.curPos(), "expected expression after ':' in ternary expression", true, false)
				}
				return left
			}
			left = &TernaryExpr{
				Cond:     left,
				Question: qPos,
				True:     trueExpr,
				Colon:    cPos,
				False:    falseExpr,
			}
			continue
		}

		// Binary operator peek.
		op, opLen, ok := p.peekBinaryOp()
		if !ok {
			break
		}
		prec := binaryPrecedence(op)
		if prec < minPrec {
			break
		}

		opPos := p.lex.curPos()
		p.lex.advanceBytes(opLen)

		if op == NullCoalesce && !p.lang.supportsPS7() {
			p.addError(opPos, p.lex.curPos(), fmt.Sprintf("null-coalescing operator '??' is not supported in %s", p.lang), false, true)
			return left
		}

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return left
		}
		if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
			p.addError(opPos, p.lex.curPos(), fmt.Sprintf("expected expression after '%s'", op), true, false)
			return left
		}

		nextMinPrec := prec + 1
		if op == NullCoalesce {
			nextMinPrec = prec // right-associative
		}
		right := p.parseExprPrec(nextMinPrec, allowComma, stopDelim)
		if right == nil {
			return left
		}
		bin := p.arena.newBinaryExpr()
		*bin = BinaryExpr{
			X:     left,
			Op:    op,
			OpPos: opPos,
			Y:     right,
		}
		left = bin
	}

	return left
}

// peekBinaryOp inspects the lexer at the current position for a binary expression operator
// without consuming it.
func (p *Parser) peekBinaryOp() (BinaryOperator, int, bool) {
	if p.lex.eof() {
		return 0, 0, false
	}
	r0, w0 := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	switch b0 {
	case '+':
		if b1 == '=' || b1 == '+' {
			return 0, 0, false
		}
		return Add, 1, true
	case '*':
		if b1 == '=' || b1 == '>' {
			return 0, 0, false
		}
		return Mul, 1, true
	case '/':
		if b1 == '=' {
			return 0, 0, false
		}
		return Quo, 1, true
	case '%':
		if b1 == '=' {
			return 0, 0, false
		}
		return Rem, 1, true
	case '.':
		if b1 == '.' {
			return Range, 2, true
		}
		return 0, 0, false
	case '?':
		if b1 == '?' && p.lex.peekByte(2) != '=' {
			return NullCoalesce, 2, true
		}
		return 0, 0, false
	}

	// Dash operators (-eq, -and, -f, ...) or subtraction (-).
	if isDash(r0) {
		r1, w1 := p.lex.peekRuneAt(w0)
		// Do not misparse '--' or '-=' as binary subtraction.
		if isDash(r1) || r1 == '=' {
			return 0, 0, false
		}
		if isASCIIAlpha(r1) {
			end := w0 + w1
			for p.lex.pos+end < len(p.lex.src) {
				b := p.lex.src[p.lex.pos+end]
				if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
					end++
					continue
				}
				break
			}
			// Ensure dash operator is followed by delimiter/whitespace (not e.g. `-eqfoo` or `-foo_bar`).
			if p.lex.pos+end < len(p.lex.src) {
				nextR, _ := p.lex.peekRuneAt(end)
				if isVarNameChar(nextR) {
					return 0, 0, false
				}
			}
			lower := "-" + strings.ToLower(p.lex.src[p.lex.pos+w0:p.lex.pos+end])
			if op, ok := lookupBinaryOperatorDash(lower); ok {
				return op, end, true
			}
			return 0, 0, false
		}
		return Sub, w0, true
	}

	return 0, 0, false
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// parseUnaryExpr parses prefix unary operators, type casts ([Type]Expr), and postfix expressions.
func (p *Parser) parseUnaryExpr(allowComma bool, stopDelim byte) Expr {
	if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() {
		return nil
	}

	r0, w0 := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	// Type literal `[Type]` or type cast `[Type]Expr`.
	if b0 == '[' {
		typ := p.parseTypeExpr()
		if typ == nil || p.shouldAbort() {
			return nil
		}
		// Immediately followed by `.`, `::`, or `?.`: standalone TypeExpr as postfix target.
		// A following `[` (e.g. `[void][Math]::Max(1, 2)` or `[int][string]$x`) starts a cast operand, not indexing.
		if p.hasImmediateTypePostfix() {
			return p.parsePostfixExpr(typ)
		}
		// Save position to check whether a cast operand follows.
		savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
		_, errPos, errMsg := p.lex.skipHorizontalSpace()
		if errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return typ
		}
		if !p.lex.eof() && p.canStartCastOperand(stopDelim) {
			if !p.enterDepth(typ.Pos()) {
				return nil
			}
			defer p.leaveDepth()
			operand := p.parseUnaryExpr(allowComma, stopDelim)
			if operand == nil {
				return nil
			}
			return &ConvertExpr{Type: typ, X: operand}
		}
		// Standalone type expression (e.g. `1 -is [int]`, `[string]`).
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		return typ
	}

	// Prefix unary operators: !, ,, ++, --, +, -, -not, -bnot, -split, -csplit, -isplit, -join.
	if op, opLen, ok := p.peekPrefixUnaryOp(); ok {
		opPos := p.lex.curPos()
		if !p.enterDepth(opPos) {
			return nil
		}
		defer p.leaveDepth()
		p.lex.advanceBytes(opLen)
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.eof() || (stopDelim != 0 && p.lex.peekByte(0) == stopDelim) {
			p.addError(opPos, p.lex.curPos(), fmt.Sprintf("expected expression after unary '%s'", op), true, false)
			return nil
		}
		child := p.parseUnaryExpr(allowComma, stopDelim)
		if child == nil {
			return nil
		}
		return &UnaryExpr{
			Op:    op,
			OpPos: opPos,
			X:     child,
		}
	}

	_ = r0
	_ = w0
	_ = b1

	primary := p.parsePrimaryExpr(stopDelim)
	if primary == nil || p.shouldAbort() {
		return nil
	}
	return p.parsePostfixExpr(primary)
}

func (p *Parser) peekPrefixUnaryOp() (UnaryOperator, int, bool) {
	if p.lex.eof() {
		return 0, 0, false
	}
	r0, w0 := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

	switch b0 {
	case '!':
		return UnaryBang, 1, true
	case ',':
		return UnaryComma, 1, true
	case '+':
		if b1 == '+' {
			return UnaryInc, 2, true
		}
		if b1 == '=' {
			return 0, 0, false
		}
		return UnaryPlus, 1, true
	}

	if isDash(r0) {
		r1, w1 := p.lex.peekRuneAt(w0)
		if isDash(r1) {
			return UnaryDec, w0 + w1, true
		}
		if r1 == '=' {
			return 0, 0, false
		}
		if isASCIIAlpha(r1) {
			end := w0 + w1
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
				if isVarNameChar(nextR) {
					return 0, 0, false
				}
			}
			lower := "-" + strings.ToLower(p.lex.src[p.lex.pos+w0:p.lex.pos+end])
			if op, ok := lookupUnaryOperatorDash(lower); ok {
				return op, end, true
			}
			return 0, 0, false
		}
		return UnaryMinus, w0, true
	}

	return 0, 0, false
}

// canStartCastOperand reports whether the current token can begin the operand of `[Type]Expr`.
func (p *Parser) canStartCastOperand(stopDelim byte) bool {
	if p.lex.eof() {
		return false
	}
	r0, _ := p.lex.peekRune()
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if stopDelim != 0 && b0 == stopDelim {
		return false
	}
	if isNewline(r0) || b0 == ';' || b0 == '|' || b0 == '&' || b0 == ')' || b0 == '}' || b0 == ']' || b0 == '#' || b0 == '>' {
		return false
	}
	// Do not treat binary operators after [Type] (like `[int] -eq [int]`) as a cast operand.
	if b0 == ',' {
		return false
	}
	if isDash(r0) {
		// Unary dash ops (-not, -bnot, -split, -join) or negative number/expr CAN be cast operands,
		// while binary dash ops (-eq, -ne, -and, etc.) cannot.
		if _, _, ok := p.peekPrefixUnaryOp(); ok {
			return true
		}
		return false
	}
	if p.startsExpression(r0, b0, b1) {
		return true
	}
	return false
}

func (p *Parser) hasImmediateTypePostfix() bool {
	if p.lex.eof() {
		return false
	}
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if b0 == ':' && b1 == ':' {
		return true
	}
	if b0 == '.' && b1 != '.' {
		return true
	}
	if b0 == '?' && b1 == '.' {
		return true
	}
	return false
}

func (p *Parser) hasImmediatePostfix() bool {
	if p.lex.eof() {
		return false
	}
	b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)
	if b0 == '[' {
		return true
	}
	if b0 == ':' && b1 == ':' {
		return true
	}
	if b0 == '.' && b1 != '.' {
		return true
	}
	if b0 == '?' && (b1 == '.' || b1 == '[') {
		return true
	}
	return false
}

// parsePostfixExpr parses chained postfix operations on target:
//   - target.Member / target?.Member / target::Member
//   - target.Method(args) / target::Method(args) / target.Method[T](args)
//   - target[index] / target?[index]
//   - target++ / target--
func (p *Parser) parsePostfixExpr(target Expr) Expr {
	for !p.shouldAbort() && !p.lex.eof() {
		b0, b1 := p.lex.peekByte(0), p.lex.peekByte(1)

		// Postfix ++ / -- (PowerShell allows optional horizontal whitespace before ++ / --, e.g. `$x ++`).
		if (b0 == '+' && b1 == '+') || (b0 == '-' && b1 == '-') {
			opPos := p.lex.curPos()
			op := UnaryInc
			if b0 == '-' {
				op = UnaryDec
			}
			p.lex.advanceBytes(2)
			target = &UnaryExpr{
				Op:      op,
				OpPos:   opPos,
				X:       target,
				Postfix: true,
			}
			continue
		}
		r0, _ := p.lex.peekRune()
		if isHorizontalSpace(r0) {
			savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
			if _, _, errMsg := p.lex.skipHorizontalSpace(); errMsg == "" && !p.lex.eof() {
				nb0, nb1 := p.lex.peekByte(0), p.lex.peekByte(1)
				if (nb0 == '+' && nb1 == '+') || (nb0 == '-' && nb1 == '-') {
					opPos := p.lex.curPos()
					op := UnaryInc
					if nb0 == '-' {
						op = UnaryDec
					}
					p.lex.advanceBytes(2)
					target = &UnaryExpr{
						Op:      op,
						OpPos:   opPos,
						X:       target,
						Postfix: true,
					}
					continue
				}
			}
			p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
			return target
		}

		// Indexing: target[index]
		if b0 == '[' {
			idx := p.parseIndexExpr(target, false)
			if idx == nil {
				return target
			}
			target = idx
			continue
		}

		// PS 7+ null-conditional indexing: target?[index]
		if b0 == '?' && b1 == '[' {
			qPos := p.lex.curPos()
			p.lex.nextRune() // consume '?'
			if !p.lang.supportsPS7() {
				p.addError(qPos, p.lex.curPos(), fmt.Sprintf("null-conditional operator '?[' is not supported in %s", p.lang), false, true)
				return target
			}
			idx := p.parseIndexExpr(target, true)
			if idx == nil {
				return target
			}
			target = idx
			continue
		}

		// Member access / method invocation: '.', '?.', or '::'
		var memOp MemberOperator
		var opPos Pos
		switch {
		case b0 == '.' && b1 != '.':
			opPos = p.lex.curPos()
			memOp = MemberDot
			p.lex.nextRune()
		case b0 == ':' && b1 == ':':
			opPos = p.lex.curPos()
			memOp = MemberStatic
			p.lex.advanceBytes(2)
		case b0 == '?' && b1 == '.':
			opPos = p.lex.curPos()
			memOp = MemberNullDot
			p.lex.advanceBytes(2)
			if !p.lang.supportsPS7() {
				p.addError(opPos, p.lex.curPos(), fmt.Sprintf("null-conditional operator '?.' is not supported in %s", p.lang), false, true)
				return target
			}
		default:
			return target
		}

		member := p.parseMemberName()
		if member == nil {
			return target
		}

		// Check for optional PS 7.3+ generic method type arguments: `.Method[int, string](...)`
		var typeArgs []*TypeExpr
		if p.lex.peekByte(0) == '[' && p.looksLikeGenericMethodCall() {
			typeArgs = p.parseGenericMethodTypeArgs()
			if p.shouldAbort() {
				return target
			}
		}

		// Method invocation if immediately followed by '(' (no whitespace),
		// OR shorthand scriptblock call `.Where{ ... }` / `.ForEach{ ... }`.
		if p.lex.peekByte(0) == '(' {
			lparen := p.lex.curPos()
			if !p.enterDepth(lparen) {
				return target
			}
			p.lex.nextRune() // consume '('
			args, rparen, ok := p.parseCallArgs(lparen)
			p.leaveDepth()
			if !ok {
				return target
			}
			target = &InvokeMemberExpr{
				Target:   target,
				Op:       memOp,
				OpPos:    opPos,
				Member:   member,
				TypeArgs: typeArgs,
				LParen:   lparen,
				Args:     args,
				RParen:   rparen,
			}
			continue
		}
		if p.lex.peekByte(0) == '{' && memOp != MemberStatic && len(typeArgs) == 0 {
			sb := p.parseScriptBlockExpr()
			if sb == nil {
				return target
			}
			target = &InvokeMemberExpr{
				Target: target,
				Op:     memOp,
				OpPos:  opPos,
				Member: member,
				LParen: sb.LBrace,
				Args:   []Expr{sb},
				RParen: sb.RBrace,
			}
			continue
		}

		mem := p.arena.newMemberExpr()
		*mem = MemberExpr{
			Target: target,
			Op:     memOp,
			OpPos:  opPos,
			Member: member,
		}
		target = mem
	}
	return target
}

func (p *Parser) parseIndexExpr(target Expr, nullCond bool) *IndexExpr {
	lbrack := p.lex.curPos()
	if !p.enterDepth(lbrack) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '['
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) == ']' {
		p.addError(lbrack, p.lex.curPos(), "expected index expression inside '[]'", false, false)
		return nil
	}
	idxExpr := p.parseExpr(']')
	if idxExpr == nil || p.shouldAbort() {
		return nil
	}
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) != ']' {
		p.addError(lbrack, p.lex.curPos(), "missing closing ']' in index expression", true, false)
		return nil
	}
	rbrack := p.lex.curPos()
	p.lex.nextRune() // consume ']'
	return &IndexExpr{
		Target:          target,
		NullConditional: nullCond,
		LBrack:          lbrack,
		Index:           idxExpr,
		RBrack:          rbrack,
	}
}

func (p *Parser) parseMemberName() Expr {
	if p.lex.eof() {
		pos := p.lex.curPos()
		p.addError(pos, pos, "expected member name", true, false)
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
	if b0 == '(' {
		if pe := p.parseParenExpr(); pe != nil {
			return pe
		}
		return nil
	}

	// Unquoted member identifier (letters, digits, '_').
	start := p.lex.curPos()
	startIdx := p.lex.pos
	if (b0 < 0x80 && memberIdentASCII[b0]) || isMemberIdentStart(r0) {
		src := p.lex.src
		n := len(src)
		pos := p.lex.pos
		for pos < n {
			b := src[pos]
			if memberIdentASCII[b] {
				pos++
				continue
			}
			if b < 0x80 {
				break
			}
			p.lex.col += uint32(pos - p.lex.pos)
			p.lex.pos = pos
			r, w := p.lex.peekRune()
			if !isMemberIdentChar(r) {
				break
			}
			p.lex.pos += w
			p.lex.col++
			pos = p.lex.pos
		}
		p.lex.col += uint32(pos - p.lex.pos)
		p.lex.pos = pos
		raw := src[startIdx:p.lex.pos]
		bw := p.arena.newBareWord()
		*bw = BareWord{
			StartPos: start,
			EndPos:   p.lex.curPos(),
			Raw:      raw,
			Value:    raw,
		}
		return bw
	}

	pos := p.lex.curPos()
	p.addError(pos, pos, fmt.Sprintf("expected member name, got %q", string(r0)), false, false)
	return nil
}

// looksLikeGenericMethodCall scans ahead over balanced [...] to check whether '(' follows immediately.
func (p *Parser) looksLikeGenericMethodCall() bool {
	if p.lex.peekByte(0) != '[' {
		return false
	}
	depth := 0
	for i := p.lex.pos; i < len(p.lex.src); i++ {
		switch p.lex.src[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i+1 < len(p.lex.src) && p.lex.src[i+1] == '('
			}
		case '\n', '\r', ';':
			return false
		}
	}
	return false
}

func (p *Parser) parseGenericMethodTypeArgs() []*TypeExpr {
	lbrack := p.lex.curPos()
	if !p.lang.supportsPS73() {
		p.addError(lbrack, lbrack, fmt.Sprintf("generic method type arguments are not supported in %s", p.lang), false, true)
		return nil
	}
	p.lex.nextRune() // consume '['
	var args []*TypeExpr
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return args
		}
		if p.lex.peekByte(0) == '[' {
			p.addError(p.lex.curPos(), p.lex.curPos(), "unexpected '[' in generic method type arguments", false, false)
			return args
		}
		t := p.parseTypeSpec()
		if t == nil {
			return args
		}
		args = append(args, t)
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return args
		}
		if p.lex.peekByte(0) == ',' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == ']' {
			p.lex.nextRune()
			break
		}
		p.addError(lbrack, p.lex.curPos(), "expected ',' or ']' in generic method type arguments", true, false)
		return args
	}
	return args
}

func (p *Parser) parseCallArgs(lparen Pos) ([]Expr, Pos, bool) {
	var args []Expr
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil, Pos{}, false
	}
	if p.lex.eof() {
		p.addError(lparen, p.lex.curPos(), "unterminated method argument list '('", true, false)
		return nil, Pos{}, false
	}
	if p.lex.peekByte(0) == ')' {
		rparen := p.lex.curPos()
		p.lex.nextRune()
		return args, rparen, true
	}

	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil, Pos{}, false
		}
		// Inside method arguments, top-level ',' separates arguments rather than building ArrayLiteral.
		arg := p.parseExprPrec(precLowest, false, ')')
		if arg == nil || p.shouldAbort() {
			return nil, Pos{}, false
		}
		args = append(args, arg)

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil, Pos{}, false
		}
		if p.lex.eof() {
			p.addError(lparen, p.lex.curPos(), "unterminated method argument list '('", true, false)
			return nil, Pos{}, false
		}
		if p.lex.peekByte(0) == ',' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == ')' {
			rparen := p.lex.curPos()
			p.lex.nextRune()
			return args, rparen, true
		}
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected ',' or ')' in method argument list", false, false)
		return nil, Pos{}, false
	}
	return nil, Pos{}, false
}

// parseTypeExpr parses a bracketed PowerShell type literal: `[TypeSpec]`.
func (p *Parser) parseTypeExpr() *TypeExpr {
	start := p.lex.curPos()
	startIdx := p.lex.pos
	if !p.enterDepth(start) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '['
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	if p.lex.eof() || p.lex.peekByte(0) == ']' {
		p.addError(start, p.lex.curPos(), "expected type name inside '[]'", false, false)
		return nil
	}

	spec := p.parseTypeSpec()
	if spec == nil || p.shouldAbort() {
		return nil
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	// Optional assembly qualifier: `[Type, AssemblyName, Version=..., PublicKeyToken=...]`
	if p.lex.peekByte(0) == ',' {
		p.lex.nextRune() // consume ','
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		asmStart := p.lex.pos
		for !p.lex.eof() && p.lex.peekByte(0) != ']' && !isNewline(func() rune { r, _ := p.lex.peekRune(); return r }()) {
			p.lex.nextRune()
		}
		spec.Assembly = strings.TrimSpace(p.lex.src[asmStart:p.lex.pos])
	}
	if p.lex.eof() || p.lex.peekByte(0) != ']' {
		p.addError(start, p.lex.curPos(), "missing closing ']' in type literal", true, false)
		return nil
	}
	p.lex.nextRune() // consume ']'

	spec.StartPos = start
	spec.EndPos = p.lex.curPos()
	spec.Raw = p.lex.src[startIdx:p.lex.pos]
	return spec
}

// parseTypeSpec parses an unbracketed type specification inside `[...]`,
// including namespaces (`System.IO.Path`), nested types (`Outer+Inner`),
// generics (`Dictionary[string, int[]]`), and array ranks (`[]`, `[,]`).
func (p *Parser) parseTypeSpec() *TypeExpr {
	start := p.lex.curPos()
	startIdx := p.lex.pos

	// Allow nested bracketed generic type arguments like `List[[System.String]]`.
	if p.lex.peekByte(0) == '[' {
		return p.parseTypeExpr()
	}

	nameStart := p.lex.pos
	src := p.lex.src
	n := len(src)
	pos := p.lex.pos
	for pos < n {
		b := src[pos]
		if memberIdentASCII[b] || b == '.' || b == '+' || b == '`' {
			pos++
			continue
		}
		if b < 0x80 {
			break
		}
		p.lex.col += uint32(pos - p.lex.pos)
		p.lex.pos = pos
		r, w := p.lex.peekRune()
		if !isMemberIdentChar(r) {
			break
		}
		p.lex.pos += w
		p.lex.col++
		pos = p.lex.pos
	}
	p.lex.col += uint32(pos - p.lex.pos)
	p.lex.pos = pos
	name := src[nameStart:p.lex.pos]
	if name == "" {
		p.addError(start, p.lex.curPos(), "expected type name", false, false)
		return nil
	}

	t := &TypeExpr{
		StartPos: start,
		Name:     name,
	}

	// Optional generic arguments or array ranks: `[T1, T2]`, `[]`, `[,]`.
	for !p.shouldAbort() && !p.lex.eof() {
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.peekByte(0) != '[' {
			break
		}
		if p.isArrayRankAtCurPos() {
			p.lex.nextRune() // '['
			rank := 1
			for !p.lex.eof() {
				if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return nil
				}
				if p.lex.peekByte(0) == ',' {
					rank++
					p.lex.nextRune()
					continue
				}
				break
			}
			if p.lex.peekByte(0) != ']' {
				p.addError(p.lex.curPos(), p.lex.curPos(), "expected ']' in array type rank", true, false)
				return nil
			}
			p.lex.nextRune() // ']'
			if rank > 32 {
				p.addError(start, p.lex.curPos(), "array type cannot exceed 32 dimensions", false, false)
				return nil
			}
			t.ArrayRanks = append(t.ArrayRanks, rank)
			continue
		}

		// Generic type argument list: `[T1, T2, ...]`
		genStart := p.lex.curPos()
		if !p.enterDepth(genStart) {
			return nil
		}
		p.lex.nextRune() // '['
		for !p.shouldAbort() {
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.leaveDepth()
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			arg := p.parseTypeSpec()
			if arg == nil {
				p.leaveDepth()
				return nil
			}
			t.GenericArgs = append(t.GenericArgs, arg)
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.leaveDepth()
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return nil
			}
			if p.lex.peekByte(0) == ',' {
				p.lex.nextRune()
				continue
			}
			if p.lex.peekByte(0) == ']' {
				p.lex.nextRune()
				break
			}
			p.leaveDepth()
			p.addError(genStart, p.lex.curPos(), "expected ',' or ']' in generic type arguments", true, false)
			return nil
		}
		p.leaveDepth()
	}

	t.EndPos = p.lex.curPos()
	t.Raw = p.lex.src[startIdx:p.lex.pos]
	return t
}

// isArrayRankAtCurPos reports whether '[' at l.pos begins an array rank specifier (`[]`, `[,]`, ...).
func (p *Parser) isArrayRankAtCurPos() bool {
	if p.lex.peekByte(0) != '[' {
		return false
	}
	i := p.lex.pos + 1
	for i < len(p.lex.src) {
		b := p.lex.src[i]
		if b == ' ' || b == '\t' || b == ',' {
			i++
			continue
		}
		return b == ']'
	}
	return false
}

// parseHashtableExpr parses a PowerShell hashtable literal: `@{ Key = Value; ... }`.
func (p *Parser) parseHashtableExpr() *HashtableExpr {
	start := p.lex.curPos()
	if !p.enterDepth(start) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.advanceBytes(2) // consume '@{'
	h := &HashtableExpr{StartPos: start}

	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.eof() {
			p.addError(start, p.lex.curPos(), "unterminated hashtable '@{'", true, false)
			return nil
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == '}' {
			p.lex.nextRune()
			h.EndPos = p.lex.curPos()
			return h
		}

		key := p.parseHashtableKey()
		if key == nil || p.shouldAbort() {
			return nil
		}

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.eof() || p.lex.peekByte(0) != '=' {
			p.addError(p.lex.curPos(), p.lex.curPos(), "expected '=' after hashtable key", false, false)
			return nil
		}
		assignPos := p.lex.curPos()
		p.lex.nextRune() // consume '='

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.eof() || p.lex.peekByte(0) == '}' || p.lex.peekByte(0) == ';' {
			p.addError(assignPos, p.lex.curPos(), "expected value after '=' in hashtable", true, false)
			return nil
		}

		val := p.parseStmt('}')
		if val == nil || p.shouldAbort() {
			return nil
		}
		h.Entries = append(h.Entries, &HashtableEntry{
			Key:       key,
			AssignPos: assignPos,
			Value:     val,
		})

		// Expect separator (';', newline, comment, or '}') between entries.
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
		if p.lex.eof() {
			p.addError(start, p.lex.curPos(), "unterminated hashtable '@{'", true, false)
			return nil
		}
		r, _ := p.lex.peekRune()
		if r == '#' {
			p.lex.scanLineComment()
			continue
		}
		if r == ';' || isNewline(r) {
			p.lex.nextRune()
			continue
		}
		if r == '}' {
			continue
		}
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected ';' or newline after hashtable entry", false, false)
		return nil
	}

	return nil
}

func (p *Parser) parseHashtableKey() Expr {
	r0, _ := p.lex.peekRune()
	b0 := p.lex.peekByte(0)

	if isSingleQuote(r0) || isDoubleQuote(r0) || isASCIIDigit(b0) || b0 == '$' || b0 == '(' || b0 == '@' || b0 == '[' {
		return p.parseExpr('=')
	}

	// Bare identifier key (e.g. `a = 1`, `my-key = 2`, `foo.bar = 3`).
	start := p.lex.curPos()
	startIdx := p.lex.pos
	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isHorizontalSpace(r) || isNewline(r) || r == '=' || r == ';' || r == '}' || r == '#' {
			break
		}
		p.lex.nextRune()
	}
	if p.lex.pos == startIdx {
		p.addError(start, start, "expected key in hashtable", false, false)
		return nil
	}
	raw := p.lex.src[startIdx:p.lex.pos]
	val, errMsg := unescapePowerShellString(raw, p.lang, false)
	if errMsg != "" {
		p.addError(start, p.lex.curPos(), errMsg, false, false)
		return nil
	}
	return &BareWord{
		StartPos: start,
		EndPos:   p.lex.curPos(),
		Raw:      raw,
		Value:    val,
	}
}

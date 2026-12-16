package syntax

import (
	"fmt"
	"strings"
)

// parseFunctionDef parses `function|filter|workflow|configuration <name> [(params)] { scriptblock }`.
func (p *Parser) parseFunctionDef(kind FunctionKind, kwLen int) *FunctionDef {
	start := p.lex.curPos()
	p.lex.advanceBytes(kwLen)
	fn := &FunctionDef{
		Kind:     kind,
		StartPos: start,
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return fn
	}
	if p.lex.eof() {
		p.addError(start, p.lex.curPos(), fmt.Sprintf("expected name after '%s'", kind), true, false)
		return fn
	}

	fn.NamePos = p.lex.curPos()
	nameStart := p.lex.pos
	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if r == '`' && p.lang.supportsPS6() && p.lex.peekByte(1) == 'u' && p.lex.peekByte(2) == '{' {
			p.lex.advanceBytes(3) // consume "`u{"
			for !p.lex.eof() && p.lex.peekByte(0) != '}' && !isNewline(func() rune { r, _ := p.lex.peekRune(); return r }()) {
				p.lex.nextRune()
			}
			if p.lex.peekByte(0) == '}' {
				p.lex.nextRune()
			}
			continue
		}
		if isHorizontalSpace(r) || isNewline(r) || r == '(' || r == '{' || r == ';' || r == '#' {
			break
		}
		p.lex.nextRune()
	}
	rawName := p.lex.src[nameStart:p.lex.pos]
	if rawName == "" {
		p.addError(fn.NamePos, p.lex.curPos(), fmt.Sprintf("expected name after '%s'", kind), false, false)
		return fn
	}
	if unesc, errMsg := unescapePowerShellString(rawName, p.lang, true); errMsg == "" {
		fn.Name = unesc
	} else {
		p.addError(fn.NamePos, p.lex.curPos(), errMsg, false, false)
		return fn
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return fn
	}

	// Optional inline parameter list: `function Foo([string]$a = "x", $b) { ... }`
	if p.lex.peekByte(0) == '(' {
		fn.Params = p.parseParamList()
		if p.shouldAbort() {
			return fn
		}
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return fn
		}
	}

	if p.lex.eof() || p.lex.peekByte(0) != '{' {
		p.addError(start, p.lex.curPos(), fmt.Sprintf("expected '{' for %s %q body", kind, fn.Name), true, false)
		return fn
	}
	lbrace := p.lex.curPos()
	if !p.enterDepth(lbrace) {
		return fn
	}
	defer p.leaveDepth()
	p.lex.nextRune() // consume '{'
	fn.Body = p.parseScriptBlock('}')
	if p.shouldAbort() {
		return fn
	}
	if p.lex.eof() || p.lex.peekByte(0) != '}' {
		p.addError(lbrace, p.lex.curPos(), fmt.Sprintf("unterminated %s %q body '{'", kind, fn.Name), true, false)
		return fn
	}
	p.lex.nextRune() // consume '}'
	fn.EndPos = p.lex.curPos()
	return fn
}

// looksLikeAttributedDecl scans ahead over one or more `[...]` attributes/type specs
// to determine whether `param`, `class`, or `enum` follows.
func (p *Parser) looksLikeAttributedDecl() (string, bool) {
	if p.lex.peekByte(0) != '[' {
		return "", false
	}
	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	defer func() {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
	}()

	for !p.lex.eof() {
		if _, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			return "", false
		}
		if p.lex.peekByte(0) != '[' {
			break
		}
		// Skip balanced [...] respecting strings.
		depth := 0
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isSingleQuote(r) {
				if _, _, err := p.lex.scanSingleString(); err != "" {
					return "", false
				}
				continue
			}
			if isDoubleQuote(r) {
				p.lex.nextRune()
				for !p.lex.eof() {
					ch := p.lex.nextRune()
					if ch == '`' && !p.lex.eof() {
						p.lex.nextRune()
						continue
					}
					if isDoubleQuote(ch) {
						next, _ := p.lex.peekRune()
						if isDoubleQuote(next) {
							p.lex.nextRune()
							continue
						}
						break
					}
				}
				continue
			}
			p.lex.nextRune()
			if r == '[' {
				depth++
			} else if r == ']' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		if depth != 0 {
			return "", false
		}
	}

	if _, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		return "", false
	}
	kw, _, ok := p.peekKeyword()
	if ok && (kw == "param" || kw == "class" || kw == "enum") {
		return kw, true
	}
	return "", false
}

// parseLeadingAttributes parses zero or more `[Attr(...)]` / `[Attr]` attributes.
func (p *Parser) parseLeadingAttributes() []*Attribute {
	var attrs []*Attribute
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return attrs
		}
		if p.lex.eof() || p.lex.peekByte(0) != '[' {
			break
		}
		attr := p.parseAttribute()
		if attr == nil {
			return attrs
		}
		attrs = append(attrs, attr)
	}
	return attrs
}

// parseAttribute parses `[TypeName(posArg, Name = val, Flag)]` or `[TypeName]`.
func (p *Parser) parseAttribute() *Attribute {
	start := p.lex.curPos()
	if !p.enterDepth(start) {
		return nil
	}
	defer p.leaveDepth()

	p.lex.nextRune() // consume '['
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	typ := p.parseTypeSpec()
	if typ == nil || p.shouldAbort() {
		return nil
	}
	attr := &Attribute{
		StartPos: start,
		EndPos:   p.lex.curPos(),
		Type:     typ,
	}
	defer func() {
		attr.EndPos = p.lex.curPos()
	}()

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return attr
	}

	if p.lex.peekByte(0) == '(' {
		lparen := p.lex.curPos()
		p.lex.nextRune() // consume '('
		for !p.shouldAbort() {
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return attr
			}
			if p.lex.eof() {
				p.addError(lparen, p.lex.curPos(), "unterminated attribute argument list '('", true, false)
				return attr
			}
			if p.lex.peekByte(0) == ')' {
				p.lex.nextRune()
				break
			}

			// Check for named attribute argument (`Name = Value` or shorthand `Mandatory`).
			if na, ok := p.tryParseNamedAttrArg(); ok {
				if p.shouldAbort() {
					return attr
				}
				attr.NamedArgs = append(attr.NamedArgs, na)
			} else {
				arg := p.parseExprPrec(precLowest, false, ')')
				if arg == nil || p.shouldAbort() {
					return attr
				}
				attr.PosArgs = append(attr.PosArgs, arg)
			}

			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return attr
			}
			if p.lex.peekByte(0) == ',' {
				p.lex.nextRune()
				continue
			}
			if p.lex.peekByte(0) == ')' {
				p.lex.nextRune()
				break
			}
			p.addError(p.lex.curPos(), p.lex.curPos(), "expected ',' or ')' in attribute arguments", false, false)
			return attr
		}
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return attr
	}
	if p.lex.eof() || p.lex.peekByte(0) != ']' {
		p.addError(start, p.lex.curPos(), "missing closing ']' in attribute", true, false)
		return attr
	}
	p.lex.nextRune() // consume ']'
	attr.EndPos = p.lex.curPos()
	return attr
}

func (p *Parser) tryParseNamedAttrArg() (*NamedAttrArg, bool) {
	r0, _ := p.lex.peekRune()
	if !isMemberIdentStart(r0) {
		return nil, false
	}
	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	namePos := p.lex.curPos()
	startIdx := p.lex.pos
	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isMemberIdentChar(r) {
			p.lex.nextRune()
			continue
		}
		break
	}
	name := p.lex.src[startIdx:p.lex.pos]
	if _, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
		return nil, false
	}
	if p.lex.peekByte(0) == '=' {
		p.lex.nextRune() // consume '='
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil, true
		}
		val := p.parseExprPrec(precLowest, false, ')')
		return &NamedAttrArg{
			Name:    name,
			NamePos: namePos,
			Value:   val,
		}, true
	}
	// Shorthand boolean flag like `[Parameter(Mandatory)]`
	if p.lex.peekByte(0) == ',' || p.lex.peekByte(0) == ')' {
		return &NamedAttrArg{
			Name:    name,
			NamePos: namePos,
		}, true
	}
	p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
	return nil, false
}

// parseParamBlock parses `[Attrs]* param(...)`.
func (p *Parser) parseParamBlock(attrs []*Attribute, kwLen int) *ParamBlock {
	start := p.lex.curPos()
	if len(attrs) > 0 {
		start = attrs[0].StartPos
	}
	p.lex.advanceBytes(kwLen) // consume "param"
	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}
	params := p.parseParamList()
	return &ParamBlock{
		StartPos:   start,
		EndPos:     p.lex.curPos(),
		Attributes: attrs,
		Params:     params,
	}
}

// parseParamList parses `([Attr][Type]$Name = Default, ...)`.
func (p *Parser) parseParamList() []*Parameter {
	if p.lex.eof() || p.lex.peekByte(0) != '(' {
		pos := p.lex.curPos()
		p.addError(pos, pos, "expected '(' to start parameter list", true, false)
		return nil
	}
	lparen := p.lex.curPos()
	if !p.enterDepth(lparen) {
		return nil
	}
	defer p.leaveDepth()
	p.lex.nextRune() // consume '('

	var params []*Parameter
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return params
		}
		if p.lex.eof() {
			p.addError(lparen, p.lex.curPos(), "unterminated parameter list '('", true, false)
			return params
		}
		if p.lex.peekByte(0) == ')' {
			p.lex.nextRune()
			return params
		}

		param := p.parseParameter()
		if param == nil || p.shouldAbort() {
			return params
		}
		params = append(params, param)

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return params
		}
		if p.lex.peekByte(0) == ',' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == ')' {
			p.lex.nextRune()
			return params
		}
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected ',' or ')' in parameter list", false, false)
		return params
	}
	return params
}

func (p *Parser) parseParameter() *Parameter {
	start := p.lex.curPos()
	var attrs []*Attribute
	var typ *TypeExpr

	// Collect leading `[Attribute(...)]` and/or `[Type]` constraints before `$Name`.
	for !p.shouldAbort() && p.lex.peekByte(0) == '[' {
		attr := p.parseAttribute()
		if attr == nil {
			return nil
		}
		attrs = append(attrs, attr)
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return nil
		}
	}

	if p.shouldAbort() {
		return nil
	}

	// If the last bracketed item had no `(...)` args, treat it as the parameter's type constraint.
	if len(attrs) > 0 {
		last := attrs[len(attrs)-1]
		if len(last.PosArgs) == 0 && len(last.NamedArgs) == 0 &&
			last.EndPos.Offset >= last.StartPos.Offset && int(last.EndPos.Offset) <= len(p.lex.src) &&
			!strings.Contains(p.lex.src[last.StartPos.Offset:last.EndPos.Offset], "(") {
			typ = last.Type
			typ.StartPos = last.StartPos
			typ.EndPos = last.EndPos
			typ.Raw = p.lex.src[last.StartPos.Offset:last.EndPos.Offset]
			attrs = attrs[:len(attrs)-1]
		}
	}

	if !p.lex.canStartVariable() {
		p.addError(p.lex.curPos(), p.lex.curPos(), "expected parameter variable '$Name'", false, false)
		return nil
	}
	v, errPos, errMsg := p.lex.scanVariable(false)
	if errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return nil
	}

	param := &Parameter{
		StartPos:   start,
		Attributes: attrs,
		Type:       typ,
		Name:       v,
		EndPos:     v.EndPos,
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return param
	}
	if p.lex.peekByte(0) == '=' {
		p.lex.nextRune() // consume '='
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return param
		}
		def := p.parseExprPrec(precLowest, false, ')')
		if def != nil {
			param.Default = def
			param.EndPos = def.End()
		}
	}
	return param
}

// peekNamedBlock checks whether l.pos starts a PowerShell named block
// (`dynamicparam`, `begin`, `process`, `end`, or PS 7.3+ `clean`) followed by `{`.
func (p *Parser) peekNamedBlock() (NamedBlockKind, int, bool) {
	kw, kwLen, ok := p.peekKeyword()
	if !ok {
		return BlockImplicit, 0, false
	}
	var kind NamedBlockKind
	switch kw {
	case "dynamicparam":
		kind = BlockDynamicParam
	case "begin":
		kind = BlockBegin
	case "process":
		kind = BlockProcess
	case "end":
		kind = BlockEnd
	case "clean":
		if !p.lang.supportsPS73() {
			return BlockImplicit, 0, false
		}
		kind = BlockClean
	default:
		return BlockImplicit, 0, false
	}

	savePos, saveLine, saveCol := p.lex.pos, p.lex.line, p.lex.col
	p.lex.advanceBytes(kwLen)
	_, errMsg := p.lex.skipWhitespaceAndNewlines()
	hasBrace := errMsg == "" && p.lex.peekByte(0) == '{'
	p.lex.pos, p.lex.line, p.lex.col = savePos, saveLine, saveCol
	if !hasBrace {
		return BlockImplicit, 0, false
	}
	return kind, kwLen, true
}

func (p *Parser) parseNamedBlock(kind NamedBlockKind, kwLen int) *NamedBlock {
	namePos := p.lex.curPos()
	p.lex.advanceBytes(kwLen)
	body := p.parseStmtBlock()
	if body == nil {
		return nil
	}
	return &NamedBlock{
		Kind:    kind,
		NamePos: namePos,
		LBrace:  body.LBrace,
		Traps:   body.Traps,
		Stmts:   body.Stmts,
		RBrace:  body.RBrace,
	}
}

// parseTypeDef parses `class Name [: Base1, Base2] { ... }` or `enum Name [: Base] { ... }`.
func (p *Parser) parseTypeDef(attrs []*Attribute, kind TypeDefKind, kwLen int) *TypeDef {
	start := p.lex.curPos()
	if len(attrs) > 0 {
		start = attrs[0].StartPos
	}
	p.lex.advanceBytes(kwLen)
	td := &TypeDef{
		StartPos:   start,
		Kind:       kind,
		Attributes: attrs,
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return td
	}
	nameStart := p.lex.pos
	for !p.lex.eof() {
		r, _ := p.lex.peekRune()
		if isMemberIdentChar(r) {
			p.lex.nextRune()
			continue
		}
		break
	}
	td.Name = p.lex.src[nameStart:p.lex.pos]
	if td.Name == "" {
		p.addError(start, p.lex.curPos(), fmt.Sprintf("expected name after '%s'", kind), false, false)
		return td
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return td
	}

	// Optional inheritance / enum underlying type: `: Base1, Base2`
	if p.lex.peekByte(0) == ':' {
		p.lex.nextRune()
		for !p.shouldAbort() {
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return td
			}
			bt := p.parseTypeSpec()
			if bt == nil {
				return td
			}
			td.BaseTypes = append(td.BaseTypes, bt)
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return td
			}
			if p.lex.peekByte(0) == ',' {
				p.lex.nextRune()
				continue
			}
			break
		}
	}

	if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
		p.addError(errPos, p.lex.curPos(), errMsg, true, false)
		return td
	}
	if p.lex.eof() || p.lex.peekByte(0) != '{' {
		p.addError(start, p.lex.curPos(), fmt.Sprintf("expected '{' for %s %q body", kind, td.Name), true, false)
		return td
	}
	lbrace := p.lex.curPos()
	if !p.enterDepth(lbrace) {
		return td
	}
	defer p.leaveDepth()
	p.lex.nextRune() // consume '{'

	if kind == TypeEnum {
		p.parseEnumMembers(td, lbrace)
	} else {
		p.parseClassMembers(td, lbrace)
	}

	td.EndPos = p.lex.curPos()
	return td
}

func (p *Parser) parseEnumMembers(td *TypeDef, lbrace Pos) {
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return
		}
		if p.lex.eof() {
			p.addError(lbrace, p.lex.curPos(), fmt.Sprintf("unterminated enum %q '{'", td.Name), true, false)
			return
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == '}' {
			p.lex.nextRune()
			return
		}

		mStart := p.lex.curPos()
		nameStart := p.lex.pos
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isMemberIdentChar(r) {
				p.lex.nextRune()
				continue
			}
			break
		}
		name := p.lex.src[nameStart:p.lex.pos]
		if name == "" {
			p.addError(mStart, p.lex.curPos(), "expected enum member name", false, false)
			return
		}
		m := &MemberDef{
			StartPos: mStart,
			Kind:     MemberEnumValue,
			Name:     name,
			EndPos:   p.lex.curPos(),
		}
		if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return
		}
		if p.lex.peekByte(0) == '=' {
			p.lex.nextRune()
			if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
			m.Init = p.parseExpr('}')
			if m.Init != nil {
				m.EndPos = m.Init.End()
			}
		}
		td.Members = append(td.Members, m)
	}
}

func (p *Parser) parseClassMembers(td *TypeDef, lbrace Pos) {
	for !p.shouldAbort() {
		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return
		}
		if p.lex.eof() {
			p.addError(lbrace, p.lex.curPos(), fmt.Sprintf("unterminated class %q '{'", td.Name), true, false)
			return
		}
		if p.lex.peekByte(0) == ';' {
			p.lex.nextRune()
			continue
		}
		if p.lex.peekByte(0) == '}' {
			p.lex.nextRune()
			return
		}

		mStart := p.lex.curPos()
		m := &MemberDef{StartPos: mStart}

		// Attributes, modifiers (`static`, `hidden`), and optional `[Type]` before member name / `$prop`.
		var bracketed []*Attribute
		for !p.shouldAbort() {
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
			if p.lex.peekByte(0) == '[' {
				a := p.parseAttribute()
				if a == nil {
					return
				}
				bracketed = append(bracketed, a)
				continue
			}
			kw, kwLen, ok := p.peekKeyword()
			if ok && kw == "static" {
				m.Static = true
				p.lex.advanceBytes(kwLen)
				continue
			}
			if ok && kw == "hidden" {
				m.Hidden = true
				p.lex.advanceBytes(kwLen)
				continue
			}
			break
		}

		if p.shouldAbort() {
			return
		}

		if len(bracketed) > 0 {
			last := bracketed[len(bracketed)-1]
			if len(last.PosArgs) == 0 && len(last.NamedArgs) == 0 &&
				last.EndPos.Offset >= last.StartPos.Offset && int(last.EndPos.Offset) <= len(p.lex.src) &&
				!strings.Contains(p.lex.src[last.StartPos.Offset:last.EndPos.Offset], "(") {
				m.Type = last.Type
				m.Type.StartPos = last.StartPos
				m.Type.EndPos = last.EndPos
				m.Type.Raw = p.lex.src[last.StartPos.Offset:last.EndPos.Offset]
				bracketed = bracketed[:len(bracketed)-1]
			}
			m.Attributes = bracketed
		}

		// Property: `$PropName [= InitExpr]`
		if p.lex.canStartVariable() {
			v, errPos, errMsg := p.lex.scanVariable(false)
			if errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
			m.Kind = MemberProperty
			m.Name = v.Name
			m.EndPos = v.EndPos

			if _, errPos, errMsg := p.lex.skipHorizontalSpace(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
			if p.lex.peekByte(0) == '=' {
				p.lex.nextRune()
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return
				}
				m.Init = p.parseExpr('}')
				if m.Init != nil {
					m.EndPos = m.Init.End()
				}
			}
			td.Members = append(td.Members, m)
			continue
		}

		// Method or constructor: `Name(params) [: base(args)] { body }`
		nameStart := p.lex.pos
		for !p.lex.eof() {
			r, _ := p.lex.peekRune()
			if isMemberIdentChar(r) {
				p.lex.nextRune()
				continue
			}
			break
		}
		m.Name = p.lex.src[nameStart:p.lex.pos]
		if m.Name == "" {
			p.addError(mStart, p.lex.curPos(), "expected class property or method name", false, false)
			return
		}
		if strings.EqualFold(m.Name, td.Name) && m.Type == nil {
			m.Kind = MemberConstructor
		} else {
			m.Kind = MemberMethod
		}

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return
		}
		m.Params = p.parseParamList()
		if p.shouldAbort() {
			return
		}

		if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
			p.addError(errPos, p.lex.curPos(), errMsg, true, false)
			return
		}

		// Optional constructor base call: `: base(args)`
		if m.Kind == MemberConstructor && p.lex.peekByte(0) == ':' {
			p.lex.nextRune()
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
			if kw, l, ok := p.peekKeyword(); ok && kw == "base" {
				p.lex.advanceBytes(l)
				if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
					p.addError(errPos, p.lex.curPos(), errMsg, true, false)
					return
				}
				if p.lex.peekByte(0) == '(' {
					lp := p.lex.curPos()
					p.lex.nextRune()
					_, _, ok := p.parseCallArgs(lp)
					if !ok {
						return
					}
				}
			}
			if errPos, errMsg := p.lex.skipWhitespaceAndNewlines(); errMsg != "" {
				p.addError(errPos, p.lex.curPos(), errMsg, true, false)
				return
			}
		}

		if p.lex.eof() || p.lex.peekByte(0) != '{' {
			p.addError(mStart, p.lex.curPos(), fmt.Sprintf("expected '{' for method %q body", m.Name), true, false)
			return
		}
		mbLBrace := p.lex.curPos()
		if !p.enterDepth(mbLBrace) {
			return
		}
		p.lex.nextRune() // consume '{'
		m.Body = p.parseScriptBlock('}')
		p.leaveDepth()
		if p.shouldAbort() {
			return
		}
		if p.lex.eof() || p.lex.peekByte(0) != '}' {
			p.addError(mbLBrace, p.lex.curPos(), fmt.Sprintf("unterminated method %q body '{'", m.Name), true, false)
			return
		}
		p.lex.nextRune() // consume '}'
		m.EndPos = p.lex.curPos()
		td.Members = append(td.Members, m)
	}
}

package syntax

import (
	"strings"
	"unicode/utf8"
)

var (
	varNameASCII           [256]bool
	paramNameStartASCII    [256]bool
	memberIdentASCII       [256]bool
	bareWordStopRedirASCII [256]bool
	bareWordStopCmdASCII   [256]bool
)

func init() {
	for b := 0; b < 128; b++ {
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' {
			varNameASCII[b] = true
			paramNameStartASCII[b] = true
			memberIdentASCII[b] = true
		} else if b >= '0' && b <= '9' {
			varNameASCII[b] = true
			memberIdentASCII[b] = true
		} else if b == '?' {
			varNameASCII[b] = true
			paramNameStartASCII[b] = true
		}
	}

	stopCommon := []byte{' ', '\t', '\v', '\f', '\r', '\n', ';', '|', '&', '(', ')', '{', '}', ',', '\'', '"', '$', '`'}
	for _, b := range stopCommon {
		bareWordStopRedirASCII[b] = true
		bareWordStopCmdASCII[b] = true
	}
	bareWordStopRedirASCII['>'] = true

	// Mark all non-ASCII bytes as stop bytes so ASCII loops break cleanly into UTF-8 decoding.
	for b := 128; b < 256; b++ {
		bareWordStopRedirASCII[b] = true
		bareWordStopCmdASCII[b] = true
	}
}

type lexer struct {
	src          string
	pos          int
	line         uint32
	col          uint32
	lang         LangVariant
	keepComments bool
	comments     []*Comment
	arena        *nodeArena
}

func (l *lexer) reset(src string, lang LangVariant, keepComments bool, arena *nodeArena) {
	l.src = src
	l.pos = 0
	l.line = 1
	l.col = 1
	l.lang = lang
	l.keepComments = keepComments
	l.comments = nil
	l.arena = arena
	// Strip UTF-8 BOM if present at start of input.
	if len(src) >= 3 && src[0] == 0xef && src[1] == 0xbb && src[2] == 0xbf {
		l.pos = 3
	}
}

func (l *lexer) curPos() Pos {
	return Pos{
		Offset: uint32(l.pos),
		Line:   l.line,
		Col:    l.col,
	}
}

func (l *lexer) eof() bool {
	return l.pos >= len(l.src)
}

func (l *lexer) peekByte(offset int) byte {
	idx := l.pos + offset
	if idx < 0 || idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *lexer) peekRune() (rune, int) {
	if l.pos >= len(l.src) {
		return 0, 0
	}
	b := l.src[l.pos]
	if b < utf8.RuneSelf {
		return rune(b), 1
	}
	return utf8.DecodeRuneInString(l.src[l.pos:])
}

func (l *lexer) peekRuneAt(offset int) (rune, int) {
	idx := l.pos + offset
	if idx < 0 || idx >= len(l.src) {
		return 0, 0
	}
	b := l.src[idx]
	if b < utf8.RuneSelf {
		return rune(b), 1
	}
	return utf8.DecodeRuneInString(l.src[idx:])
}

func (l *lexer) nextRune() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	b := l.src[l.pos]
	if b < utf8.RuneSelf {
		if b == '\r' {
			l.pos++
			if l.pos < len(l.src) && l.src[l.pos] == '\n' {
				l.pos++
			}
			l.line++
			l.col = 1
			return '\n'
		}
		if b == '\n' {
			l.pos++
			l.line++
			l.col = 1
			return '\n'
		}
		l.pos++
		l.col++
		return rune(b)
	}
	r, w := utf8.DecodeRuneInString(l.src[l.pos:])
	l.pos += w
	l.col++
	return r
}

func (l *lexer) advanceBytes(n int) {
	for n > 0 && l.pos < len(l.src) {
		start := l.pos
		l.nextRune()
		n -= l.pos - start
	}
}

// skipHorizontalSpace skips horizontal whitespace, inline block comments (<# ... #>),
// and backtick line continuations (` followed immediately by \n or \r\n).
// It reports whether at least one separator was skipped and returns any error from
// an unterminated block comment.
func (l *lexer) skipHorizontalSpace() (skipped bool, errPos Pos, errMsg string) {
	src := l.src
	n := len(src)
	if l.pos >= n {
		return false, Pos{}, ""
	}
	// Fast early exit when already positioned on an ordinary ASCII non-space byte.
	b0 := src[l.pos]
	if b0 != ' ' && b0 != '\t' && b0 != '`' && b0 != '<' && b0 != '\v' && b0 != '\f' && b0 < utf8.RuneSelf {
		return false, Pos{}, ""
	}
	for l.pos < n {
		// Fast path for ASCII spaces and tabs.
		pos := l.pos
		for pos < n {
			b := src[pos]
			if b == ' ' || b == '\t' {
				pos++
				continue
			}
			break
		}
		if pos > l.pos {
			l.col += uint32(pos - l.pos)
			l.pos = pos
			skipped = true
			if pos >= n {
				break
			}
		}

		b := src[l.pos]
		if b < utf8.RuneSelf {
			if b == '\v' || b == '\f' {
				l.pos++
				l.col++
				skipped = true
				continue
			}
			// Backtick line continuation: backtick immediately followed by newline.
			if b == '`' && l.isLineContinuationAt(l.pos) {
				l.pos++
				l.col++
				l.nextRune() // consume '\r\n' or '\n'
				skipped = true
				continue
			}
			// Inline block comment <# ... #>
			if b == '<' && l.pos+1 < n && src[l.pos+1] == '#' {
				start := l.curPos()
				if err := l.scanBlockComment(); err != "" {
					return skipped, start, err
				}
				skipped = true
				continue
			}
			break
		}

		r, w := utf8.DecodeRuneInString(src[l.pos:])
		if isHorizontalSpace(r) {
			l.pos += w
			l.col++
			skipped = true
			continue
		}
		break
	}
	return skipped, Pos{}, ""
}

func (l *lexer) isLineContinuationAt(idx int) bool {
	if idx+1 >= len(l.src) || l.src[idx] != '`' {
		return false
	}
	next := l.src[idx+1]
	return next == '\n' || next == '\r'
}

func (l *lexer) scanLineComment() {
	start := l.curPos()
	startIdx := l.pos
	src := l.src
	n := len(src)
	for l.pos < n {
		b := src[l.pos]
		if b == '\n' || b == '\r' {
			break
		}
		if b < utf8.RuneSelf {
			l.pos++
			l.col++
		} else {
			_, w := utf8.DecodeRuneInString(src[l.pos:])
			l.pos += w
			l.col++
		}
	}
	if l.keepComments {
		l.comments = append(l.comments, &Comment{
			StartPos: start,
			EndPos:   l.curPos(),
			Text:     src[startIdx:l.pos],
			Block:    false,
		})
	}
}

func (l *lexer) scanBlockComment() string {
	start := l.curPos()
	startIdx := l.pos
	l.pos += 2 // '<#'
	l.col += 2
	src := l.src
	idx := strings.Index(src[l.pos:], "#>")
	if idx < 0 {
		l.pos = len(src)
		return "unterminated block comment '<#'"
	}
	end := l.pos + idx + 2
	// Update line/col across the comment body.
	for i := l.pos; i < end; {
		b := src[i]
		if b < utf8.RuneSelf {
			if b == '\r' {
				i++
				if i < end && src[i] == '\n' {
					i++
				}
				l.line++
				l.col = 1
				continue
			}
			if b == '\n' {
				i++
				l.line++
				l.col = 1
				continue
			}
			i++
			l.col++
		} else {
			_, w := utf8.DecodeRuneInString(src[i:end])
			i += w
			l.col++
		}
	}
	l.pos = end
	if l.keepComments {
		l.comments = append(l.comments, &Comment{
			StartPos: start,
			EndPos:   l.curPos(),
			Text:     src[startIdx:l.pos],
			Block:    true,
		})
	}
	return ""
}

// skipWhitespaceAndNewlines skips horizontal whitespace, comments, backtick continuations,
// and blank lines.
func (l *lexer) skipWhitespaceAndNewlines() (Pos, string) {
	src := l.src
	n := len(src)
	for l.pos < n {
		_, errPos, errMsg := l.skipHorizontalSpace()
		if errMsg != "" {
			return errPos, errMsg
		}
		if l.pos >= n {
			break
		}
		b := src[l.pos]
		if b == '#' {
			l.scanLineComment()
			continue
		}
		if b == '\n' || b == '\r' {
			l.nextRune()
			continue
		}
		break
	}
	return Pos{}, ""
}

// scanSingleString scans a single-quoted string literal ('...'), including smart single quotes.
// Uses a zero-allocation substring fast path when the string has no doubled quotes or CRs.
func (l *lexer) scanSingleString() (*StringLit, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	l.nextRune() // consume opening single quote
	contentStart := l.pos

	src := l.src
	n := len(src)

	// Fast path for ASCII single-quoted strings without '' escapes or \r.
	pos := l.pos
	for pos < n {
		b := src[pos]
		if b == '\'' {
			l.col += uint32(pos - l.pos)
			l.pos = pos
			// Check for doubled '' escape or smart quote escape.
			if pos+1 < n {
				nb := src[pos+1]
				if nb == '\'' || nb >= utf8.RuneSelf {
					break
				}
			}
			l.pos++
			l.col++
			lit := l.arena.newStringLit()
			*lit = StringLit{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      src[startIdx:l.pos],
				Value:    src[contentStart:pos],
				Kind:     StringSingle,
			}
			return lit, Pos{}, ""
		}
		if b == '\n' || b == '\r' || b >= utf8.RuneSelf {
			l.col += uint32(pos - l.pos)
			l.pos = pos
			break
		}
		pos++
	}
	if pos >= n {
		l.col += uint32(pos - l.pos)
		l.pos = pos
		return nil, start, "unterminated single-quoted string"
	}

	// Slow path: multiline, non-ASCII, smart quotes, or '' escape.
	var val strings.Builder
	if l.pos > contentStart {
		val.WriteString(src[contentStart:l.pos])
	}
	for l.pos < n {
		r := l.nextRune()
		if isSingleQuote(r) {
			next, _ := l.peekRune()
			if isSingleQuote(next) {
				l.nextRune()
				val.WriteRune(r)
				continue
			}
			lit := l.arena.newStringLit()
			*lit = StringLit{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      src[startIdx:l.pos],
				Value:    val.String(),
				Kind:     StringSingle,
			}
			return lit, Pos{}, ""
		}
		val.WriteRune(r)
	}
	return nil, start, "unterminated single-quoted string"
}

// scanHereSingleString scans a single-quoted here-string (@'\n...\n'@).
func (l *lexer) scanHereSingleString() (*StringLit, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	l.nextRune() // '@'
	l.nextRune() // '\'' (or smart single quote)

	// Opening delimiter must be followed only by horizontal whitespace then newline.
	for !l.eof() {
		r, _ := l.peekRune()
		if isHorizontalSpace(r) {
			l.nextRune()
			continue
		}
		break
	}
	if l.eof() {
		return nil, start, "unterminated single-quoted here-string"
	}
	r, _ := l.peekRune()
	if !isNewline(r) {
		return nil, l.curPos(), "unexpected characters after here-string opening delimiter"
	}
	l.nextRune() // consume newline after opening delimiter

	var val strings.Builder
	firstLine := true
	for !l.eof() {
		if l.col == 1 {
			r0, w0 := l.peekRune()
			if isSingleQuote(r0) && l.peekByte(w0) == '@' {
				l.nextRune() // closing quote
				l.nextRune() // '@'
				lit := l.arena.newStringLit()
				*lit = StringLit{
					StartPos: start,
					EndPos:   l.curPos(),
					Raw:      l.src[startIdx:l.pos],
					Value:    val.String(),
					Kind:     StringHereSingle,
				}
				return lit, Pos{}, ""
			}
		}
		if !firstLine {
			val.WriteByte('\n')
		}
		firstLine = false
		lineStart := l.pos
		for !l.eof() {
			r, _ := l.peekRune()
			if isNewline(r) {
				val.WriteString(l.src[lineStart:l.pos])
				l.nextRune()
				goto nextLine
			}
			l.nextRune()
		}
		val.WriteString(l.src[lineStart:l.pos])
	nextLine:
	}
	return nil, start, "unterminated single-quoted here-string"
}

// scanVariable scans a variable ($x, $env:PATH, ${name}, $?, $$, $^, $:abc, @splat).
// Assumes the lexer is currently positioned on '$' or '@'.
func (l *lexer) scanVariable(splat bool) (*VariableExpr, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	src := l.src
	n := len(src)
	l.pos++ // consume '$' or '@'
	l.col++

	if !splat && l.pos < n && src[l.pos] == '{' {
		l.pos++
		l.col++
		var content strings.Builder
		closed := false
		for l.pos < n {
			r := l.nextRune()
			if r == '`' && l.pos < n {
				if l.lang.supportsPS6() && src[l.pos] == 'u' && l.pos+1 < n && src[l.pos+1] == '{' {
					l.pos += 2
					l.col += 2
					hexStart := l.pos
					for l.pos < n && src[l.pos] != '}' && src[l.pos] != '\n' && src[l.pos] != '\r' {
						l.nextRune()
					}
					if l.pos >= n || src[l.pos] != '}' {
						return nil, start, "unterminated Unicode escape sequence in braced variable"
					}
					hexDigits := src[hexStart:l.pos]
					l.pos++
					l.col++
					decoded, errMsg := unescapePowerShellString("`u{"+hexDigits+"}", l.lang, true)
					if errMsg != "" {
						return nil, start, errMsg
					}
					content.WriteString(decoded)
					continue
				}
				content.WriteRune(l.nextRune())
				continue
			}
			if r == '}' {
				closed = true
				break
			}
			content.WriteRune(r)
		}
		if !closed {
			return nil, start, "unterminated braced variable '${'"
		}
		full := content.String()
		scope, name := splitVarScope(full)
		v := l.arena.newVariable()
		*v = VariableExpr{
			StartPos: start,
			EndPos:   l.curPos(),
			Raw:      src[startIdx:l.pos],
			Scope:    scope,
			Name:     name,
			Braced:   true,
			Splat:    false,
		}
		return v, Pos{}, ""
	}

	// Single-char automatic variables $$, $^, or drive-less leading colon variable `$:abc`.
	if !splat && l.pos < n {
		b0 := src[l.pos]
		if b0 == '$' || b0 == '^' {
			l.pos++
			l.col++
			v := l.arena.newVariable()
			*v = VariableExpr{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      src[startIdx:l.pos],
				Name:     src[l.pos-1 : l.pos],
			}
			return v, Pos{}, ""
		}
		if b0 == ':' {
			next, _ := l.peekRuneAt(1)
			if isVarNameChar(next) {
				l.pos++
				l.col++
				partStart := l.pos
				l.scanVarNameRun()
				v := l.arena.newVariable()
				*v = VariableExpr{
					StartPos: start,
					EndPos:   l.curPos(),
					Raw:      src[startIdx:l.pos],
					Name:     src[partStart:l.pos],
				}
				return v, Pos{}, ""
			}
		}
	}

	nameStart := l.pos
	l.scanVarNameRun()
	firstPart := src[nameStart:l.pos]
	if firstPart == "" {
		return nil, start, "expected variable name"
	}

	// Optional drive/scope qualifier: $scope:name (only if followed by valid var char).
	scope := ""
	name := firstPart
	if l.pos < n && src[l.pos] == ':' {
		next, _ := l.peekRuneAt(1)
		if isVarNameChar(next) {
			l.pos++
			l.col++
			part2Start := l.pos
			l.scanVarNameRun()
			scope = firstPart
			name = src[part2Start:l.pos]
		}
	}

	v := l.arena.newVariable()
	*v = VariableExpr{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      src[startIdx:l.pos],
		Scope:    scope,
		Name:     name,
		Splat:    splat,
	}
	return v, Pos{}, ""
}

func (l *lexer) scanVarNameRun() {
	src := l.src
	n := len(src)
	pos := l.pos
	for pos < n {
		b := src[pos]
		if varNameASCII[b] {
			pos++
			continue
		}
		if b < utf8.RuneSelf {
			break
		}
		l.col += uint32(pos - l.pos)
		l.pos = pos
		r, w := utf8.DecodeRuneInString(src[l.pos:])
		if !isVarNameChar(r) {
			return
		}
		l.pos += w
		l.col++
		pos = l.pos
	}
	l.col += uint32(pos - l.pos)
	l.pos = pos
}

func splitVarScope(full string) (scope, name string) {
	if idx := strings.IndexByte(full, ':'); idx > 0 && idx+1 < len(full) {
		return full[:idx], full[idx+1:]
	}
	return "", full
}

// canStartVariable reports whether the bytes starting at l.pos form a PowerShell variable
// (rather than a lone '$' literal or '$(' subexpression).
func (l *lexer) canStartVariable() bool {
	if l.pos+1 >= len(l.src) || l.src[l.pos] != '$' {
		return false
	}
	b1 := l.src[l.pos+1]
	if varNameASCII[b1] || b1 == '{' || b1 == '$' || b1 == '^' {
		return true
	}
	if b1 == '(' {
		return false
	}
	if b1 == ':' {
		r2, _ := l.peekRuneAt(2)
		return isVarNameChar(r2)
	}
	if b1 < utf8.RuneSelf {
		return false
	}
	r1, _ := utf8.DecodeRuneInString(l.src[l.pos+1:])
	return isVarNameChar(r1)
}

// canStartSplatVariable reports whether l.pos begins a splatted variable (@name).
func (l *lexer) canStartSplatVariable() bool {
	if l.pos+1 >= len(l.src) || l.src[l.pos] != '@' {
		return false
	}
	b1 := l.src[l.pos+1]
	if varNameASCII[b1] {
		return true
	}
	if b1 < utf8.RuneSelf {
		return false
	}
	r1, _ := utf8.DecodeRuneInString(l.src[l.pos+1:])
	if isSingleQuote(r1) || isDoubleQuote(r1) {
		return false
	}
	return isVarNameChar(r1)
}

// startsNumberLiteral reports whether l.pos starts a valid PowerShell numeric literal
// followed by an expression boundary (rather than a digit-prefixed command name such as `7z.exe` or `2?3:4`).
func (l *lexer) startsNumberLiteral() bool {
	if l.pos >= len(l.src) {
		return false
	}
	b0, b1 := l.src[l.pos], l.peekByte(1)
	if !isASCIIDigit(b0) && !(b0 == '.' && isASCIIDigit(b1)) {
		return false
	}
	savePos, saveLine, saveCol := l.pos, l.line, l.col
	defer func() {
		l.pos, l.line, l.col = savePos, saveLine, saveCol
	}()

	lit, ok := l.scanNumberChecked(false)
	if !ok || lit == nil {
		return false
	}

	if l.pos >= len(l.src) {
		return true
	}
	r, _ := l.peekRune()
	if isHorizontalSpace(r) || isNewline(r) {
		return true
	}
	switch r {
	case ';', '|', '&', ')', '}', ']', ',', '+', '*', '/', '%', '>', '=', '.':
		return true
	}
	if isDash(r) {
		return true
	}
	return false
}

func isValidNumberSuffix(s string, hasDot bool, lang LangVariant) bool {
	if s == "" {
		return true
	}
	for _, mult := range []string{"kb", "mb", "gb", "tb", "pb"} {
		if strings.HasSuffix(s, mult) {
			s = s[:len(s)-len(mult)]
			break
		}
	}
	switch s {
	case "", "l", "d":
		return true
	case "u", "ul", "us", "uy", "s", "y", "n":
		return lang.supportsPS7()
	default:
		return false
	}
}

// scanNumberChecked scans a PowerShell numeric literal and validates its suffix for l.lang.
// When allocate is false (used by startsNumberLiteral lookahead), it avoids arena allocation.
func (l *lexer) scanNumberChecked(allocate bool) (*NumberLit, bool) {
	start := l.curPos()
	startIdx := l.pos
	src := l.src
	n := len(src)
	isHex := false
	isBin := false
	hasDot := false

	if l.pos+1 < n && src[l.pos] == '0' && (src[l.pos+1] == 'x' || src[l.pos+1] == 'X') {
		isHex = true
		l.pos += 2
		l.col += 2
		for l.pos < n && (isASCIIHexDigit(src[l.pos]) || (l.lang.supportsPS7() && src[l.pos] == '_')) {
			l.pos++
			l.col++
		}
	} else if l.lang.supportsPS7() && l.pos+1 < n && src[l.pos] == '0' && (src[l.pos+1] == 'b' || src[l.pos+1] == 'B') {
		isBin = true
		l.pos += 2
		l.col += 2
		for l.pos < n && (src[l.pos] == '0' || src[l.pos] == '1' || src[l.pos] == '_') {
			l.pos++
			l.col++
		}
	} else if l.pos+1 < n && src[l.pos] == '.' && isASCIIDigit(src[l.pos+1]) {
		hasDot = true
		l.pos++
		l.col++
		for l.pos < n && (isASCIIDigit(src[l.pos]) || (l.lang.supportsPS7() && src[l.pos] == '_')) {
			l.pos++
			l.col++
		}
		l.scanExponent()
	} else {
		for l.pos < n && (isASCIIDigit(src[l.pos]) || (l.lang.supportsPS7() && src[l.pos] == '_')) {
			l.pos++
			l.col++
		}
		if l.pos+1 < n && src[l.pos] == '.' && isASCIIDigit(src[l.pos+1]) {
			hasDot = true
			l.pos++
			l.col++
			for l.pos < n && (isASCIIDigit(src[l.pos]) || (l.lang.supportsPS7() && src[l.pos] == '_')) {
				l.pos++
				l.col++
			}
		}
		l.scanExponent()
	}

	suffixStart := l.pos
	for l.pos < n {
		b := src[l.pos]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			l.pos++
			l.col++
			continue
		}
		break
	}
	suffix := src[suffixStart:l.pos]
	valid := true
	if suffix != "" {
		valid = isValidNumberSuffix(strings.ToLower(suffix), hasDot, l.lang)
	}
	if !isHex && !isBin && (suffix == "b" || suffix == "B") {
		valid = false
	}

	if !allocate {
		if valid {
			return &NumberLit{}, true
		}
		return nil, false
	}

	lit := l.arena.newNumberLit()
	*lit = NumberLit{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      src[startIdx:l.pos],
	}
	return lit, valid
}

func (l *lexer) scanExponent() {
	src := l.src
	n := len(src)
	if l.pos >= n || (src[l.pos] != 'e' && src[l.pos] != 'E') {
		return
	}
	signOff := 1
	if l.pos+1 < n && (src[l.pos+1] == '+' || src[l.pos+1] == '-') {
		signOff = 2
	}
	if l.pos+signOff < n && isASCIIDigit(src[l.pos+signOff]) {
		l.pos += signOff
		l.col += uint32(signOff)
		for l.pos < n && isASCIIDigit(src[l.pos]) {
			l.pos++
			l.col++
		}
	}
}

// isRedirectionStart reports whether l.pos begins a PowerShell redirection operator
// (>, >>, [1-6]>, [1-6]>>, [1-6]>&N, *>, *>>, *>&N).
func (l *lexer) isRedirectionStart() bool {
	if l.pos >= len(l.src) {
		return false
	}
	b0 := l.src[l.pos]
	if b0 == '>' {
		return true
	}
	if (b0 >= '1' && b0 <= '6') || b0 == '*' {
		return l.pos+1 < len(l.src) && l.src[l.pos+1] == '>'
	}
	return false
}

// scanRedirOperator consumes a redirection operator and returns its parsed metadata.
func (l *lexer) scanRedirOperator() (start Pos, end Pos, stream RedirStream, appendMode bool, mergeTarget RedirStream, errMsg string) {
	start = l.curPos()
	b0 := l.peekByte(0)
	explicitStream := false
	switch b0 {
	case '>':
		stream = RedirOutput
	case '*':
		stream = RedirAll
		explicitStream = true
		l.pos++
		l.col++
	case '1':
		stream = RedirOutput
		explicitStream = true
		l.pos++
		l.col++
	case '2':
		stream = RedirError
		explicitStream = true
		l.pos++
		l.col++
	case '3':
		stream = RedirWarning
		explicitStream = true
		l.pos++
		l.col++
	case '4':
		stream = RedirVerbose
		explicitStream = true
		l.pos++
		l.col++
	case '5':
		stream = RedirDebug
		explicitStream = true
		l.pos++
		l.col++
	case '6':
		stream = RedirInfo
		explicitStream = true
		l.pos++
		l.col++
	default:
		return start, l.curPos(), RedirNone, false, RedirNone, "expected redirection operator"
	}

	// Consume '>'
	l.pos++
	l.col++

	if l.peekByte(0) == '>' {
		l.pos++
		l.col++
		return start, l.curPos(), stream, true, RedirNone, ""
	}

	if l.peekByte(0) == '&' {
		if !explicitStream {
			return start, l.curPos(), stream, false, RedirNone, "missing file specification after '>'"
		}
		l.pos++
		l.col++
		targetDigit := l.peekByte(0)
		if targetDigit < '1' || targetDigit > '6' {
			return start, l.curPos(), stream, false, RedirNone, "expected stream number after '>&'"
		}
		l.pos++
		l.col++
		if targetDigit != '1' || stream == RedirOutput {
			return start, l.curPos(), stream, false, RedirNone, "merging redirection is only supported into stream 1 from streams 2-6 or '*'"
		}
		return start, l.curPos(), stream, false, RedirOutput, ""
	}

	return start, l.curPos(), stream, false, RedirNone, ""
}

// isCommandDelimiter reports whether rune r terminates a bareword segment in command mode.
func isCommandDelimiter(r rune, allowRedir bool) bool {
	if r == 0 || isHorizontalSpace(r) || isNewline(r) {
		return true
	}
	switch r {
	case ';', '|', '&', '(', ')', '{', '}', ',':
		return true
	case '>':
		return allowRedir
	}
	if isSingleQuote(r) || isDoubleQuote(r) {
		return true
	}
	return false
}

// scanBareWord scans one unquoted bareword fragment in command mode.
// Uses a zero-allocation ASCII lookup fast path whenever there are no backticks.
func (l *lexer) scanBareWord(allowRedir bool) (*BareWord, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	src := l.src
	n := len(src)

	stop := &bareWordStopCmdASCII
	if allowRedir {
		stop = &bareWordStopRedirASCII
	}

	// Fast path: scan contiguous ASCII non-stop bytes with zero allocations.
	pos := l.pos
	for pos < n && !stop[src[pos]] {
		pos++
	}
	if pos > l.pos {
		l.col += uint32(pos - l.pos)
		l.pos = pos
	}

	// If we stopped at EOF or a plain ASCII command delimiter (not '`' and not non-ASCII and not literal '$'),
	// return immediately with zero strings.Builder allocations.
	if l.pos >= n {
		if l.pos == startIdx {
			return nil, start, "expected command word"
		}
		s := src[startIdx:l.pos]
		bw := l.arena.newBareWord()
		*bw = BareWord{StartPos: start, EndPos: l.curPos(), Raw: s, Value: s}
		return bw, Pos{}, ""
	}
	b := src[l.pos]
	if b < utf8.RuneSelf && b != '`' && !(b == '$' && !(l.peekByte(1) == '(' || l.canStartVariable())) {
		if l.pos == startIdx {
			return nil, start, "expected command word"
		}
		s := src[startIdx:l.pos]
		bw := l.arena.newBareWord()
		*bw = BareWord{StartPos: start, EndPos: l.curPos(), Raw: s, Value: s}
		return bw, Pos{}, ""
	}

	// Slow path: backticks, literal '$', or non-ASCII runes.
	var val strings.Builder
	hasEscape := false

	for l.pos < n {
		// Inner ASCII fast-scan burst.
		p := l.pos
		for p < n && !stop[src[p]] {
			p++
		}
		if p > l.pos {
			if hasEscape {
				val.WriteString(src[l.pos:p])
			}
			l.col += uint32(p - l.pos)
			l.pos = p
			if l.pos >= n {
				break
			}
		}

		r, _ := l.peekRune()
		if isCommandDelimiter(r, allowRedir) {
			break
		}
		if r == '$' {
			if l.peekByte(1) == '(' || l.canStartVariable() {
				break
			}
		}
		if r == '`' {
			if l.isLineContinuationAt(l.pos) {
				break
			}
			if !hasEscape {
				hasEscape = true
				val.Grow(l.pos - startIdx + 16)
				val.WriteString(src[startIdx:l.pos])
			}
			l.pos++
			l.col++
			if l.pos >= n {
				val.WriteByte('`')
				break
			}
			esc := l.nextRune()
			switch esc {
			case '0':
				val.WriteByte(0)
			case 'a':
				val.WriteByte('\a')
			case 'b':
				val.WriteByte('\b')
			case 'e':
				if l.lang.supportsPS6() {
					val.WriteByte(0x1b)
				} else {
					val.WriteByte('e')
				}
			case 'f':
				val.WriteByte('\f')
			case 'n':
				val.WriteByte('\n')
			case 'r':
				val.WriteByte('\r')
			case 't':
				val.WriteByte('\t')
			case 'v':
				val.WriteByte('\v')
			case 'u':
				if l.lang.supportsPS6() && l.peekByte(0) == '{' {
					uStart := l.curPos()
					l.pos++
					l.col++
					hexStart := l.pos
					for l.pos < n && src[l.pos] != '}' && src[l.pos] != '\n' && src[l.pos] != '\r' {
						l.nextRune()
					}
					if l.pos >= n || src[l.pos] != '}' {
						return nil, uStart, "unterminated Unicode escape sequence"
					}
					hexDigits := src[hexStart:l.pos]
					l.pos++
					l.col++
					decoded, errMsg := unescapePowerShellString("`u{"+hexDigits+"}", l.lang, true)
					if errMsg != "" {
						return nil, uStart, errMsg
					}
					val.WriteString(decoded)
				} else {
					val.WriteByte('u')
				}
			default:
				val.WriteRune(esc)
			}
			continue
		}
		ch := l.nextRune()
		if hasEscape {
			val.WriteRune(ch)
		}
	}

	if l.pos == startIdx {
		return nil, start, "expected command word"
	}

	rawStr := src[startIdx:l.pos]
	valStr := rawStr
	if hasEscape {
		valStr = val.String()
	}
	bw := l.arena.newBareWord()
	*bw = BareWord{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      rawStr,
		Value:    valStr,
	}
	return bw, Pos{}, ""
}

// tryScanParameter attempts to scan a PowerShell command parameter (-Name, -Name:, --, or --%).
// Returns (param, isEndOfParams, isStopParsing, ok).
// If the token does not match a valid parameter (e.g. -1, --version, -foo-bar), the lexer
// position is restored untouched and ok is false.
func (l *lexer) tryScanParameter() (*CommandParameter, bool, bool, bool) {
	if l.pos >= len(l.src) {
		return nil, false, false, false
	}
	r0, w0 := l.peekRune()
	if !isDash(r0) {
		return nil, false, false, false
	}

	savePos, saveLine, saveCol := l.pos, l.line, l.col
	start := l.curPos()

	// Check '--%' (stop-parsing) and '--' (end-of-parameters).
	r1, w1 := l.peekRuneAt(w0)
	if isDash(r1) {
		afterTwo := w0 + w1
		if l.peekByte(afterTwo) == '%' {
			rAfter, _ := l.peekRuneAt(afterTwo + 1)
			if rAfter == 0 || isHorizontalSpace(rAfter) || isNewline(rAfter) || rAfter == '|' {
				l.nextRune()
				l.nextRune()
				l.nextRune()
				return nil, false, true, true
			}
		}
		rAfter, _ := l.peekRuneAt(afterTwo)
		if rAfter == 0 || isHorizontalSpace(rAfter) || isNewline(rAfter) ||
			rAfter == ';' || rAfter == '|' || rAfter == '&' || rAfter == ')' || rAfter == '}' {
			l.nextRune()
			l.nextRune()
			param := l.arena.newParam()
			*param = CommandParameter{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      l.src[savePos:l.pos],
				Name:     "-",
			}
			return param, true, false, true
		}
		return nil, false, false, false
	}

	if r1 < utf8.RuneSelf {
		if !paramNameStartASCII[r1] {
			return nil, false, false, false
		}
	} else if !isParamNameStart(r1) {
		return nil, false, false, false
	}

	l.nextRune() // consume leading dash
	nameStart := l.pos
	l.scanVarNameRun()
	name := l.src[nameStart:l.pos]
	hasColon := false
	if l.pos < len(l.src) && l.src[l.pos] == ':' {
		hasColon = true
		l.pos++
		l.col++
	}

	// If no colon and immediately followed by non-delimiter bareword chars (like -foo-bar
	// or -a/b), treat the entire token as a bareword rather than a parameter.
	if !hasColon && l.pos < len(l.src) {
		next, _ := l.peekRune()
		if !isCommandDelimiter(next, true) && next != '#' {
			l.pos, l.line, l.col = savePos, saveLine, saveCol
			return nil, false, false, false
		}
	}

	param := l.arena.newParam()
	*param = CommandParameter{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      l.src[savePos:l.pos],
		Name:     name,
		HasColon: hasColon,
	}
	return param, false, false, true
}

// scanStopParsingTail consumes verbatim text after `--%` up to '|', newline, or EOF.
// Matches PowerShell's native behavior where '|' terminates `--%` while ';' does not.
func (l *lexer) scanStopParsingTail(start Pos, rawStart int) *StopParsingArg {
	tailStart := l.pos
	for !l.eof() {
		r, _ := l.peekRune()
		if r == '|' || isNewline(r) {
			break
		}
		l.nextRune()
	}
	tail := l.src[tailStart:l.pos]
	return &StopParsingArg{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      l.src[rawStart:l.pos],
		Value:    strings.TrimLeftFunc(tail, isHorizontalSpace),
	}
}

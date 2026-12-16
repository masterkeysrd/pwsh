package syntax

import (
	"strings"
	"unicode/utf8"
)

type lexer struct {
	src          string
	pos          int
	line         uint32
	col          uint32
	lang         LangVariant
	keepComments bool
	comments     []*Comment
}

func newLexer(src string, lang LangVariant, keepComments bool) *lexer {
	l := &lexer{
		src:          src,
		line:         1,
		col:          1,
		lang:         lang,
		keepComments: keepComments,
	}
	// Strip UTF-8 BOM if present at start of input.
	if strings.HasPrefix(src, "\xef\xbb\xbf") {
		l.pos = 3
	}
	return l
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
	r, w := l.peekRune()
	if r == '\r' {
		l.pos++
		if l.pos < len(l.src) && l.src[l.pos] == '\n' {
			l.pos++
		}
		l.line++
		l.col = 1
		return '\n'
	}
	if r == '\n' {
		l.pos++
		l.line++
		l.col = 1
		return '\n'
	}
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
	for !l.eof() {
		r, _ := l.peekRune()
		if isHorizontalSpace(r) {
			l.nextRune()
			skipped = true
			continue
		}
		// Backtick line continuation: backtick immediately followed by newline.
		if r == '`' && l.isLineContinuationAt(l.pos) {
			l.nextRune() // consume '`'
			l.nextRune() // consume '\r\n' or '\n'
			skipped = true
			continue
		}
		// Inline block comment <# ... #>
		if r == '<' && l.peekByte(1) == '#' {
			start := l.curPos()
			if err := l.scanBlockComment(); err != "" {
				return skipped, start, err
			}
			skipped = true
			continue
		}
		break
	}
	return skipped, Pos{}, ""
}

func (l *lexer) isLineContinuationAt(idx int) bool {
	if idx >= len(l.src) || l.src[idx] != '`' {
		return false
	}
	if idx+1 >= len(l.src) {
		return false
	}
	next := l.src[idx+1]
	return next == '\n' || next == '\r'
}

func (l *lexer) scanLineComment() {
	start := l.curPos()
	startIdx := l.pos
	for !l.eof() {
		r, _ := l.peekRune()
		if isNewline(r) {
			break
		}
		l.nextRune()
	}
	if l.keepComments {
		l.comments = append(l.comments, &Comment{
			StartPos: start,
			EndPos:   l.curPos(),
			Text:     l.src[startIdx:l.pos],
			Block:    false,
		})
	}
}

func (l *lexer) scanBlockComment() string {
	start := l.curPos()
	startIdx := l.pos
	l.nextRune() // '<'
	l.nextRune() // '#'
	for !l.eof() {
		if l.peekByte(0) == '#' && l.peekByte(1) == '>' {
			l.nextRune()
			l.nextRune()
			if l.keepComments {
				l.comments = append(l.comments, &Comment{
					StartPos: start,
					EndPos:   l.curPos(),
					Text:     l.src[startIdx:l.pos],
					Block:    true,
				})
			}
			return ""
		}
		l.nextRune()
	}
	return "unterminated block comment '<#'"
}

// skipWhitespaceAndNewlines skips horizontal whitespace, comments, backtick continuations,
// and blank lines.
func (l *lexer) skipWhitespaceAndNewlines() (Pos, string) {
	for !l.eof() {
		_, errPos, errMsg := l.skipHorizontalSpace()
		if errMsg != "" {
			return errPos, errMsg
		}
		if l.eof() {
			break
		}
		r, _ := l.peekRune()
		if r == '#' {
			l.scanLineComment()
			continue
		}
		if isNewline(r) {
			l.nextRune()
			continue
		}
		break
	}
	return Pos{}, ""
}

// scanSingleString scans a single-quoted string literal ('...'), including smart single quotes.
func (l *lexer) scanSingleString() (*StringLit, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	l.nextRune() // consume opening single quote

	var val strings.Builder
	for !l.eof() {
		r := l.nextRune()
		if isSingleQuote(r) {
			next, _ := l.peekRune()
			if isSingleQuote(next) {
				l.nextRune()
				val.WriteRune(r)
				continue
			}
			return &StringLit{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      l.src[startIdx:l.pos],
				Value:    val.String(),
				Kind:     StringSingle,
			}, Pos{}, ""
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
				return &StringLit{
					StartPos: start,
					EndPos:   l.curPos(),
					Raw:      l.src[startIdx:l.pos],
					Value:    val.String(),
					Kind:     StringHereSingle,
				}, Pos{}, ""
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

// scanVariable scans a variable ($x, $env:PATH, ${name}, $?, $$, $^, @splat).
// Assumes the lexer is currently positioned on '$' or '@'.
func (l *lexer) scanVariable(splat bool) (*VariableExpr, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	l.nextRune() // consume '$' or '@'

	if !splat && l.peekByte(0) == '{' {
		l.nextRune() // consume '{'
		var content strings.Builder
		closed := false
		for !l.eof() {
			r := l.nextRune()
			if r == '`' && !l.eof() {
				if l.lang.supportsPS6() && l.peekByte(0) == 'u' && l.peekByte(1) == '{' {
					l.advanceBytes(2) // consume "u{"
					hexStart := l.pos
					for !l.eof() && l.peekByte(0) != '}' && !isNewline(func() rune { r, _ := l.peekRune(); return r }()) {
						l.nextRune()
					}
					if l.eof() || l.peekByte(0) != '}' {
						return nil, start, "unterminated Unicode escape sequence in braced variable"
					}
					hexDigits := l.src[hexStart:l.pos]
					l.nextRune() // consume '}'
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
		return &VariableExpr{
			StartPos: start,
			EndPos:   l.curPos(),
			Raw:      l.src[startIdx:l.pos],
			Scope:    scope,
			Name:     name,
			Braced:   true,
			Splat:    false,
		}, Pos{}, ""
	}

	// Single-char automatic variables $$, $^, or drive-less leading colon variable `$:abc`.
	r0, _ := l.peekRune()
	if !splat && (r0 == '$' || r0 == '^') {
		l.nextRune()
		return &VariableExpr{
			StartPos: start,
			EndPos:   l.curPos(),
			Raw:      l.src[startIdx:l.pos],
			Name:     string(r0),
		}, Pos{}, ""
	}
	if !splat && r0 == ':' {
		next, _ := l.peekRuneAt(1)
		if isVarNameChar(next) {
			l.nextRune() // consume ':'
			partStart := l.pos
			for !l.eof() {
				r, _ := l.peekRune()
				if isVarNameChar(r) {
					l.nextRune()
					continue
				}
				break
			}
			return &VariableExpr{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      l.src[startIdx:l.pos],
				Name:     l.src[partStart:l.pos],
			}, Pos{}, ""
		}
	}

	nameStart := l.pos
	for !l.eof() {
		r, _ := l.peekRune()
		if isVarNameChar(r) {
			l.nextRune()
			continue
		}
		break
	}
	firstPart := l.src[nameStart:l.pos]
	if firstPart == "" {
		return nil, start, "expected variable name"
	}

	// Optional drive/scope qualifier: $scope:name (only if followed by valid var char).
	scope := ""
	name := firstPart
	if l.peekByte(0) == ':' {
		next, _ := l.peekRuneAt(1)
		if isVarNameChar(next) {
			l.nextRune() // consume ':'
			part2Start := l.pos
			for !l.eof() {
				r, _ := l.peekRune()
				if isVarNameChar(r) {
					l.nextRune()
					continue
				}
				break
			}
			scope = firstPart
			name = l.src[part2Start:l.pos]
		}
	}

	return &VariableExpr{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      l.src[startIdx:l.pos],
		Scope:    scope,
		Name:     name,
		Splat:    splat,
	}, Pos{}, ""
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
	if l.peekByte(0) != '$' {
		return false
	}
	r1, _ := l.peekRuneAt(1)
	if r1 == 0 || r1 == '(' {
		return false
	}
	if r1 == ':' {
		r2, _ := l.peekRuneAt(2)
		return isVarNameChar(r2)
	}
	return r1 == '{' || isSpecialVarChar(r1) || isVarNameChar(r1)
}

// canStartSplatVariable reports whether l.pos begins a splatted variable (@name).
func (l *lexer) canStartSplatVariable() bool {
	if l.peekByte(0) != '@' {
		return false
	}
	r1, _ := l.peekRuneAt(1)
	if r1 == 0 || r1 == '(' || r1 == '{' || isSingleQuote(r1) || isDoubleQuote(r1) {
		return false
	}
	return isVarNameChar(r1)
}

// startsNumberLiteral reports whether l.pos starts a valid PowerShell numeric literal
// followed by an expression boundary (rather than a digit-prefixed command name such as `7z.exe` or `2?3:4`).
func (l *lexer) startsNumberLiteral() bool {
	if l.eof() {
		return false
	}
	b0, b1 := l.peekByte(0), l.peekByte(1)
	if !isASCIIDigit(b0) && !(b0 == '.' && isASCIIDigit(b1)) {
		return false
	}
	savePos, saveLine, saveCol := l.pos, l.line, l.col
	defer func() {
		l.pos, l.line, l.col = savePos, saveLine, saveCol
	}()

	lit, ok := l.scanNumberChecked()
	if !ok || lit == nil {
		return false
	}

	if l.eof() {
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
	// Strip optional binary/decimal multiplier suffix (kb, mb, gb, tb, pb).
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
		// PS 7+ integer/BigInt suffixes; not valid in PS 5.1, and integer-only suffixes
		// cannot combine with a decimal point in PS 5.1/7.x (except `n` with integer/sci).
		if !lang.supportsPS7() {
			return false
		}
		if hasDot && s != "d" {
			// In PS 7, float literals with u/ul/us/uy/s/y/n are valid only without multiplier combo (e.g. `10000.0usgb` is invalid);
			// actually PS 7 rejects `usgb` on floats because `us` + `gb` isn't allowed on decimal!
			return true
		}
		return true
	default:
		return false
	}
}

// scanNumberChecked scans a PowerShell numeric literal and validates its suffix for l.lang.
func (l *lexer) scanNumberChecked() (*NumberLit, bool) {
	start := l.curPos()
	startIdx := l.pos
	isHex := false
	isBin := false
	hasDot := false

	if l.peekByte(0) == '0' && (l.peekByte(1) == 'x' || l.peekByte(1) == 'X') {
		isHex = true
		l.advanceBytes(2)
		for !l.eof() && (isASCIIHexDigit(l.peekByte(0)) || (l.lang.supportsPS7() && l.peekByte(0) == '_')) {
			l.nextRune()
		}
	} else if l.lang.supportsPS7() && l.peekByte(0) == '0' && (l.peekByte(1) == 'b' || l.peekByte(1) == 'B') {
		isBin = true
		l.advanceBytes(2)
		for !l.eof() && (l.peekByte(0) == '0' || l.peekByte(0) == '1' || l.peekByte(0) == '_') {
			l.nextRune()
		}
	} else if l.peekByte(0) == '.' && isASCIIDigit(l.peekByte(1)) {
		hasDot = true
		l.nextRune() // '.'
		for !l.eof() && (isASCIIDigit(l.peekByte(0)) || (l.lang.supportsPS7() && l.peekByte(0) == '_')) {
			l.nextRune()
		}
		if l.peekByte(0) == 'e' || l.peekByte(0) == 'E' {
			signOff := 1
			if l.peekByte(1) == '+' || l.peekByte(1) == '-' {
				signOff = 2
			}
			if isASCIIDigit(l.peekByte(signOff)) {
				l.advanceBytes(signOff)
				for !l.eof() && isASCIIDigit(l.peekByte(0)) {
					l.nextRune()
				}
			}
		}
	} else {
		for !l.eof() && (isASCIIDigit(l.peekByte(0)) || (l.lang.supportsPS7() && l.peekByte(0) == '_')) {
			l.nextRune()
		}
		if l.peekByte(0) == '.' && isASCIIDigit(l.peekByte(1)) {
			hasDot = true
			l.nextRune() // '.'
			for !l.eof() && (isASCIIDigit(l.peekByte(0)) || (l.lang.supportsPS7() && l.peekByte(0) == '_')) {
				l.nextRune()
			}
		}
		if l.peekByte(0) == 'e' || l.peekByte(0) == 'E' {
			signOff := 1
			if l.peekByte(1) == '+' || l.peekByte(1) == '-' {
				signOff = 2
			}
			if isASCIIDigit(l.peekByte(signOff)) {
				l.advanceBytes(signOff)
				for !l.eof() && isASCIIDigit(l.peekByte(0)) {
					l.nextRune()
				}
			}
		}
	}

	suffixStart := l.pos
	for !l.eof() {
		b := l.peekByte(0)
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			l.nextRune()
			continue
		}
		break
	}
	suffix := strings.ToLower(l.src[suffixStart:l.pos])
	valid := true
	if suffix != "" {
		valid = isValidNumberSuffix(suffix, hasDot, l.lang)
	}
	// Reject `0b...` as a number in PS 5.1 (not valid until PS 7.0).
	if !isHex && !isBin && suffix == "b" {
		valid = false
	}

	return &NumberLit{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      l.src[startIdx:l.pos],
	}, valid
}

// scanNumber scans a PowerShell numeric literal (integer, hex, binary, float, scientific,
// and optional type/multiplier suffixes like l, u, d, kb, mb, gb, tb, pb).
func (l *lexer) scanNumber() *NumberLit {
	lit, _ := l.scanNumberChecked()
	return lit
}

// isRedirectionStart reports whether l.pos begins a PowerShell redirection operator
// (>, >>, [1-6]>, [1-6]>>, [1-6]>&N, *>, *>>, *>&N).
func (l *lexer) isRedirectionStart() bool {
	b0 := l.peekByte(0)
	if b0 == '>' {
		return true
	}
	if (b0 >= '1' && b0 <= '6') || b0 == '*' {
		return l.peekByte(1) == '>'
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
		l.nextRune()
	case '1':
		stream = RedirOutput
		explicitStream = true
		l.nextRune()
	case '2':
		stream = RedirError
		explicitStream = true
		l.nextRune()
	case '3':
		stream = RedirWarning
		explicitStream = true
		l.nextRune()
	case '4':
		stream = RedirVerbose
		explicitStream = true
		l.nextRune()
	case '5':
		stream = RedirDebug
		explicitStream = true
		l.nextRune()
	case '6':
		stream = RedirInfo
		explicitStream = true
		l.nextRune()
	default:
		return start, l.curPos(), RedirNone, false, RedirNone, "expected redirection operator"
	}

	// Consume '>'
	l.nextRune()

	if l.peekByte(0) == '>' {
		l.nextRune()
		return start, l.curPos(), stream, true, RedirNone, ""
	}

	if l.peekByte(0) == '&' {
		if !explicitStream {
			// `>&1` without an explicit stream prefix is a parse error in PowerShell.
			return start, l.curPos(), stream, false, RedirNone, "missing file specification after '>'"
		}
		l.nextRune() // consume '&'
		targetDigit := l.peekByte(0)
		if targetDigit < '1' || targetDigit > '6' {
			return start, l.curPos(), stream, false, RedirNone, "expected stream number after '>&'"
		}
		l.nextRune()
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
// It stops before whitespace, command delimiters, quotes, or variable/subexpression '$' starts
// so adjacent fragments can be combined into a CompoundWord by the parser.
func (l *lexer) scanBareWord(allowRedir bool) (*BareWord, Pos, string) {
	start := l.curPos()
	startIdx := l.pos
	var raw strings.Builder
	var val strings.Builder

	for !l.eof() {
		r, _ := l.peekRune()
		if isCommandDelimiter(r, allowRedir) {
			break
		}
		// Inside a bareword, `$` starts a variable or subexpression fragment if valid.
		if r == '$' {
			if l.peekByte(1) == '(' || l.canStartVariable() {
				break
			}
		}
		// Backtick handling in barewords.
		if r == '`' {
			if l.isLineContinuationAt(l.pos) {
				// Backtick line continuation ends the current bareword fragment.
				break
			}
			l.nextRune()
			raw.WriteByte('`')
			if l.eof() {
				val.WriteByte('`')
				break
			}
			esc := l.nextRune()
			raw.WriteRune(esc)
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
					l.nextRune() // consume '{'
					raw.WriteByte('{')
					hexStart := l.pos
					for !l.eof() && l.peekByte(0) != '}' && !isNewline(func() rune { r, _ := l.peekRune(); return r }()) {
						ch := l.nextRune()
						raw.WriteRune(ch)
					}
					if l.eof() || l.peekByte(0) != '}' {
						return nil, uStart, "unterminated Unicode escape sequence"
					}
					hexDigits := l.src[hexStart:l.pos]
					l.nextRune() // consume '}'
					raw.WriteByte('}')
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
		l.nextRune()
		raw.WriteRune(r)
		val.WriteRune(r)
	}

	if l.pos == startIdx {
		return nil, start, "expected command word"
	}

	return &BareWord{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      raw.String(),
		Value:    val.String(),
	}, Pos{}, ""
}

// tryScanParameter attempts to scan a PowerShell command parameter (-Name, -Name:, --, or --%).
// Returns (param, isEndOfParams, isStopParsing, ok).
// If the token does not match a valid parameter (e.g. -1, --version, -foo-bar), the lexer
// position is restored untouched and ok is false.
func (l *lexer) tryScanParameter() (*CommandParameter, bool, bool, bool) {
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
			return &CommandParameter{
				StartPos: start,
				EndPos:   l.curPos(),
				Raw:      l.src[savePos:l.pos],
				Name:     "-",
			}, true, false, true
		}
		// e.g. --version -> bareword, not a parameter.
		return nil, false, false, false
	}

	if !isParamNameStart(r1) {
		// e.g. -1, -., lone '-' -> bareword, not a parameter.
		return nil, false, false, false
	}

	l.nextRune() // consume leading dash
	nameStart := l.pos
	for !l.eof() {
		r, _ := l.peekRune()
		if isParamNameChar(r) {
			l.nextRune()
			continue
		}
		break
	}
	name := l.src[nameStart:l.pos]
	hasColon := false
	if l.peekByte(0) == ':' {
		hasColon = true
		l.nextRune()
	}

	// If no colon and immediately followed by non-delimiter bareword chars (like -foo-bar
	// or -a/b), treat the entire token as a bareword rather than a parameter.
	if !hasColon && !l.eof() {
		next, _ := l.peekRune()
		if !isCommandDelimiter(next, true) && next != '#' {
			l.pos, l.line, l.col = savePos, saveLine, saveCol
			return nil, false, false, false
		}
	}

	return &CommandParameter{
		StartPos: start,
		EndPos:   l.curPos(),
		Raw:      l.src[savePos:l.pos],
		Name:     name,
		HasColon: hasColon,
	}, false, false, true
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

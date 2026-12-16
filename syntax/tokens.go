package syntax

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:generate go tool stringer -type token -linecomment -trimprefix _
//go:generate go run gen_token_parse.go

type token uint16

// The list of all lexical tokens.
// Tokens beyond _realTokenBoundary stringify as their exact PowerShell source text.
const (
	illegalTok token = iota

	_EOF
	_Newl
	_BareWord
	_Parameter
	_Redir
	_SingleString
	_DoubleString
	_HereSingleString
	_HereDoubleString
	_Variable
	_SplatVariable
	_Number

	_realTokenBoundary

	semicolon // ;

	pipe   // |
	andAnd // &&
	orOr   // ||
	amp    // &
	dot    // .

	leftParen  // (
	rightParen // )
	leftBrace  // {
	rightBrace // }
	leftBrack  // [
	rightBrack // ]
	dollParen  // $(
	atParen    // @(
	atBrace    // @{
	comma      // ,
	colon      // :
	dblColon   // ::
	quest      // ?
	questDot   // ?.
	questQuest // ??

	endOfParams // --
	stopParsing // --%

	// Arithmetic, range, and unary symbol operators.
	plus     // +
	minus    // -
	star     // *
	slash    // /
	percent  // %
	dotDot   // ..
	exclMark // !
	plusPlus // ++
	subSub   // --

	// Assignment operators.
	assgn           // =
	addAssgn        // +=
	subAssgn        // -=
	mulAssgn        // *=
	quoAssgn        // /=
	remAssgn        // %=
	questQuestAssgn // ??=

	// Unary and binary dash operators.
	opNot  // -not
	opBNot // -bnot

	opFormat // -f
	opAnd    // -and
	opOr     // -or
	opXor    // -xor
	opBAnd   // -band
	opBOr    // -bor
	opBXor   // -bxor
	opShl    // -shl
	opShr    // -shr

	opEq  // -eq
	opCEq // -ceq
	opIEq // -ieq
	opNe  // -ne
	opCNe // -cne
	opINe // -ine
	opGt  // -gt
	opCGt // -cgt
	opIGt // -igt
	opGe  // -ge
	opCGe // -cge
	opIGe // -ige
	opLt  // -lt
	opCLt // -clt
	opILt // -ilt
	opLe  // -le
	opCLe // -cle
	opILe // -ile

	opLike        // -like
	opCLike       // -clike
	opILike       // -ilike
	opNotLike     // -notlike
	opCNotLike    // -cnotlike
	opINotLike    // -inotlike
	opMatch       // -match
	opCMatch      // -cmatch
	opIMatch      // -imatch
	opNotMatch    // -notmatch
	opCNotMatch   // -cnotmatch
	opINotMatch   // -inotmatch
	opReplace     // -replace
	opCReplace    // -creplace
	opIReplace    // -ireplace
	opContains    // -contains
	opCContains   // -ccontains
	opIContains   // -icontains
	opNotContains // -notcontains
	opCNotCont    // -cnotcontains
	opINotCont    // -inotcontains
	opIn          // -in
	opCIn         // -cin
	opIIn         // -iin
	opNotIn       // -notin
	opCNotIn      // -cnotin
	opINotIn      // -inotin

	opSplit  // -split
	opCSplit // -csplit
	opISplit // -isplit
	opJoin   // -join

	opIs    // -is
	opIsNot // -isnot
	opAs    // -as
)

// ChainOperator identifies a PowerShell 7+ pipeline chain operator (`&&` or `||`).
type ChainOperator token

const (
	AndStmt = ChainOperator(andAnd) // &&
	OrStmt  = ChainOperator(orOr)   // ||
)

func (o ChainOperator) String() string { return token(o).String() }

// InvocationOp identifies how a Command is invoked (bare, call `&`, or dot-source `.`).
type InvocationOp token

const (
	InvokeNone InvocationOp = 0
	InvokeCall              = InvocationOp(amp) // &
	InvokeDot               = InvocationOp(dot) // .
)

func (o InvocationOp) String() string {
	if o == InvokeNone {
		return ""
	}
	return token(o).String()
}

// MemberOperator identifies member access style (`.`, `?.`, or `::`).
type MemberOperator token

const (
	MemberDot     = MemberOperator(dot)      // .
	MemberNullDot = MemberOperator(questDot) // ?.
	MemberStatic  = MemberOperator(dblColon) // ::
)

func (o MemberOperator) String() string { return token(o).String() }

// AssignOperator identifies a PowerShell assignment operator.
type AssignOperator token

const (
	Assign             = AssignOperator(assgn)           // =
	AddAssign          = AssignOperator(addAssgn)        // +=
	SubAssign          = AssignOperator(subAssgn)        // -=
	MulAssign          = AssignOperator(mulAssgn)        // *=
	QuoAssign          = AssignOperator(quoAssgn)        // /=
	RemAssign          = AssignOperator(remAssgn)        // %=
	NullCoalesceAssign = AssignOperator(questQuestAssgn) // ??=
)

func (o AssignOperator) String() string { return token(o).String() }

// UnaryOperator identifies a prefix or postfix unary expression operator.
type UnaryOperator token

const (
	UnaryNot    = UnaryOperator(opNot)    // -not
	UnaryBang   = UnaryOperator(exclMark) // !
	UnaryBNot   = UnaryOperator(opBNot)   // -bnot
	UnaryPlus   = UnaryOperator(plus)     // +
	UnaryMinus  = UnaryOperator(minus)    // -
	UnaryInc    = UnaryOperator(plusPlus) // ++
	UnaryDec    = UnaryOperator(subSub)   // --
	UnaryComma  = UnaryOperator(comma)    // ,
	UnarySplit  = UnaryOperator(opSplit)  // -split
	UnaryCSplit = UnaryOperator(opCSplit) // -csplit
	UnaryISplit = UnaryOperator(opISplit) // -isplit
	UnaryJoin   = UnaryOperator(opJoin)   // -join
)

func (o UnaryOperator) String() string { return token(o).String() }

// BinaryOperator identifies a binary expression operator.
type BinaryOperator token

const (
	Add = BinaryOperator(plus)    // +
	Sub = BinaryOperator(minus)   // -
	Mul = BinaryOperator(star)    // *
	Quo = BinaryOperator(slash)   // /
	Rem = BinaryOperator(percent) // %

	Range        = BinaryOperator(dotDot)     // ..
	Format       = BinaryOperator(opFormat)   // -f
	NullCoalesce = BinaryOperator(questQuest) // ??

	And  = BinaryOperator(opAnd)  // -and
	Or   = BinaryOperator(opOr)   // -or
	Xor  = BinaryOperator(opXor)  // -xor
	BAnd = BinaryOperator(opBAnd) // -band
	BOr  = BinaryOperator(opBOr)  // -bor
	BXor = BinaryOperator(opBXor) // -bxor
	Shl  = BinaryOperator(opShl)  // -shl
	Shr  = BinaryOperator(opShr)  // -shr

	Eq  = BinaryOperator(opEq)  // -eq
	CEq = BinaryOperator(opCEq) // -ceq
	IEq = BinaryOperator(opIEq) // -ieq
	Ne  = BinaryOperator(opNe)  // -ne
	CNe = BinaryOperator(opCNe) // -cne
	INe = BinaryOperator(opINe) // -ine
	Gt  = BinaryOperator(opGt)  // -gt
	CGt = BinaryOperator(opCGt) // -cgt
	IGt = BinaryOperator(opIGt) // -igt
	Ge  = BinaryOperator(opGe)  // -ge
	CGe = BinaryOperator(opCGe) // -cge
	IGe = BinaryOperator(opIGe) // -ige
	Lt  = BinaryOperator(opLt)  // -lt
	CLt = BinaryOperator(opCLt) // -clt
	ILt = BinaryOperator(opILt) // -ilt
	Le  = BinaryOperator(opLe)  // -le
	CLe = BinaryOperator(opCLe) // -cle
	ILe = BinaryOperator(opILe) // -ile

	Like         = BinaryOperator(opLike)        // -like
	CLike        = BinaryOperator(opCLike)       // -clike
	ILike        = BinaryOperator(opILike)       // -ilike
	NotLike      = BinaryOperator(opNotLike)     // -notlike
	CNotLike     = BinaryOperator(opCNotLike)    // -cnotlike
	INotLike     = BinaryOperator(opINotLike)    // -inotlike
	Match        = BinaryOperator(opMatch)       // -match
	CMatch       = BinaryOperator(opCMatch)      // -cmatch
	IMatch       = BinaryOperator(opIMatch)      // -imatch
	NotMatch     = BinaryOperator(opNotMatch)    // -notmatch
	CNotMatch    = BinaryOperator(opCNotMatch)   // -cnotmatch
	INotMatch    = BinaryOperator(opINotMatch)   // -inotmatch
	Replace      = BinaryOperator(opReplace)     // -replace
	CReplace     = BinaryOperator(opCReplace)    // -creplace
	IReplace     = BinaryOperator(opIReplace)    // -ireplace
	Contains     = BinaryOperator(opContains)    // -contains
	CContains    = BinaryOperator(opCContains)   // -ccontains
	IContains    = BinaryOperator(opIContains)   // -icontains
	NotContains  = BinaryOperator(opNotContains) // -notcontains
	CNotContains = BinaryOperator(opCNotCont)    // -cnotcontains
	INotContains = BinaryOperator(opINotCont)    // -inotcontains
	In           = BinaryOperator(opIn)          // -in
	CIn          = BinaryOperator(opCIn)         // -cin
	IIn          = BinaryOperator(opIIn)         // -iin
	NotIn        = BinaryOperator(opNotIn)       // -notin
	CNotIn       = BinaryOperator(opCNotIn)      // -cnotin
	INotIn       = BinaryOperator(opINotIn)      // -inotin

	Split  = BinaryOperator(opSplit)  // -split
	CSplit = BinaryOperator(opCSplit) // -csplit
	ISplit = BinaryOperator(opISplit) // -isplit
	Join   = BinaryOperator(opJoin)   // -join

	Is    = BinaryOperator(opIs)    // -is
	IsNot = BinaryOperator(opIsNot) // -isnot
	As    = BinaryOperator(opAs)    // -as
)

func (o BinaryOperator) String() string { return token(o).String() }

// PowerShell accepts ASCII hyphen-minus as well as Unicode en-dash, em-dash,
// and horizontal bar for parameters and operators.
func isDash(r rune) bool {
	switch r {
	case '-', '\u2013', '\u2014', '\u2015':
		return true
	default:
		return false
	}
}

// PowerShell accepts ASCII single quote and Unicode smart single quotes.
func isSingleQuote(r rune) bool {
	switch r {
	case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
		return true
	default:
		return false
	}
}

// PowerShell accepts ASCII double quote and Unicode smart double quotes.
func isDoubleQuote(r rune) bool {
	switch r {
	case '"', '\u201c', '\u201d', '\u201e':
		return true
	default:
		return false
	}
}

func isNewline(r rune) bool {
	return r == '\n' || r == '\r'
}

// isHorizontalSpace matches horizontal whitespace characters recognized by PowerShell.
func isHorizontalSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\v', '\f', '\u00a0', '\u0085', '\u1680', '\u202f', '\u205f', '\u3000':
		return true
	default:
		return r >= '\u2000' && r <= '\u200a'
	}
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// isParamNameStart matches valid starting characters of a PowerShell parameter name.
// Digits are excluded so negative numbers like -1 are not misclassified as parameters.
func isParamNameStart(r rune) bool {
	return r == '_' || r == '?' || unicode.IsLetter(r)
}

func isParamNameChar(r rune) bool {
	return r == '_' || r == '?' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isVarNameChar matches characters valid in an unbraced PowerShell variable name.
func isVarNameChar(r rune) bool {
	return r == '_' || r == '?' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isSpecialVarChar matches single-character automatic variables ($?, $$, $^).
func isSpecialVarChar(r rune) bool {
	return r == '?' || r == '$' || r == '^'
}

// isMemberIdentStart matches valid starting characters of an unquoted member name.
func isMemberIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

// isMemberIdentChar matches valid continuation characters of an unquoted member name.
func isMemberIdentChar(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// unescapePowerShellString expands PowerShell backtick escape sequences.
// When inDoubleQuote is true and lang >= LangPS70, `u{...} Unicode escapes are decoded;
// in LangPS51 or barewords, `u is treated as literal 'u'.
func unescapePowerShellString(s string, lang LangVariant, inDoubleQuote bool) (string, string) {
	if !strings.ContainsRune(s, '`') {
		return s, ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '`' {
			r, w := utf8.DecodeRuneInString(s[i:])
			b.WriteRune(r)
			i += w
			continue
		}
		if i+1 >= len(s) {
			b.WriteByte('`')
			break
		}
		i++ // consume backtick
		r, w := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '0':
			b.WriteByte(0)
			i += w
		case 'a':
			b.WriteByte('\a')
			i += w
		case 'b':
			b.WriteByte('\b')
			i += w
		case 'e':
			if lang.supportsPS6() {
				b.WriteByte(0x1b)
			} else {
				b.WriteByte('e')
			}
			i += w
		case 'f':
			b.WriteByte('\f')
			i += w
		case 'n':
			b.WriteByte('\n')
			i += w
		case 'r':
			b.WriteByte('\r')
			i += w
		case 't':
			b.WriteByte('\t')
			i += w
		case 'v':
			b.WriteByte('\v')
			i += w
		case 'u':
			if inDoubleQuote && lang.supportsPS6() && i+1 < len(s) && s[i+1] == '{' {
				end := strings.IndexByte(s[i+2:], '}')
				if end < 0 {
					return "", "unterminated Unicode escape sequence"
				}
				hexDigits := s[i+2 : i+2+end]
				if len(hexDigits) == 0 || len(hexDigits) > 6 {
					return "", "invalid Unicode escape sequence"
				}
				cp, err := strconv.ParseUint(hexDigits, 16, 32)
				if err != nil || cp > unicode.MaxRune || (cp >= 0xD800 && cp <= 0xDFFF) {
					return "", "invalid Unicode code point in escape sequence"
				}
				b.WriteRune(rune(cp))
				i += 2 + end + 1
				continue
			}
			b.WriteByte('u')
			i += w
		default:
			b.WriteRune(r)
			i += w
		}
	}
	return b.String(), ""
}

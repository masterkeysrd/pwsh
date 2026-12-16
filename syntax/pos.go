package syntax

import "fmt"

// LangVariant selects the target PowerShell language version for lexing and parsing.
type LangVariant uint8

const (
	// LangPS51 targets Windows PowerShell 5.1.
	LangPS51 LangVariant = iota
	// LangPS70 targets PowerShell 7.0 (pipeline chains &&/||, ?:, ??, ??=, ?., trailing &, `u{}).
	LangPS70
	// LangPS74 targets PowerShell 7.3/7.4+ (adds the clean named block).
	LangPS74

	// LangLatest aliases the newest supported PowerShell language variant.
	LangLatest = LangPS74
)

func (v LangVariant) String() string {
	switch v {
	case LangPS51:
		return "PS5.1"
	case LangPS70:
		return "PS7.0"
	case LangPS74:
		return "PS7.4"
	default:
		return fmt.Sprintf("LangVariant(%d)", v)
	}
}

func (v LangVariant) supportsPS6() bool {
	return v >= LangPS70
}

func (v LangVariant) supportsPS7() bool {
	return v >= LangPS70
}

func (v LangVariant) supportsPS73() bool {
	return v >= LangPS74
}

// Pos represents a compact source location in a PowerShell script.
// Offset is 0-based in bytes; Line and Col are 1-based.
type Pos struct {
	Offset uint32
	Line   uint32
	Col    uint32
}

// IsValid reports whether p represents a valid source position.
func (p Pos) IsValid() bool {
	return p.Line > 0 && p.Col > 0
}

// Before reports whether p occurs strictly before other in the source.
func (p Pos) Before(other Pos) bool {
	return p.Offset < other.Offset
}

func (p Pos) String() string {
	if !p.IsValid() {
		return "0:0"
	}
	return fmt.Sprintf("%d:%d", p.Line, p.Col)
}

// RedirStream identifies a PowerShell output stream in a redirection.
type RedirStream uint8

const (
	RedirNone    RedirStream = iota // unspecified (used for MergeTarget when redirecting to a file)
	RedirAll                        // *
	RedirOutput                     // 1 (Success / Output)
	RedirError                      // 2 (Error)
	RedirWarning                    // 3 (Warning)
	RedirVerbose                    // 4 (Verbose)
	RedirDebug                      // 5 (Debug)
	RedirInfo                       // 6 (Information)
)

func (s RedirStream) String() string {
	switch s {
	case RedirNone:
		return ""
	case RedirAll:
		return "*"
	case RedirOutput:
		return "1"
	case RedirError:
		return "2"
	case RedirWarning:
		return "3"
	case RedirVerbose:
		return "4"
	case RedirDebug:
		return "5"
	case RedirInfo:
		return "6"
	default:
		return fmt.Sprintf("RedirStream(%d)", s)
	}
}

// StringKind distinguishes PowerShell string literal styles.
type StringKind uint8

const (
	StringSingle     StringKind = iota // '...'
	StringDouble                       // "..."
	StringHereSingle                   // @'...'@
	StringHereDouble                   // @"..."@
)

func (k StringKind) String() string {
	switch k {
	case StringSingle:
		return "SingleQuoted"
	case StringDouble:
		return "DoubleQuoted"
	case StringHereSingle:
		return "SingleQuotedHereString"
	case StringHereDouble:
		return "DoubleQuotedHereString"
	default:
		return fmt.Sprintf("StringKind(%d)", k)
	}
}

package syntax

import (
	"fmt"
	"strings"
)

// ParseError describes a lexical or syntactic error encountered during parsing.
type ParseError struct {
	Filename          string
	Pos               Pos
	End               Pos
	Message           string
	Incomplete        bool
	VersionRestricted bool
}

func (e *ParseError) Error() string {
	if e.Filename != "" {
		return fmt.Sprintf("%s:%s: %s", e.Filename, e.Pos, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Pos, e.Message)
}

// ErrorList holds one or more ParseErrors collected during parsing.
type ErrorList []*ParseError

func (el ErrorList) Error() string {
	switch len(el) {
	case 0:
		return "no errors"
	case 1:
		return el[0].Error()
	default:
		var b strings.Builder
		b.WriteString(el[0].Error())
		fmt.Fprintf(&b, " (and %d more error", len(el)-1)
		if len(el)-1 > 1 {
			b.WriteByte('s')
		}
		b.WriteByte(')')
		return b.String()
	}
}

// Err returns nil if the list is empty, the single *ParseError if there is one,
// or the ErrorList itself if there are multiple errors.
func (el ErrorList) Err() error {
	switch len(el) {
	case 0:
		return nil
	case 1:
		return el[0]
	default:
		return el
	}
}

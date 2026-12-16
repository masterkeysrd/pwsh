package syntax

import (
	"fmt"
	"io"
	"strings"
)

// Walk traverses an AST in depth-first pre-order, calling fn for each non-nil node.
// If fn returns false for a node, its children are not visited.
func Walk(node Node, fn func(Node) bool) {
	if isNilNode(node) {
		return
	}
	if !fn(node) {
		return
	}

	switch n := node.(type) {
	case *ScriptBlock:
		for _, stmt := range n.Stmts {
			Walk(stmt, fn)
		}
		for _, c := range n.Comments {
			Walk(c, fn)
		}
	case *PipelineChain:
		Walk(n.Left, fn)
		if n.Right != nil {
			Walk(n.Right, fn)
		}
	case *Pipeline:
		for _, elem := range n.Elements {
			Walk(elem, fn)
		}
	case *Command:
		for _, elem := range n.Elements {
			Walk(elem, fn)
		}
		for _, redir := range n.Redirections {
			Walk(redir, fn)
		}
	case *CommandExpr:
		Walk(n.Expr, fn)
		for _, redir := range n.Redirections {
			Walk(redir, fn)
		}
	case *CommandParameter:
		if n.Arg != nil {
			Walk(n.Arg, fn)
		}
	case *CompoundWord:
		for _, part := range n.Parts {
			Walk(part, fn)
		}
	case *Redirection:
		if n.Target != nil {
			Walk(n.Target, fn)
		}
	case *ExpandableString:
		for _, part := range n.Parts {
			Walk(part, fn)
		}
	case *ParenExpr:
		Walk(n.Pipeline, fn)
	case *SubExpr:
		for _, stmt := range n.Stmts {
			Walk(stmt, fn)
		}
	case *ArrayExpr:
		for _, stmt := range n.Stmts {
			Walk(stmt, fn)
		}
	case *ArrayLiteral:
		for _, elem := range n.Elements {
			Walk(elem, fn)
		}
	case *ScriptBlockExpr:
		if n.Block != nil {
			Walk(n.Block, fn)
		}
	case *BinaryExpr:
		Walk(n.X, fn)
		Walk(n.Y, fn)
	case *UnaryExpr:
		Walk(n.X, fn)
	case *TernaryExpr:
		Walk(n.Cond, fn)
		Walk(n.True, fn)
		Walk(n.False, fn)
	case *TypeExpr:
		for _, ga := range n.GenericArgs {
			Walk(ga, fn)
		}
	case *ConvertExpr:
		if n.Type != nil {
			Walk(n.Type, fn)
		}
		Walk(n.X, fn)
	case *MemberExpr:
		Walk(n.Target, fn)
		Walk(n.Member, fn)
	case *InvokeMemberExpr:
		Walk(n.Target, fn)
		Walk(n.Member, fn)
		for _, ta := range n.TypeArgs {
			Walk(ta, fn)
		}
		for _, arg := range n.Args {
			Walk(arg, fn)
		}
	case *IndexExpr:
		Walk(n.Target, fn)
		Walk(n.Index, fn)
	case *HashtableExpr:
		for _, entry := range n.Entries {
			Walk(entry, fn)
		}
	case *HashtableEntry:
		Walk(n.Key, fn)
		Walk(n.Value, fn)
	case *Comment, *BareWord, *StopParsingArg, *StringLit, *VariableExpr, *NumberLit:
		// Leaf nodes
	}
}

func isNilNode(node Node) bool {
	if node == nil {
		return true
	}
	switch n := node.(type) {
	case *ScriptBlock:
		return n == nil
	case *Comment:
		return n == nil
	case *PipelineChain:
		return n == nil
	case *Pipeline:
		return n == nil
	case *Command:
		return n == nil
	case *CommandExpr:
		return n == nil
	case *CommandParameter:
		return n == nil
	case *BareWord:
		return n == nil
	case *CompoundWord:
		return n == nil
	case *StopParsingArg:
		return n == nil
	case *Redirection:
		return n == nil
	case *StringLit:
		return n == nil
	case *ExpandableString:
		return n == nil
	case *VariableExpr:
		return n == nil
	case *NumberLit:
		return n == nil
	case *ParenExpr:
		return n == nil
	case *SubExpr:
		return n == nil
	case *ArrayExpr:
		return n == nil
	case *ArrayLiteral:
		return n == nil
	case *ScriptBlockExpr:
		return n == nil
	case *BinaryExpr:
		return n == nil
	case *UnaryExpr:
		return n == nil
	case *TernaryExpr:
		return n == nil
	case *TypeExpr:
		return n == nil
	case *ConvertExpr:
		return n == nil
	case *MemberExpr:
		return n == nil
	case *InvokeMemberExpr:
		return n == nil
	case *IndexExpr:
		return n == nil
	case *HashtableExpr:
		return n == nil
	case *HashtableEntry:
		return n == nil
	default:
		return false
	}
}

// DebugPrint writes a human-readable indented representation of node to w.
func DebugPrint(w io.Writer, node Node) error {
	var err error
	var printNode func(n Node, depth int)
	printNode = func(n Node, depth int) {
		if isNilNode(n) || err != nil {
			return
		}
		indent := strings.Repeat("  ", depth)
		switch v := n.(type) {
		case *ScriptBlock:
			_, err = fmt.Fprintf(w, "%sScriptBlock (%s..%s)\n", indent, v.Pos(), v.End())
			for _, s := range v.Stmts {
				printNode(s, depth+1)
			}
			for _, c := range v.Comments {
				printNode(c, depth+1)
			}
		case *Comment:
			_, err = fmt.Fprintf(w, "%sComment(block=%v) %q\n", indent, v.Block, v.Text)
		case *PipelineChain:
			_, err = fmt.Fprintf(w, "%sPipelineChain(op=%s, bg=%v)\n", indent, v.Op, v.Background)
			printNode(v.Left, depth+1)
			printNode(v.Right, depth+1)
		case *Pipeline:
			_, err = fmt.Fprintf(w, "%sPipeline(bg=%v)\n", indent, v.Background)
			for _, e := range v.Elements {
				printNode(e, depth+1)
			}
		case *Command:
			name, isStatic := v.StaticName()
			_, err = fmt.Fprintf(w, "%sCommand(op=%q, staticName=%q, static=%v)\n", indent, v.InvocationOp, name, isStatic)
			for _, e := range v.Elements {
				printNode(e, depth+1)
			}
			for _, r := range v.Redirections {
				printNode(r, depth+1)
			}
		case *CommandExpr:
			_, err = fmt.Fprintf(w, "%sCommandExpr\n", indent)
			printNode(v.Expr, depth+1)
			for _, r := range v.Redirections {
				printNode(r, depth+1)
			}
		case *CommandParameter:
			_, err = fmt.Fprintf(w, "%sCommandParameter(name=%q, colon=%v)\n", indent, v.Name, v.HasColon)
			printNode(v.Arg, depth+1)
		case *BareWord:
			_, err = fmt.Fprintf(w, "%sBareWord(raw=%q, val=%q)\n", indent, v.Raw, v.Value)
		case *CompoundWord:
			_, err = fmt.Fprintf(w, "%sCompoundWord\n", indent)
			for _, part := range v.Parts {
				printNode(part, depth+1)
			}
		case *StopParsingArg:
			_, err = fmt.Fprintf(w, "%sStopParsingArg(val=%q)\n", indent, v.Value)
		case *Redirection:
			_, err = fmt.Fprintf(w, "%sRedirection(stream=%s, append=%v, merge=%s)\n", indent, v.Stream, v.Append, v.MergeTarget)
			printNode(v.Target, depth+1)
		case *StringLit:
			_, err = fmt.Fprintf(w, "%sStringLit(kind=%s, val=%q)\n", indent, v.Kind, v.Value)
		case *ExpandableString:
			_, err = fmt.Fprintf(w, "%sExpandableString(kind=%s)\n", indent, v.Kind)
			for _, part := range v.Parts {
				printNode(part, depth+1)
			}
		case *VariableExpr:
			_, err = fmt.Fprintf(w, "%sVariableExpr(scope=%q, name=%q, splat=%v)\n", indent, v.Scope, v.Name, v.Splat)
		case *NumberLit:
			_, err = fmt.Fprintf(w, "%sNumberLit(%s)\n", indent, v.Raw)
		case *ParenExpr:
			_, err = fmt.Fprintf(w, "%sParenExpr\n", indent)
			printNode(v.Pipeline, depth+1)
		case *SubExpr:
			_, err = fmt.Fprintf(w, "%sSubExpr\n", indent)
			for _, s := range v.Stmts {
				printNode(s, depth+1)
			}
		case *ArrayExpr:
			_, err = fmt.Fprintf(w, "%sArrayExpr\n", indent)
			for _, s := range v.Stmts {
				printNode(s, depth+1)
			}
		case *ArrayLiteral:
			_, err = fmt.Fprintf(w, "%sArrayLiteral\n", indent)
			for _, e := range v.Elements {
				printNode(e, depth+1)
			}
		case *ScriptBlockExpr:
			_, err = fmt.Fprintf(w, "%sScriptBlockExpr\n", indent)
			printNode(v.Block, depth+1)
		case *BinaryExpr:
			_, err = fmt.Fprintf(w, "%sBinaryExpr(op=%s)\n", indent, v.Op)
			printNode(v.X, depth+1)
			printNode(v.Y, depth+1)
		case *UnaryExpr:
			_, err = fmt.Fprintf(w, "%sUnaryExpr(op=%s, postfix=%v)\n", indent, v.Op, v.Postfix)
			printNode(v.X, depth+1)
		case *TernaryExpr:
			_, err = fmt.Fprintf(w, "%sTernaryExpr\n", indent)
			printNode(v.Cond, depth+1)
			printNode(v.True, depth+1)
			printNode(v.False, depth+1)
		case *TypeExpr:
			_, err = fmt.Fprintf(w, "%sTypeExpr(name=%q, ranks=%v)\n", indent, v.Name, v.ArrayRanks)
			for _, ga := range v.GenericArgs {
				printNode(ga, depth+1)
			}
		case *ConvertExpr:
			_, err = fmt.Fprintf(w, "%sConvertExpr\n", indent)
			printNode(v.Type, depth+1)
			printNode(v.X, depth+1)
		case *MemberExpr:
			_, err = fmt.Fprintf(w, "%sMemberExpr(op=%s)\n", indent, v.Op)
			printNode(v.Target, depth+1)
			printNode(v.Member, depth+1)
		case *InvokeMemberExpr:
			_, err = fmt.Fprintf(w, "%sInvokeMemberExpr(op=%s, args=%d)\n", indent, v.Op, len(v.Args))
			printNode(v.Target, depth+1)
			printNode(v.Member, depth+1)
			for _, ta := range v.TypeArgs {
				printNode(ta, depth+1)
			}
			for _, arg := range v.Args {
				printNode(arg, depth+1)
			}
		case *IndexExpr:
			_, err = fmt.Fprintf(w, "%sIndexExpr(nullCond=%v)\n", indent, v.NullConditional)
			printNode(v.Target, depth+1)
			printNode(v.Index, depth+1)
		case *HashtableExpr:
			_, err = fmt.Fprintf(w, "%sHashtableExpr(entries=%d)\n", indent, len(v.Entries))
			for _, e := range v.Entries {
				printNode(e, depth+1)
			}
		case *HashtableEntry:
			_, err = fmt.Fprintf(w, "%sHashtableEntry\n", indent)
			printNode(v.Key, depth+1)
			printNode(v.Value, depth+1)
		}
	}
	printNode(node, 0)
	return err
}

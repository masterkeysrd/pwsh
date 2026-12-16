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
		for _, u := range n.Using {
			Walk(u, fn)
		}
		if n.ParamBlock != nil {
			Walk(n.ParamBlock, fn)
		}
		if n.DynamicParam != nil {
			Walk(n.DynamicParam, fn)
		}
		if n.Begin != nil {
			Walk(n.Begin, fn)
		}
		if n.Process != nil {
			Walk(n.Process, fn)
		}
		if n.EndBlock != nil {
			Walk(n.EndBlock, fn)
		}
		if n.Clean != nil {
			Walk(n.Clean, fn)
		}
		for _, tr := range n.Traps {
			Walk(tr, fn)
		}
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
	case *NamedBlock:
		for _, tr := range n.Traps {
			Walk(tr, fn)
		}
		for _, stmt := range n.Stmts {
			Walk(stmt, fn)
		}
	case *StmtBlock:
		for _, tr := range n.Traps {
			Walk(tr, fn)
		}
		for _, stmt := range n.Stmts {
			Walk(stmt, fn)
		}
	case *ParamBlock:
		for _, attr := range n.Attributes {
			Walk(attr, fn)
		}
		for _, param := range n.Params {
			Walk(param, fn)
		}
	case *Parameter:
		for _, attr := range n.Attributes {
			Walk(attr, fn)
		}
		if n.Type != nil {
			Walk(n.Type, fn)
		}
		if n.Name != nil {
			Walk(n.Name, fn)
		}
		Walk(n.Default, fn)
	case *Attribute:
		if n.Type != nil {
			Walk(n.Type, fn)
		}
		for _, arg := range n.PosArgs {
			Walk(arg, fn)
		}
		for _, na := range n.NamedArgs {
			Walk(na, fn)
		}
	case *NamedAttrArg:
		Walk(n.Value, fn)
	case *AssignmentStmt:
		Walk(n.Left, fn)
		Walk(n.Right, fn)
	case *IfStmt:
		for _, cl := range n.Clauses {
			Walk(cl, fn)
		}
		if n.Else != nil {
			Walk(n.Else, fn)
		}
	case *IfClause:
		Walk(n.Cond, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *SwitchStmt:
		Walk(n.File, fn)
		Walk(n.Condition, fn)
		for _, cl := range n.Clauses {
			Walk(cl, fn)
		}
	case *SwitchClause:
		Walk(n.Condition, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *ForStmt:
		Walk(n.Init, fn)
		Walk(n.Cond, fn)
		Walk(n.Iter, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *ForEachStmt:
		Walk(n.ThrottleLimit, fn)
		if n.Variable != nil {
			Walk(n.Variable, fn)
		}
		Walk(n.Collection, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *WhileStmt:
		Walk(n.Cond, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *DoStmt:
		if n.Body != nil {
			Walk(n.Body, fn)
		}
		Walk(n.Cond, fn)
	case *TryStmt:
		if n.Body != nil {
			Walk(n.Body, fn)
		}
		for _, c := range n.Catches {
			Walk(c, fn)
		}
		if n.Finally != nil {
			Walk(n.Finally, fn)
		}
	case *CatchClause:
		for _, typ := range n.Types {
			Walk(typ, fn)
		}
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *TrapStmt:
		if n.Type != nil {
			Walk(n.Type, fn)
		}
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *FlowControlStmt:
		Walk(n.Label, fn)
		Walk(n.Pipeline, fn)
	case *FunctionDef:
		for _, param := range n.Params {
			Walk(param, fn)
		}
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *UsingStmt:
		Walk(n.Name, fn)
	case *DataStmt:
		for _, c := range n.Commands {
			Walk(c, fn)
		}
		if n.Body != nil {
			Walk(n.Body, fn)
		}
	case *TypeDef:
		for _, attr := range n.Attributes {
			Walk(attr, fn)
		}
		for _, bt := range n.BaseTypes {
			Walk(bt, fn)
		}
		for _, m := range n.Members {
			Walk(m, fn)
		}
	case *MemberDef:
		for _, attr := range n.Attributes {
			Walk(attr, fn)
		}
		if n.Type != nil {
			Walk(n.Type, fn)
		}
		for _, param := range n.Params {
			Walk(param, fn)
		}
		Walk(n.Init, fn)
		if n.Body != nil {
			Walk(n.Body, fn)
		}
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
	case *NamedBlock:
		return n == nil
	case *StmtBlock:
		return n == nil
	case *NamedAttrArg:
		return n == nil
	case *Attribute:
		return n == nil
	case *Parameter:
		return n == nil
	case *ParamBlock:
		return n == nil
	case *AssignmentStmt:
		return n == nil
	case *IfClause:
		return n == nil
	case *IfStmt:
		return n == nil
	case *SwitchClause:
		return n == nil
	case *SwitchStmt:
		return n == nil
	case *ForStmt:
		return n == nil
	case *ForEachStmt:
		return n == nil
	case *WhileStmt:
		return n == nil
	case *DoStmt:
		return n == nil
	case *CatchClause:
		return n == nil
	case *TryStmt:
		return n == nil
	case *TrapStmt:
		return n == nil
	case *FlowControlStmt:
		return n == nil
	case *FunctionDef:
		return n == nil
	case *UsingStmt:
		return n == nil
	case *DataStmt:
		return n == nil
	case *MemberDef:
		return n == nil
	case *TypeDef:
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
			for _, u := range v.Using {
				printNode(u, depth+1)
			}
			printNode(v.ParamBlock, depth+1)
			printNode(v.DynamicParam, depth+1)
			printNode(v.Begin, depth+1)
			printNode(v.Process, depth+1)
			printNode(v.EndBlock, depth+1)
			printNode(v.Clean, depth+1)
			for _, tr := range v.Traps {
				printNode(tr, depth+1)
			}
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
		case *NamedBlock:
			_, err = fmt.Fprintf(w, "%sNamedBlock(%s)\n", indent, v.Kind)
			for _, tr := range v.Traps {
				printNode(tr, depth+1)
			}
			for _, s := range v.Stmts {
				printNode(s, depth+1)
			}
		case *StmtBlock:
			_, err = fmt.Fprintf(w, "%sStmtBlock\n", indent)
			for _, tr := range v.Traps {
				printNode(tr, depth+1)
			}
			for _, s := range v.Stmts {
				printNode(s, depth+1)
			}
		case *ParamBlock:
			_, err = fmt.Fprintf(w, "%sParamBlock(attrs=%d, params=%d)\n", indent, len(v.Attributes), len(v.Params))
			for _, a := range v.Attributes {
				printNode(a, depth+1)
			}
			for _, p := range v.Params {
				printNode(p, depth+1)
			}
		case *Parameter:
			_, err = fmt.Fprintf(w, "%sParameter\n", indent)
			for _, a := range v.Attributes {
				printNode(a, depth+1)
			}
			printNode(v.Type, depth+1)
			printNode(v.Name, depth+1)
			printNode(v.Default, depth+1)
		case *Attribute:
			_, err = fmt.Fprintf(w, "%sAttribute\n", indent)
			printNode(v.Type, depth+1)
			for _, a := range v.PosArgs {
				printNode(a, depth+1)
			}
			for _, na := range v.NamedArgs {
				printNode(na, depth+1)
			}
		case *NamedAttrArg:
			_, err = fmt.Fprintf(w, "%sNamedAttrArg(%q)\n", indent, v.Name)
			printNode(v.Value, depth+1)
		case *AssignmentStmt:
			_, err = fmt.Fprintf(w, "%sAssignmentStmt(op=%s)\n", indent, v.Op)
			printNode(v.Left, depth+1)
			printNode(v.Right, depth+1)
		case *IfStmt:
			_, err = fmt.Fprintf(w, "%sIfStmt(clauses=%d)\n", indent, len(v.Clauses))
			for _, c := range v.Clauses {
				printNode(c, depth+1)
			}
			printNode(v.Else, depth+1)
		case *IfClause:
			_, err = fmt.Fprintf(w, "%sIfClause\n", indent)
			printNode(v.Cond, depth+1)
			printNode(v.Body, depth+1)
		case *SwitchStmt:
			_, err = fmt.Fprintf(w, "%sSwitchStmt(label=%q, flags=%v)\n", indent, v.Label, v.Flags)
			printNode(v.File, depth+1)
			printNode(v.Condition, depth+1)
			for _, c := range v.Clauses {
				printNode(c, depth+1)
			}
		case *SwitchClause:
			_, err = fmt.Fprintf(w, "%sSwitchClause(default=%v)\n", indent, v.Default)
			printNode(v.Condition, depth+1)
			printNode(v.Body, depth+1)
		case *ForStmt:
			_, err = fmt.Fprintf(w, "%sForStmt(label=%q)\n", indent, v.Label)
			printNode(v.Init, depth+1)
			printNode(v.Cond, depth+1)
			printNode(v.Iter, depth+1)
			printNode(v.Body, depth+1)
		case *ForEachStmt:
			_, err = fmt.Fprintf(w, "%sForEachStmt(label=%q, parallel=%v)\n", indent, v.Label, v.Parallel)
			printNode(v.ThrottleLimit, depth+1)
			printNode(v.Variable, depth+1)
			printNode(v.Collection, depth+1)
			printNode(v.Body, depth+1)
		case *WhileStmt:
			_, err = fmt.Fprintf(w, "%sWhileStmt(label=%q)\n", indent, v.Label)
			printNode(v.Cond, depth+1)
			printNode(v.Body, depth+1)
		case *DoStmt:
			_, err = fmt.Fprintf(w, "%sDoStmt(label=%q, until=%v)\n", indent, v.Label, v.Until)
			printNode(v.Body, depth+1)
			printNode(v.Cond, depth+1)
		case *TryStmt:
			_, err = fmt.Fprintf(w, "%sTryStmt(catches=%d)\n", indent, len(v.Catches))
			printNode(v.Body, depth+1)
			for _, c := range v.Catches {
				printNode(c, depth+1)
			}
			printNode(v.Finally, depth+1)
		case *CatchClause:
			_, err = fmt.Fprintf(w, "%sCatchClause(types=%d)\n", indent, len(v.Types))
			for _, typ := range v.Types {
				printNode(typ, depth+1)
			}
			printNode(v.Body, depth+1)
		case *TrapStmt:
			_, err = fmt.Fprintf(w, "%sTrapStmt\n", indent)
			printNode(v.Type, depth+1)
			printNode(v.Body, depth+1)
		case *FlowControlStmt:
			_, err = fmt.Fprintf(w, "%sFlowControlStmt(%s)\n", indent, v.Kind)
			printNode(v.Label, depth+1)
			printNode(v.Pipeline, depth+1)
		case *FunctionDef:
			_, err = fmt.Fprintf(w, "%sFunctionDef(%s %q)\n", indent, v.Kind, v.Name)
			for _, p := range v.Params {
				printNode(p, depth+1)
			}
			printNode(v.Body, depth+1)
		case *UsingStmt:
			_, err = fmt.Fprintf(w, "%sUsingStmt(%s)\n", indent, v.Kind)
			printNode(v.Name, depth+1)
		case *DataStmt:
			_, err = fmt.Fprintf(w, "%sDataStmt(var=%q)\n", indent, v.Variable)
			for _, c := range v.Commands {
				printNode(c, depth+1)
			}
			printNode(v.Body, depth+1)
		case *TypeDef:
			_, err = fmt.Fprintf(w, "%sTypeDef(%s %q)\n", indent, v.Kind, v.Name)
			for _, a := range v.Attributes {
				printNode(a, depth+1)
			}
			for _, bt := range v.BaseTypes {
				printNode(bt, depth+1)
			}
			for _, m := range v.Members {
				printNode(m, depth+1)
			}
		case *MemberDef:
			_, err = fmt.Fprintf(w, "%sMemberDef(name=%q, static=%v, hidden=%v)\n", indent, v.Name, v.Static, v.Hidden)
			for _, a := range v.Attributes {
				printNode(a, depth+1)
			}
			printNode(v.Type, depth+1)
			for _, p := range v.Params {
				printNode(p, depth+1)
			}
			printNode(v.Init, depth+1)
			printNode(v.Body, depth+1)
		}
	}
	printNode(node, 0)
	return err
}

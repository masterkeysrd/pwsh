package syntax

type slab[T any] struct {
	buf       []T
	nextChunk int
}

func (s *slab[T]) alloc(initChunk, maxChunk int) *T {
	if len(s.buf) == 0 {
		if s.nextChunk == 0 {
			s.nextChunk = initChunk
		} else if s.nextChunk < maxChunk {
			s.nextChunk *= 2
			if s.nextChunk > maxChunk {
				s.nextChunk = maxChunk
			}
		}
		s.buf = make([]T, s.nextChunk)
	}
	ptr := &s.buf[0]
	s.buf = s.buf[1:]
	return ptr
}

type sliceSlab[T any] struct {
	buf       []T
	nextChunk int
}

// copy packs src into a contiguous slab slice with cap == len (3-index slice)
// so any caller-side append cannot overwrite adjacent arena entries.
func (s *sliceSlab[T]) copy(src []T, initChunk, maxChunk int) []T {
	n := len(src)
	if n == 0 {
		return nil
	}
	if len(s.buf) < n {
		if s.nextChunk == 0 {
			s.nextChunk = initChunk
		} else if s.nextChunk < maxChunk {
			s.nextChunk *= 2
			if s.nextChunk > maxChunk {
				s.nextChunk = maxChunk
			}
		}
		sz := s.nextChunk
		if sz < n {
			sz = n
		}
		s.buf = make([]T, sz)
	}
	out := s.buf[:n:n]
	copy(out, src)
	s.buf = s.buf[n:]
	return out
}

// nodeArena batches per-parse AST node and slice allocations into small contiguous slabs.
// Resetting p.arena at the end of ParseString releases all references so every returned
// *ScriptBlock is independently garbage-collected.
type nodeArena struct {
	bareWords   slab[BareWord]
	params      slab[CommandParameter]
	vars        slab[VariableExpr]
	stringLits  slab[StringLit]
	expStrings  slab[ExpandableString]
	numbers     slab[NumberLit]
	commands    slab[Command]
	cmdExprs    slab[CommandExpr]
	pipelines   slab[Pipeline]
	binaryExprs slab[BinaryExpr]
	memberExprs slab[MemberExpr]
	scriptBlks  slab[ScriptBlock]
	stmtBlks    slab[StmtBlock]
	assignStmts slab[AssignmentStmt]

	cmdElems  sliceSlab[CommandElement]
	pipeElems sliceSlab[PipelineElement]
	stmts     sliceSlab[Stmt]
	nodes     sliceSlab[Node]
}

func (a *nodeArena) newBareWord() *BareWord          { return a.bareWords.alloc(4, 64) }
func (a *nodeArena) newParam() *CommandParameter     { return a.params.alloc(4, 32) }
func (a *nodeArena) newVariable() *VariableExpr      { return a.vars.alloc(4, 64) }
func (a *nodeArena) newStringLit() *StringLit        { return a.stringLits.alloc(4, 32) }
func (a *nodeArena) newExpString() *ExpandableString { return a.expStrings.alloc(2, 32) }
func (a *nodeArena) newNumberLit() *NumberLit        { return a.numbers.alloc(2, 32) }
func (a *nodeArena) newCommand() *Command            { return a.commands.alloc(4, 32) }
func (a *nodeArena) newCommandExpr() *CommandExpr    { return a.cmdExprs.alloc(2, 32) }
func (a *nodeArena) newPipeline() *Pipeline          { return a.pipelines.alloc(2, 32) }
func (a *nodeArena) newBinaryExpr() *BinaryExpr      { return a.binaryExprs.alloc(2, 32) }
func (a *nodeArena) newMemberExpr() *MemberExpr      { return a.memberExprs.alloc(2, 32) }
func (a *nodeArena) newScriptBlock() *ScriptBlock    { return a.scriptBlks.alloc(2, 16) }
func (a *nodeArena) newStmtBlock() *StmtBlock        { return a.stmtBlks.alloc(2, 16) }
func (a *nodeArena) newAssignStmt() *AssignmentStmt  { return a.assignStmts.alloc(2, 16) }

func (a *nodeArena) copyCmdElems(src []CommandElement) []CommandElement {
	return a.cmdElems.copy(src, 8, 128)
}
func (a *nodeArena) copyPipeElems(src []PipelineElement) []PipelineElement {
	return a.pipeElems.copy(src, 4, 64)
}
func (a *nodeArena) copyStmts(src []Stmt) []Stmt {
	return a.stmts.copy(src, 4, 64)
}
func (a *nodeArena) copyNodes(src []Node) []Node {
	return a.nodes.copy(src, 4, 64)
}

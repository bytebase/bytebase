package base

// BuildPathAST links nodes in order into a PathAST, returning nil when nodes is empty.
func BuildPathAST(nodes []SelectorNode) *PathAST {
	if len(nodes) == 0 {
		return nil
	}
	pathAST := NewPathAST(nodes[0])
	current := pathAST.Root
	for _, next := range nodes[1:] {
		current.SetNext(next)
		current = next
	}
	return pathAST
}

package base

import "fmt"

var (
	_ SelectorNode = (*ItemSelector)(nil)
	_ SelectorNode = (*ArraySelector)(nil)
)

// PathAST is a document field path, such as a.b[1].c.
type PathAST struct {
	Root SelectorNode
}

type SelectorNode interface {
	toString() string
	GetIdentifier() string
	SetNext(SelectorNode)
	GetNext() SelectorNode
}

type ItemSelector struct {
	Identifier string
	Next       SelectorNode
}

type ArraySelector struct {
	Identifier string
	Index      int
	Next       SelectorNode
}

func NewPathAST(selectorNode SelectorNode) *PathAST {
	return &PathAST{
		Root: selectorNode,
	}
}

// BuildPathAST links nodes in order into a PathAST, returning nil when nodes is empty.
func BuildPathAST(nodes []SelectorNode) *PathAST {
	if len(nodes) == 0 {
		return nil
	}
	for i := 1; i < len(nodes); i++ {
		nodes[i-1].SetNext(nodes[i])
	}
	return NewPathAST(nodes[0])
}

func (p *PathAST) String() (string, error) {
	return p.Root.toString(), nil
}

// withNext appends the rest of the path after s.
func withNext(s string, next SelectorNode) string {
	if next == nil {
		return s
	}
	return s + "." + next.toString()
}

func NewItemSelector(identifier string) *ItemSelector {
	return &ItemSelector{
		Identifier: identifier,
	}
}

func (n *ItemSelector) toString() string {
	return withNext(n.Identifier, n.Next)
}

func (n *ItemSelector) GetNext() SelectorNode {
	return n.Next
}

func (n *ItemSelector) SetNext(next SelectorNode) {
	n.Next = next
}

func (n *ItemSelector) GetIdentifier() string {
	return n.Identifier
}

func NewArraySelector(identifier string, index int) *ArraySelector {
	return &ArraySelector{
		Identifier: identifier,
		Index:      index,
	}
}

func (n *ArraySelector) toString() string {
	return withNext(fmt.Sprintf("%s[%d]", n.Identifier, n.Index), n.Next)
}

func (n *ArraySelector) GetNext() SelectorNode {
	return n.Next
}

func (n *ArraySelector) SetNext(next SelectorNode) {
	n.Next = next
}

func (n *ArraySelector) GetIdentifier() string {
	return n.Identifier
}

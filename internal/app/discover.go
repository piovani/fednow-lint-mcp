package app

import "github.com/piovani/fednow-lint-mcp/internal/xmltree"

// message is an AppHdr or Document element and the path of whatever wraps it.
type message struct {
	node   *xmltree.Node
	parent string
}

func (m message) path() string { return m.parent + "/" + m.node.Name.Local }

// findMessages returns the outermost AppHdr and Document elements.
func findMessages(n *xmltree.Node, parent string, found []message) []message {
	if n.Name.Local == "AppHdr" || n.Name.Local == "Document" {
		return append(found, message{n, parent})
	}
	for _, child := range n.Children {
		found = findMessages(child, parent+"/"+n.Name.Local, found)
	}
	return found
}

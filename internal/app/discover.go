package app

import (
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// message is an AppHdr or Document element and the path of whatever wraps it.
type message struct {
	node   *xmltree.Node
	parent string
}

func (m message) path() string { return m.parent + "/" + domain.Shorten(m.node.Name.Local) }

// findMessages returns the outermost AppHdr and Document elements.
func findMessages(root *xmltree.Node) []message {
	var found []message
	var wrappers []string
	var walk func(n *xmltree.Node)
	walk = func(n *xmltree.Node) {
		if n.Name.Local == "AppHdr" || n.Name.Local == "Document" {
			found = append(found, message{n, joinPath(wrappers)})
			return
		}
		wrappers = append(wrappers, domain.Shorten(n.Name.Local))
		for _, child := range n.Children {
			walk(child)
		}
		wrappers = wrappers[:len(wrappers)-1]
	}
	walk(root)
	return found
}

// joinPath is only called for messages: joining the path of every element would be
// quadratic in the size of a document with long names.
func joinPath(segments []string) string {
	if len(segments) == 0 {
		return ""
	}
	return "/" + strings.Join(segments, "/")
}

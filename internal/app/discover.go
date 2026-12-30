package app

import (
	"slices"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// wrapper is one element around the messages. Messages share their wrappers, so that
// the path of an envelope is only built for the issues that are reported.
type wrapper struct {
	parent *wrapper
	name   string
}

func (w *wrapper) path() string {
	var names []string
	for ; w != nil; w = w.parent {
		names = append(names, w.name)
	}
	slices.Reverse(names)
	if len(names) == 0 {
		return ""
	}
	return "/" + strings.Join(names, "/")
}

// message is an AppHdr or Document element and whatever wraps it.
type message struct {
	node    *xmltree.Node
	wrapper *wrapper
}

func (m message) path() string { return m.wrapper.path() + "/" + domain.Shorten(m.node.Name.Local) }

// findMessages returns the outermost AppHdr and Document elements.
func findMessages(n *xmltree.Node, around *wrapper, found []message) []message {
	if n.Name.Local == "AppHdr" || n.Name.Local == "Document" {
		return append(found, message{n, around})
	}
	inside := &wrapper{around, domain.Shorten(n.Name.Local)}
	for _, child := range n.Children {
		found = findMessages(child, inside, found)
	}
	return found
}

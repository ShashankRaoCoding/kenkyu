// Package xmltree is a small, lenient XML tree for PubMed and PMC (JATS) records.
// It comes from kazu.
//
// encoding/xml struct mapping drops text inside inline markup such as <i> or
// <sup>, which is common in abstracts and article bodies, so records are parsed
// into a generic tree and text is collected from every descendant instead.
package xmltree

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// Node is an element, or a text node (Data) when Name is empty.
type Node struct {
	Name     string
	Attr     map[string]string
	Children []*Node
	Data     string
}

func newDecoder(data []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	return d
}

// Parse builds a tree and returns its root element.
func Parse(data []byte) (*Node, error) {
	d := newDecoder(data)
	root := &Node{Name: "#document"}
	stack := []*Node{root}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			n := &Node{Name: t.Name.Local, Attr: map[string]string{}}
			for _, a := range t.Attr {
				n.Attr[a.Name.Local] = a.Value
			}
			top.Children = append(top.Children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			top.Children = append(top.Children, &Node{Data: string(t)})
		}
	}
	for _, c := range root.Children {
		if c.Name != "" {
			return c, nil
		}
	}
	return root, nil
}

// Split returns the raw bytes of every element called name, in document order,
// without parsing their contents.
func Split(data []byte, name string) ([][]byte, error) {
	d := newDecoder(data)
	var out [][]byte
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == name {
			// InputOffset before Token can sit before whitespace; trim to the tag.
			if i := bytes.IndexByte(data[start:], '<'); i >= 0 {
				start += int64(i)
			}
			if err := d.Skip(); err != nil {
				return out, err
			}
			out = append(out, bytes.Clone(data[start:d.InputOffset()]))
		}
	}
}

// Child returns the first direct child element with this name.
func (n *Node) Child(name string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Path follows direct children: n.Path("Article", "Journal", "Title").
func (n *Node) Path(names ...string) *Node {
	for _, name := range names {
		n = n.Child(name)
	}
	return n
}

// ChildrenNamed returns direct child elements with this name.
func (n *Node) ChildrenNamed(name string) []*Node {
	if n == nil {
		return nil
	}
	var out []*Node
	for _, c := range n.Children {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

// FindAll returns every descendant element with this name, depth first.
func (n *Node) FindAll(name string) []*Node {
	var out []*Node
	n.Walk(func(c *Node) bool {
		if c != n && c.Name == name {
			out = append(out, c)
		}
		return true
	})
	return out
}

// Walk visits n and its descendant elements; returning false skips a subtree.
func (n *Node) Walk(fn func(*Node) bool) {
	if n == nil || n.Name == "" {
		return
	}
	if !fn(n) {
		return
	}
	for _, c := range n.Children {
		c.Walk(fn)
	}
}

// Text joins all descendant text with single spaces.
func (n *Node) Text() string {
	if n == nil {
		return ""
	}
	var parts []string
	var collect func(*Node)
	collect = func(m *Node) {
		if m.Name == "" {
			parts = append(parts, m.Data)
			return
		}
		for _, c := range m.Children {
			collect(c)
		}
	}
	collect(n)
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// Get returns an attribute value, or "".
func (n *Node) Get(attr string) string {
	if n == nil {
		return ""
	}
	return n.Attr[attr]
}

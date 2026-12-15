package client

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// XMLNode is a lightweight, order- and attribute-preserving XML DOM node.
// Local element names and original attributes (including xmlns and version) are
// preserved verbatim so read-modify-write PUTs against Hikvision ISAPI never
// mangle default namespaces or drop unknown firmware fields.
type XMLNode struct {
	Name     string
	Attr     []xml.Attr
	Text     string
	Children []*XMLNode
}

// ParseXML parses an XML document into an XMLNode tree.
func ParseXML(data []byte) (*XMLNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*XMLNode
	var root *XMLNode

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			attrs := make([]xml.Attr, len(t.Attr))
			copy(attrs, t.Attr)
			node := &XMLNode{
				Name: t.Name.Local,
				Attr: attrs,
			}
			if len(stack) == 0 {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)

		case xml.CharData:
			if len(stack) > 0 {
				cur := stack[len(stack)-1]
				cur.Text += string(t)
			}

		case xml.EndElement:
			if len(stack) > 0 {
				cur := stack[len(stack)-1]
				if len(cur.Children) > 0 {
					cur.Text = ""
				}
				stack = stack[:len(stack)-1]
			}
		}
	}

	if root == nil {
		return nil, fmt.Errorf("parse xml: empty document")
	}
	return root, nil
}

// Find locates the first descendant matching a slash-separated path relative
// to n (e.g. "Video/videoCodecType" or "supplementLightMode").
func (n *XMLNode) Find(path string) *XMLNode {
	parts := splitPath(path)
	cur := n
	for _, p := range parts {
		if cur == nil {
			return nil
		}
		var next *XMLNode
		for _, ch := range cur.Children {
			if ch.Name == p {
				next = ch
				break
			}
		}
		cur = next
	}
	return cur
}

// FindAll returns all direct children of the parent at path matching the final segment.
func (n *XMLNode) FindAll(path string) []*XMLNode {
	parts := splitPath(path)
	if len(parts) == 0 {
		return nil
	}
	parent := n
	for _, p := range parts[:len(parts)-1] {
		parent = parent.Find(p)
		if parent == nil {
			return nil
		}
	}
	target := parts[len(parts)-1]
	var out []*XMLNode
	for _, ch := range parent.Children {
		if ch.Name == target {
			out = append(out, ch)
		}
	}
	return out
}

// Has reports whether an element exists at path.
func (n *XMLNode) Has(path string) bool {
	return n.Find(path) != nil
}

// Get returns the text value of the element at path.
func (n *XMLNode) Get(path string) (string, bool) {
	node := n.Find(path)
	if node == nil {
		return "", false
	}
	return node.Text, true
}

// Set updates the text value of the element at path, creating intermediate
// child elements if they do not exist. Returns true if the value changed.
func (n *XMLNode) Set(path, value string) bool {
	parts := splitPath(path)
	cur := n
	for _, p := range parts {
		var next *XMLNode
		for _, ch := range cur.Children {
			if ch.Name == p {
				next = ch
				break
			}
		}
		if next == nil {
			next = &XMLNode{Name: p}
			cur.Children = append(cur.Children, next)
		}
		cur = next
	}
	if cur.Text == value {
		return false
	}
	cur.Text = value
	return true
}

// Delete removes the first child matching path, if present. Returns true if an
// element was removed.
func (n *XMLNode) Delete(path string) bool {
	parts := splitPath(path)
	if len(parts) == 0 {
		return false
	}
	parent := n
	if len(parts) > 1 {
		parent = n.Find(strings.Join(parts[:len(parts)-1], "/"))
		if parent == nil {
			return false
		}
	}
	leaf := parts[len(parts)-1]
	for i, ch := range parent.Children {
		if ch.Name == leaf {
			parent.Children = append(parent.Children[:i], parent.Children[i+1:]...)
			return true
		}
	}
	return false
}

// Marshal serializes the tree back to UTF-8 XML, preserving element order and
// original attributes (including xmlns and version).
func (n *XMLNode) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	if err := writeNode(&buf, n); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeNode(buf *bytes.Buffer, n *XMLNode) error {
	buf.WriteByte('<')
	buf.WriteString(n.Name)
	for _, a := range n.Attr {
		buf.WriteByte(' ')
		if a.Name.Space != "" && a.Name.Space != "xmlns" {
			buf.WriteString(a.Name.Space)
			buf.WriteByte(':')
		} else if a.Name.Space == "xmlns" {
			buf.WriteString("xmlns:")
		}
		buf.WriteString(a.Name.Local)
		buf.WriteString(`="`)
		if err := xml.EscapeText(buf, []byte(a.Value)); err != nil {
			return err
		}
		buf.WriteByte('"')
	}
	buf.WriteByte('>')

	if len(n.Children) > 0 {
		buf.WriteByte('\n')
		for _, ch := range n.Children {
			if err := writeNode(buf, ch); err != nil {
				return err
			}
		}
	} else if n.Text != "" {
		if err := xml.EscapeText(buf, []byte(n.Text)); err != nil {
			return err
		}
	}

	buf.WriteString("</")
	buf.WriteString(n.Name)
	buf.WriteString(">\n")
	return nil
}

func splitPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

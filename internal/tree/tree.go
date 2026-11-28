// Package tree renders a list of file paths as an indented directory tree.
package tree

import (
	"sort"
	"strings"
)

// Node is a file or directory in the tree.
type Node struct {
	Name     string
	IsDir    bool
	Children []*Node
}

// Build creates a tree named rootName from slash-separated relative paths.
func Build(rootName string, paths []string) *Node {
	root := &Node{Name: rootName, IsDir: true}
	for _, p := range paths {
		root.insert(strings.Split(p, "/"))
	}
	root.sortRecursive()
	return root
}

// insert walks/creates nodes along parts. Note the pointer receiver (*Node):
// we mutate the node in place instead of copying it.
func (n *Node) insert(parts []string) {
	if len(parts) == 0 {
		return
	}
	name := parts[0]
	isDir := len(parts) > 1

	var child *Node
	for _, c := range n.Children {
		if c.Name == name {
			child = c
			break
		}
	}
	if child == nil {
		child = &Node{Name: name, IsDir: isDir}
		n.Children = append(n.Children, child)
	}
	child.insert(parts[1:])
}

// sortRecursive puts directories first, then sorts by name.
func (n *Node) sortRecursive() {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return a.Name < b.Name
	})
	for _, c := range n.Children {
		c.sortRecursive()
	}
}

// Render returns the tree as text using box-drawing characters.
func (n *Node) Render() string {
	var sb strings.Builder
	sb.WriteString(label(n) + "\n")
	n.renderChildren(&sb, "")
	return sb.String()
}

func (n *Node) renderChildren(sb *strings.Builder, prefix string) {
	for i, c := range n.Children {
		last := i == len(n.Children)-1
		connector, childPrefix := "├── ", prefix+"│   "
		if last {
			connector, childPrefix = "└── ", prefix+"    "
		}
		sb.WriteString(prefix + connector + label(c) + "\n")
		c.renderChildren(sb, childPrefix)
	}
}

func label(n *Node) string {
	if n.IsDir {
		return n.Name + "/"
	}
	return n.Name
}

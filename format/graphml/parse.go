package graphml

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/loov/layout"
)

// Parse reads a GraphML document and returns every top-level graph in it.
// Node and edge "label" and node "shape" data keys are applied; graphs
// nested inside nodes are flattened into their parent.
func Parse(r io.Reader) ([]*layout.Graph, error) {
	var file File
	dec := xml.NewDecoder(r)
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.Trim(string(v), " \t\n\r") == "" {
				continue
			}
		}
		return nil, fmt.Errorf("unexpected content after </graphml>")
	}

	// data keys may use ids different from their attribute names
	keyName := map[string]string{}
	for _, key := range file.Key {
		name := key.AttrName
		if name == "" {
			name = key.ID
		}
		keyName[key.ID] = name
	}

	var graphs []*layout.Graph
	for _, src := range file.Graphs {
		graph := layout.NewGraph()
		graph.ID = src.ID
		graph.Directed = src.EdgeDefault == Directed
		if err := declareNodes(graph, src); err != nil {
			return nil, err
		}
		if err := convertGraph(graph, src, keyName, graph.Directed); err != nil {
			return nil, err
		}
		graphs = append(graphs, graph)
	}

	return graphs, nil
}

// ParseFile reads a GraphML file and returns every top-level graph in it.
func ParseFile(path string) ([]*layout.Graph, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return Parse(file)
}

// ParseString parses a GraphML document from s and returns every
// top-level graph in it, see Parse.
func ParseString(s string) ([]*layout.Graph, error) {
	return Parse(strings.NewReader(s))
}

// Nested graphs share node IDs. Collect them before resolving any edge,
// since a nested graph may refer to a node declared later in its parent.
func declareNodes(graph *layout.Graph, src *Graph) error {
	for i, n := range src.Node {
		if n.ID == "" {
			return fmt.Errorf("graph %q: node %d has no id", src.ID, i)
		}
		if !graph.AddNode(layout.NewNode(n.ID)) {
			return fmt.Errorf("graph %q: duplicate node %q", src.ID, n.ID)
		}
		for _, sub := range n.Graph {
			if err := declareNodes(graph, sub); err != nil {
				return err
			}
		}
	}
	return nil
}

func convertGraph(graph *layout.Graph, src *Graph, keyName map[string]string, directed bool) error {
	// a nested graph without edgedefault inherits the enclosing default
	switch src.EdgeDefault {
	case Directed, Undirected:
		directed = src.EdgeDefault == Directed
	case "":
	default:
		return fmt.Errorf("graph %q: invalid edgedefault %q", src.ID, src.EdgeDefault)
	}
	for _, srcnode := range src.Node {
		node := graph.Node(srcnode.ID)
		for _, attr := range srcnode.Attrs {
			value := attrText(attr)
			switch keyName[attr.Key] {
			case "label":
				node.Label = value
			case "shape":
				node.Shape = layout.Shape(value)
			case "tooltip":
				node.Tooltip = value
			}
		}

		for _, sub := range srcnode.Graph {
			if err := convertGraph(graph, sub, keyName, directed); err != nil {
				return err
			}
		}
	}

	for i, srcedge := range src.Edge {
		if srcedge.Source == "" || srcedge.Target == "" {
			return fmt.Errorf("graph %q: edge %d has an empty endpoint", src.ID, i)
		}
		from, to := graph.NodeByID[srcedge.Source], graph.NodeByID[srcedge.Target]
		if from == nil || to == nil {
			return fmt.Errorf("graph %q: edge %d from %q to %q has an undeclared endpoint", src.ID, i, srcedge.Source, srcedge.Target)
		}
		edge := layout.NewEdge(from, to)
		edge.Directed = directed
		if srcedge.Directed != nil {
			edge.Directed = *srcedge.Directed
		}
		for _, attr := range srcedge.Attrs {
			value := attrText(attr)
			switch keyName[attr.Key] {
			case "label":
				edge.Label = value
			case "tooltip":
				edge.Tooltip = value
			}
		}

		graph.AddEdge(edge)
	}

	return nil
}

// attrText returns the plain text of a data element, unescaping the inner xml
func attrText(attr Attr) string {
	var text strings.Builder
	dec := xml.NewDecoder(strings.NewReader(string(attr.Value)))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if chars, ok := tok.(xml.CharData); ok {
			text.Write(chars)
		}
	}

	return text.String()
}

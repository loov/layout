package graphml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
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
	keys := dataKeys{names: make(map[string]string)}
	for _, key := range file.Key {
		name := key.AttrName
		if name == "" {
			name = key.ID
		}
		keys.names[key.ID] = name
		if key.Default != nil {
			if key.For == "node" || key.For == "all" || key.For == "" {
				setNode(&keys.node, name, *key.Default)
			}
			if key.For == "edge" || key.For == "all" || key.For == "" {
				setEdge(&keys.edge, name, *key.Default)
			}
		}
	}

	var graphs []*layout.Graph
	for _, src := range file.Graphs {
		graph := layout.NewGraph()
		graph.ID = src.ID
		graph.Directed = src.EdgeDefault == Directed
		if err := declareNodes(graph, src); err != nil {
			return nil, err
		}
		if err := convertGraph(graph, src, &keys, graph.Directed); err != nil {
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

type dataKeys struct {
	names map[string]string
	node  layout.Node
	edge  layout.Edge
}

func setNode(node *layout.Node, name, value string) {
	switch name {
	case "label":
		node.Label, node.NoLabel = value, value == ""
	case "shape":
		node.Shape = layout.Shape(value)
	case "tooltip":
		node.Tooltip = value
	}
}

func setEdge(edge *layout.Edge, name, value string) {
	switch name {
	case "label":
		edge.Label = value
	case "tooltip":
		edge.Tooltip = value
	}
}

func convertGraph(graph *layout.Graph, src *Graph, keys *dataKeys, directed bool) error {
	// a nested graph without edgedefault inherits the enclosing default
	if len(src.Hyperedge) > 0 {
		return fmt.Errorf("graph %q: hyperedges are unsupported", src.ID)
	}
	switch src.EdgeDefault {
	case Directed, Undirected:
		directed = src.EdgeDefault == Directed
	case "":
	default:
		return fmt.Errorf("graph %q: invalid edgedefault %q", src.ID, src.EdgeDefault)
	}
	for _, srcnode := range src.Node {
		node := graph.Node(srcnode.ID)
		node.Label, node.NoLabel = keys.node.Label, keys.node.NoLabel
		node.Shape, node.Tooltip = keys.node.Shape, keys.node.Tooltip
		for _, attr := range srcnode.Attrs {
			name := keys.names[attr.Key]
			switch name {
			case "layout.width", "layout.height":
				v, err := strconv.ParseFloat(attrText(attr), 64)
				if err != nil {
					return err
				}
				if name == "layout.width" {
					node.MinSize.X = layout.Length(v)
				} else {
					node.MinSize.Y = layout.Length(v)
				}
			case "layout.fixed", "layout.invisible":
				v, err := strconv.ParseBool(attrText(attr))
				if err != nil {
					return err
				}
				if name == "layout.fixed" {
					node.FixedSize = v
				} else {
					node.Invisible = v
				}
			case "layout.turns":
				v, err := strconv.ParseUint(attrText(attr), 10, 8)
				if err != nil {
					return err
				}
				node.Turns = layout.Turns(v)
			case "label", "shape", "tooltip":
				setNode(node, name, attrText(attr))
			}
		}

		seen := map[string]bool{}
		for _, port := range srcnode.Port {
			if port.Name == "" || seen[port.Name] {
				return fmt.Errorf("node %q: empty or repeated port %q", node.ID, port.Name)
			}
			seen[port.Name] = true
			p := layout.Port{Name: port.Name}
			for _, attr := range port.Attrs {
				switch name := keys.names[attr.Key]; name {
				case "side":
					p.Side = layout.Compass(attrText(attr))
				case "offset", "stub":
					v, err := strconv.ParseFloat(attrText(attr), 64)
					if err != nil {
						return fmt.Errorf("port %q %s: %w", p.Name, name, err)
					}
					if name == "offset" {
						p.Offset = layout.Length(v)
					} else {
						p.Stub = layout.Length(v)
					}
				}
			}
			switch p.Side {
			case layout.CompassAuto:
			// Logical ports carry a name on the edge but no physical point.
			case layout.North, layout.South, layout.West, layout.East:
				node.Ports = append(node.Ports, p)
			default:
				return fmt.Errorf("port %q: invalid side %q", p.Name, p.Side)
			}
		}

		for _, sub := range srcnode.Graph {
			if err := convertGraph(graph, sub, keys, directed); err != nil {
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
		edge.FromField, edge.ToField = srcedge.SourcePort, srcedge.TargetPort
		edge.Directed = directed
		if srcedge.Directed != nil {
			edge.Directed = *srcedge.Directed
		}
		edge.Label, edge.Tooltip = keys.edge.Label, keys.edge.Tooltip
		for _, attr := range srcedge.Attrs {
			name := keys.names[attr.Key]
			switch name {
			case "layout.net":
				edge.Net = attrText(attr)
			case "layout.invisible":
				v, err := strconv.ParseBool(attrText(attr))
				if err != nil {
					return err
				}
				edge.Invisible = v
			case "label", "tooltip":
				setEdge(edge, name, attrText(attr))
			}
		}

		graph.AddEdge(edge)
	}

	return nil
}

// attrText returns the plain text of a data element, unescaping the inner xml
func attrText(attr Attr) string {
	var text strings.Builder
	dec := xml.NewDecoder(bytes.NewReader(attr.Value))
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

package layout

import (
	"maps"
	"math"
	"slices"

	"github.com/loov/layout/internal/draw"
)

// turnRounds is how many times turnNodes turns the nodes again from where
// the last layout put the other ends
const turnRounds = 4

// turnSweeps is how many times at most turnNodes tries every other
// orientation of every node
const turnSweeps = 3

// pickTurns costs the port a node hangs from by its side, on top of how
// far it faces from its other ends, which costs from 0 to 2
const (
	// hangAcross is for facing across the way the part hangs, which
	// costs as much as facing away
	hangAcross = 2
	// hangBelow is for hanging from the bottom rather than the top
	hangBelow = 0.5
)

// turnNodes lays out a graph with nodes that may turn, see Node.Turns, in
// the orientations that lead the ports to the other ends with the fewest
// crossings and bends: from a layout with their ports free, it turns
// every node so that its ports face where their other ends are, see
// pickTurns, lays the graph out again, and repeats from there while the
// orientations change. Facing where the other ends are now misses how
// the ranks would follow a turned node, so then every node tries its
// other orientations, and keeps one where Diagnose scores the layout
// better, in sweeps while that helps; nodes that hang from a port keep
// theirs, which follows how
// schematics are drawn rather than the score. It returns the orientations
// of the layout that scores best, nil when no node may turn.
func turnNodes(graph *Graph, opts Options) (map[*Node]Orientation, error) {
	var turnable []*Node
	for _, node := range graph.Nodes {
		if len(node.Turns.Orientations()) > 1 {
			turnable = append(turnable, node)
		}
	}
	if len(turnable) == 0 || pinned(graph) {
		return nil, nil
	}

	var best *Layout
	bestScore := math.MaxInt
	var bestOrient map[*Node]Orientation
	try := func(o map[*Node]Orientation) (*Layout, error) {
		l, err := layoutTurned(graph, opts, o, turnPass{})
		if err != nil {
			return nil, err
		}
		if score := Diagnose(l).Score(); score < bestScore {
			best, bestScore, bestOrient = l, score, o
		}
		return l, nil
	}
	l, err := layoutTurned(graph, opts, nil, turnPass{free: true})
	if err != nil {
		return nil, err
	}
	var orient map[*Node]Orientation
	var hanging map[*Node]bool
	for range turnRounds {
		next, hangs := pickTurns(l, turnable)
		if orient != nil && maps.Equal(next, orient) {
			break
		}
		orient, hanging = next, hangs
		l, err = try(orient)
		if err != nil {
			return nil, err
		}
	}

	neighbors := turnNeighbors(graph, hanging)

	// a layout for every other orientation of every node, in sweeps
	// while one helps, and with the nodes on its wires turned again to
	// face their ends there, as a turn can pay only with theirs; a few at
	// a time, or those near crossings, if large graphs make this slow
	for range turnSweeps {
		improved := false
		for _, node := range turnable {
			if hanging[node] {
				continue
			}
			for _, o := range node.Turns.Orientations() {
				if o == bestOrient[node] {
					continue
				}
				trial := maps.Clone(bestOrient)
				trial[node] = o
				before := best
				l, err := try(trial)
				if err != nil {
					return nil, err
				}
				if len(neighbors[node]) > 0 {
					next, _ := pickTurns(l, neighbors[node])
					follow := maps.Clone(trial)
					maps.Copy(follow, next)
					if !maps.Equal(follow, trial) {
						if _, err := try(follow); err != nil {
							return nil, err
						}
					}
				}
				improved = improved || best != before
			}
		}
		if !improved {
			break
		}
	}
	return bestOrient, nil
}

// turnNeighbors returns for each node that may turn the others on its
// wires that may turn, but not those that hang from a port, see pickTurns.
func turnNeighbors(graph *Graph, hanging map[*Node]bool) map[*Node][]*Node {
	ids := wireIDs(graph.Edges)
	onWire := map[int][]*Node{}
	for i, edge := range graph.Edges {
		if ids[i] < 0 {
			continue
		}
		for _, node := range []*Node{edge.From, edge.To} {
			if node.Turns != 0 && !slices.Contains(onWire[ids[i]], node) {
				onWire[ids[i]] = append(onWire[ids[i]], node)
			}
		}
	}
	neighbors := map[*Node][]*Node{}
	for _, nodes := range onWire {
		for _, a := range nodes {
			for _, b := range nodes {
				if a != b && !hanging[b] && !slices.Contains(neighbors[a], b) {
					neighbors[a] = append(neighbors[a], b)
				}
			}
		}
	}
	return neighbors
}

// turn turns the nodes as orient says: their records restack, see
// assignDefaults, their ports turn, see hierarchical, and their minimum
// size turns here; free leaves the ports of the nodes that may turn free
func (graph *lgraph) turn(orient map[*Node]Orientation, free bool) {
	for _, node := range graph.Nodes {
		if graph.Pinned {
			continue
		}
		node.orient = orient[node.def]
		if node.orient.Quarters()%2 == 1 {
			node.Radius.X, node.Radius.Y = node.Radius.Y, node.Radius.X
		}
	}
	if !free {
		return
	}
	for _, edge := range graph.Edges {
		if edge.From.Turns != 0 {
			edge.FromPort = CompassAuto
		}
		if edge.To.Turns != 0 {
			edge.ToPort = CompassAuto
		}
	}
}

// pickTurns returns the orientation of each node in turnable, among those
// it allows, whose ports face the other ends of their edges in l best,
// and the nodes that hang from a port: an end costs 1 - cos of the
// angle between the way its port faces and the way to the other end, 0
// when facing it and 2 when facing away. A node of two ports with edges
// at one of them alone, a part whose other end is not drawn, hangs from
// that one: it goes on the top, or else the bottom, as a part hangs
// below the line it is on in a schematic, but for a net of two pins, see
// Edge.Net, which is no line to hang across; parts that stack in a
// column on one wire hang to its side instead. The first orientation
// allowed wins a tie.
func pickTurns(l *Layout, turnable []*Node) (orient map[*Node]Orientation, hanging map[*Node]bool) {
	ends := map[*Node][]turnEnd{}
	fields := map[*Node][]string{} // see hangingPort
	for i, edge := range l.Graph.Edges {
		path := l.Edges[i].Path
		if edge.Invisible || edge.From == edge.To || len(path) < 2 {
			continue
		}
		fromPort, toPort := edge.FromPort, edge.ToPort
		if p, ok := edge.From.port(edge.FromField); ok {
			fromPort = p.Side
		}
		if p, ok := edge.To.port(edge.ToField); ok {
			toPort = p.Side
		}
		ends[edge.From] = append(ends[edge.From], turnEnd{fromPort, edge.FromField, path[len(path)-1]})
		ends[edge.To] = append(ends[edge.To], turnEnd{toPort, edge.ToField, path[0]})
		fields[edge.From] = append(fields[edge.From], edge.FromField)
		fields[edge.To] = append(fields[edge.To], edge.ToField)
	}

	// the pins of the wire of each port, see portSets
	sets := portSets{}
	all := map[port]bool{}
	for _, edge := range l.Graph.Edges {
		if netEdge(edge) {
			sets.join(edge)
			all[port{edge.From, edge.FromField}], all[port{edge.To, edge.ToField}] = true, true
		}
	}
	pins := map[port]int{}
	for p := range all {
		pins[sets.root(p)]++
	}

	side := hangSideways(l, turnable, fields, sets, pins)

	orient, hanging = map[*Node]Orientation{}, map[*Node]bool{}
	for _, node := range turnable {
		center := l.Node(node).Center
		hangs := hangingPort(l.Graph, node, fields[node])
		r := sets.root(port{node, hangs})
		if n := pins[r]; hangs != "" && n > 0 && n < 3 {
			hangs = "" // nothing to hang across but the wire to it
		}
		hanging[node] = hangs != ""
		sideways := side[r]
		best, bestCost := Upright, math.Inf(1)
		for _, o := range node.Turns.Orientations() {
			cost := 0.0
			for _, e := range ends[node] {
				d, ok := compassDirs[o.Turn(e.port)]
				if !ok {
					continue
				}
				to := e.far.Sub(center)
				if to.IsZero() {
					continue
				}
				face := Vector{Length(d[0]), Length(d[1])}.Unit()
				cost += 1 - float64(face.Dot(to.Unit()))
				switch {
				case hangs == "" || e.field != hangs:
				case sideways:
					if d[0] == 0 {
						cost += hangAcross
					}
				case d[1] == 0:
					cost += hangAcross
				case d[1] > 0:
					cost += hangBelow
				}
			}
			if cost < bestCost-1e-9 {
				best, bestCost = o, cost
			}
		}
		orient[node] = best
	}
	return orient, hanging
}

// hangSideways returns for each wire, by the root of its pins, whether
// the parts that hang from it hang to its side: those that stack in a
// column, one above the other, rather than stand in a row, as rungs off a
// wire that runs down past them. Wires of fewer than three pins have none.
func hangSideways(l *Layout, turnable []*Node, fields map[*Node][]string, sets portSets, pins map[port]int) map[port]bool {
	parts := map[port][]*Node{}
	for _, node := range turnable {
		hangs := hangingPort(l.Graph, node, fields[node])
		if r := sets.root(port{node, hangs}); hangs != "" && pins[r] >= 3 {
			parts[r] = append(parts[r], node)
		}
	}
	side := map[port]bool{}
	for r, nodes := range parts {
		col, row := 0, 0
		for i, a := range nodes {
			for _, b := range nodes[i+1:] {
				p, q := l.Node(a), l.Node(b)
				if p.Left() < q.Right() && q.Left() < p.Right() {
					col++
				}
				if p.Top() < q.Bottom() && q.Top() < p.Bottom() {
					row++
				}
			}
		}
		side[r] = col > row
	}
	return side
}

// turnEnd is an end of an edge at a node that may turn, see pickTurns
type turnEnd struct {
	port  Compass
	field string
	far   Vector // where the other end is
}

// hangingPort returns the field a record of two ports hangs from, the one
// that all its ends are at, given the fields of its ends, or "" when it
// has other ports or ends elsewhere, see pickTurns
func hangingPort(graph *Graph, node *Node, fields []string) string {
	shape := node.Shape
	if shape == Auto {
		shape = graph.Shape
	}
	if len(node.Ports) == 0 && shape != Record || len(fields) == 0 {
		return ""
	}
	ports := make([]string, len(node.Ports))
	for i, p := range node.Ports {
		ports[i] = p.Name
	}
	var walk func(rec *draw.Record)
	walk = func(rec *draw.Record) {
		if rec.Port != "" {
			ports = append(ports, rec.Port)
		}
		for _, f := range rec.Fields {
			walk(f)
		}
	}
	if len(node.Ports) == 0 {
		walk(draw.ParseRecord(node.DefaultLabel(), graph.RankDir.Sideways()))
	}
	if len(ports) != 2 || !slices.Contains(ports, fields[0]) {
		return ""
	}
	for _, f := range fields {
		if f != fields[0] {
			return ""
		}
	}
	return fields[0]
}

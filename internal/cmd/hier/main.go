// Command hier runs the hierarchical layout stages one at a time and
// reports statistics about the topology alone. It uses unit edges and
// unsized nodes and ignores ports, rank constraints and clusters. Use
// glay to check the positions in the full drawing.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
	"github.com/loov/layout/internal/hier"
	"github.com/loov/layout/internal/output"
)

var (
	informat = flag.String("S", "", "input format")

	verbose     = flag.Bool("v", false, "verbose output")
	veryVerbose = flag.Bool("vv", false, "very-verbose output")
)

func info(format string, args ...any) {
	if *verbose {
		fmt.Fprintf(os.Stderr, format, args...)
		if !strings.HasSuffix(format, "\n") {
			fmt.Fprint(os.Stderr, "\n")
		}
	}
}

// fail reports an error, whether verbose or not, and exits
func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func main() {
	flag.Parse()

	input := flag.Arg(0)
	destination := flag.Arg(1)

	if input == "" {
		fmt.Fprintln(os.Stderr, "input is missing")
		flag.Usage()
		os.Exit(1)
	}

	*verbose = *verbose || *veryVerbose

	if *informat == "" {
		// try to detect input format
		switch strings.ToLower(filepath.Ext(input)) {
		case ".dot":
			*informat = "dot"
		case ".gv":
			*informat = "dot"
		}
	}

	if *informat == "" {
		fmt.Fprintln(os.Stderr, "unable to detect input format")
		flag.Usage()
		os.Exit(1)
	}

	var graphs []*layout.Graph
	var err error

	info("parsing %q", input)

	switch *informat {
	case "dot":
		graphs, err = dot.ParseFile(input)
	default:
		fmt.Fprintf(os.Stderr, "unknown input format %q\n", *informat)
		flag.Usage()
		os.Exit(1)
	}

	if err != nil || len(graphs) == 0 {
		if len(graphs) == 0 && err == nil {
			err = errors.New("file doesn't contain graphs")
		}
		fail("failed to parse %q: %v", input, err)
	}

	if len(graphs) != 1 {
		info("parsed %v graphs", len(graphs))
	} else {
		info("parsed 1 graph")
	}

	graphdef := graphs[0]
	if len(graphs) > 1 {
		fmt.Fprintf(os.Stderr, "file %q contains multiple graphs, processing only first\n", input)
	}

	info("\nCONVERTING")

	nodeID := map[*layout.Node]hier.ID{}

	graph := &hier.Graph{}
	for _, nodedef := range graphdef.Nodes {
		node := graph.AddNode()
		nodeID[nodedef] = node.ID
		node.Label = nodedef.ID
	}
	for _, edge := range graphdef.Edges {
		from, to := nodeID[edge.From], nodeID[edge.To]
		graph.AddEdge(graph.Nodes[from], graph.Nodes[to])
	}

	if *verbose {
		info("  nodes: %-8v roots: %-8v", graph.NodeCount(), graph.CountRoots())
		info("  edges: %-8v links: %-8v", graph.CountEdges(), graph.CountUndirectedLinks())
		info("  cycle: %-8v", graph.IsCyclic())
	}

	done := stage("DECYCLING")
	hier.Decycle(graph)
	done()
	if *verbose {
		info("  nodes: %-8v roots: %-8v", graph.NodeCount(), graph.CountRoots())
		info("  edges: %-8v links: %-8v", graph.CountEdges(), graph.CountUndirectedLinks())
	}

	done = stage("RANKING")
	hier.Rank(graph)
	done()
	if *verbose {
		info("  ranks: %-8v   avg: %-8.2f   stddev: %-8.2f", len(graph.ByRank), rankWidthAverage(graph), rankWidthStdDev(graph))
	}
	dumpRanks(graph)

	done = stage("ADDING VIRTUALS")
	hier.AddVirtuals(graph)
	done()
	if *verbose {
		info("  nodes: %-8v roots: %-8v", graph.NodeCount(), graph.CountRoots())
		info("  edges: %-8v links: %-8v", graph.CountEdges(), graph.CountUndirectedLinks())
		// TODO: add info about crossings
		info("  ranks: %-8v   avg: %-8.2f   stddev: %-8.2f", len(graph.ByRank), rankWidthAverage(graph), rankWidthStdDev(graph))
	}
	dumpRanks(graph)

	done = stage("ORDERING")
	hier.OrderRanks(graph)
	done()
	// TODO: add info about crossings
	dumpRanks(graph)

	// TODO: add step about initial positions
	// TODO: add average, max, total edge length

	done = stage("POSITIONING")
	hier.Position(graph, hier.Balanced)
	done()
	// TODO: add average, max, total edge length

	done = stage("OUTPUTTING")

	err = output.Write(destination, func(w io.Writer) error {
		_, err := io.WriteString(w, graph.EdgeMatrixString())
		return err
	})
	if err != nil {
		fail("writing %q failed: %v", destination, err)
	}
	done()
}

// stage announces a stage and returns a func that reports its time
func stage(name string) (done func()) {
	info("\n%s", name)
	start := time.Now()
	return func() {
		info("   time: %.3f ms", float64(time.Since(start).Nanoseconds())/1e6)
	}
}

// dumpRanks lists the nodes of every rank when very verbose
func dumpRanks(graph *hier.Graph) {
	if !*veryVerbose {
		return
	}
	for i, rank := range graph.ByRank {
		info("   %4d-  count: %-2d      %v", i, len(rank), rank)
	}
}

func rankWidthAverage(graph *hier.Graph) float64 {
	if len(graph.ByRank) == 0 {
		return 0
	}
	return float64(len(graph.Nodes)) / float64(len(graph.ByRank))
}

func rankWidthStdDev(graph *hier.Graph) float64 {
	if len(graph.ByRank) < 2 {
		return 0
	}

	averageWidth := rankWidthAverage(graph)
	total := float64(0)
	for _, rank := range graph.ByRank {
		deviation := float64(len(rank)) - averageWidth
		total += deviation * deviation
	}

	return math.Sqrt(total / float64(len(graph.ByRank)-1))
}

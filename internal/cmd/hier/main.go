// Command hier runs the hierarchical layout stages one at a time and
// reports statistics about each, for debugging the layout algorithm.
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
	output := flag.Arg(1)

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

	var start, stop time.Time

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

	info("\nDECYCLING")
	start = time.Now()
	hier.Decycle(graph)
	stop = time.Now()

	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
		info("  nodes: %-8v roots: %-8v", graph.NodeCount(), graph.CountRoots())
		info("  edges: %-8v links: %-8v", graph.CountEdges(), graph.CountUndirectedLinks())
	}

	info("\nRANKING")
	start = time.Now()
	hier.Rank(graph)
	stop = time.Now()
	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
		info("  ranks: %-8v   avg: %-8.2f   var: %-8.2f", len(graph.ByRank), rankWidthAverage(graph), rankWidthVariance(graph))
		if *veryVerbose {
			for i, rank := range graph.ByRank {
				info("   %4d-  count: %-2d      %v", i, len(rank), rank)
			}
		}
	}

	info("\nADDING VIRTUALS")
	start = time.Now()
	hier.AddVirtuals(graph)
	stop = time.Now()
	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
		info("  nodes: %-8v roots: %-8v", graph.NodeCount(), graph.CountRoots())
		info("  edges: %-8v links: %-8v", graph.CountEdges(), graph.CountUndirectedLinks())
		// TODO: add info about crossings
		info("  ranks: %-8v   avg: %-8.2f   var: %-8.2f", len(graph.ByRank), rankWidthAverage(graph), rankWidthVariance(graph))
		if *veryVerbose {
			for i, rank := range graph.ByRank {
				info("   %4d-  count: %-2d      %v", i, len(rank), rank)
			}
		}
	}

	info("\nORDERING")
	start = time.Now()
	hier.OrderRanks(graph)
	stop = time.Now()
	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
		// TODO: add info about crossings
		if *veryVerbose {
			for i, rank := range graph.ByRank {
				info("   %4d-  count: %-2d      %v", i, len(rank), rank)
			}
		}
	}

	// TODO: add step about initial positions
	// TODO: add average, max, total edge length

	info("\nPOSITIONING")
	start = time.Now()
	hier.Position(graph, true, false, hier.Balanced)
	stop = time.Now()
	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
		// TODO: add average, max, total edge length
	}

	info("\nOUTPUTTING")

	start = time.Now()

	var out io.Writer
	if output == "" {
		out = os.Stdout
	} else {
		file, err := os.Create(output)
		if err != nil {
			fail("unable to create file %q: %v", output, err)
		}
		defer file.Close()
		out = file
	}

	// there is no hier -> svg writer, dump the edge matrix
	_, err = io.WriteString(out, graph.EdgeMatrixString())
	if err != nil {
		fail("writing %q failed: %v", output, err)
	}

	stop = time.Now()
	if *verbose {
		info("   time: %.3f ms", float64(stop.Sub(start).Nanoseconds())/1e6)
	}
}

func rankWidthAverage(graph *hier.Graph) float64 {
	return float64(len(graph.Nodes)) / float64(len(graph.ByRank))
}

func rankWidthVariance(graph *hier.Graph) float64 {
	if graph.NodeCount() < 2 {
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

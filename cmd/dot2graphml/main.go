// Command dot2graphml converts dot files to GraphML that yEd can open.
//
// Usage:
//
//	dot2graphml [-erase-labels] [-set-shape shape] input.dot [output.graphml]
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
	"github.com/loov/layout/format/graphml"
	"github.com/loov/layout/internal/output"
)

var (
	eraseLabels = flag.Bool("erase-labels", false, "erase custom labels")
	setShape    = flag.String("set-shape", "", "override default shape")
)

func main() {
	flag.Parse()
	args := flag.Args()
	if len(args) > 2 {
		fmt.Fprintln(os.Stderr, "too many arguments, expected input and optional output")
		os.Exit(1)
	}

	var graphs []*layout.Graph
	var err error
	if len(args) >= 1 {
		graphs, err = dot.ParseFile(args[0])
	} else {
		graphs, err = dot.Parse(os.Stdin)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to parse input:", err)
		os.Exit(1)
		return
	}

	for _, graph := range graphs {
		for _, node := range graph.Nodes {
			if *eraseLabels {
				node.Label = ""
			}
			if *setShape != "" {
				node.Shape = layout.Shape(*setShape)
			}
		}
	}

	if err := output.Write(flag.Arg(1), func(w io.Writer) error { return graphml.Write(w, graphs...) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

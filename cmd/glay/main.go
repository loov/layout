// Command glay lays out a graph and writes it as an image.
//
// Usage:
//
//	glay [-s dot] [-t svg|dot|json|graphml|txt|ans] [-o output] [-g name] [-q fast|quality] [-l hierarchical|force] [-align balanced|left|right] [-ranks auto|tied|free] [-colors 16|truecolor] [-bg color] [-safe] [input]
//
// The input format is detected from the file extension when -s is not set;
// input "-" or no input reads stdin (dot unless -s is set). Files with
// several graphs need -g to pick one by name or index.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"

	"github.com/loov/layout"
	"github.com/loov/layout/format/dot"
	"github.com/loov/layout/format/graphml"
	"github.com/loov/layout/format/json"
	"github.com/loov/layout/format/svg"
	"github.com/loov/layout/format/text"
)

var (
	cpuprofile = flag.String("cpuprofile", "", "profile cpu usage")
	memprofile = flag.String("memprofile", "", "profile memory usage")

	informat  = flag.String("s", "", "input format")
	outformat = flag.String("t", "", "output format: svg, dot, json, graphml, txt, ans (default from the output file extension, svg for stdout)")
	outfile   = flag.String("o", "", "output file (default stdout)")
	pick      = flag.String("g", "", "graph to lay out when the input has several, by name or index")
	quality   = flag.String("q", "", "layout preset: fast, quality (default balanced)")
	algorithm = flag.String("l", "hierarchical", "layout algorithm: hierarchical, force")
	align     = flag.String("align", "balanced", "hierarchical node alignment along the ranks: balanced, left, right (top, bottom when sideways)")
	ranks     = flag.String("ranks", "auto", "hierarchical: whether nodes of a rank stay in line: tied, free, or auto, free for graphs with nets")
	colors    = flag.String("colors", "16", "ans colors: 16 follows the terminal theme, truecolor keeps them exact")
	bg        = flag.String("bg", "", "ans background for the whole drawing, as a color name or #RRGGBB")
	safe      = flag.Bool("safe", false, "txt and ans: draw diamonds without Symbols for Legacy Computing, which fewer fonts have")

	verbose = flag.Bool("v", false, "verbose output")
)

func infof(format string, args ...any) {
	if *verbose {
		fmt.Fprintf(os.Stderr, format, args...)
		if !strings.HasSuffix(format, "\n") {
			fmt.Fprint(os.Stderr, "\n")
		}
	}
}

func errorf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format, args...)
	if !strings.HasSuffix(format, "\n") {
		fmt.Fprint(os.Stderr, "\n")
	}
}

func main() {
	flag.Parse()

	input := flag.Arg(0)
	output := *outfile
	if output == "" {
		output = flag.Arg(1)
	}
	if input == "" || input == "-" {
		input = "-"
		if *informat == "" {
			*informat = "dot"
		}
	}

	if *informat == "" {
		// try to detect input format
		switch strings.ToLower(filepath.Ext(input)) {
		case ".dot":
			*informat = "dot"
		case ".gv":
			*informat = "dot"
		case ".graphml":
			*informat = "graphml"
		}
	}

	if *outformat == "" {
		// try to detect output format
		switch strings.ToLower(filepath.Ext(output)) {
		case ".svg":
			*outformat = "svg"
		case ".dot", ".gv":
			*outformat = "dot"
		case ".json":
			*outformat = "json"
		case ".txt":
			*outformat = "txt"
		case ".ans":
			*outformat = "ans"
		case ".graphml":
			*outformat = "graphml"
		case "":
			if output == "" {
				*outformat = "svg"
			}
		}
	}

	if *informat == "" || *outformat == "" {
		errorf("unable to detect input or output format")
		flag.Usage()
		os.Exit(1)
		return
	}

	// ans options are checked for every format, so that typos show
	textOpts := text.Options{NoLegacyGlyphs: *safe}
	switch *colors {
	case "16":
	case "truecolor", "24bit":
		textOpts.Palette = text.TrueColor
	default:
		errorf("unknown colors %q", *colors)
		os.Exit(1)
	}

	if *bg != "" {
		var ok bool
		textOpts.Background, ok = layout.ParseColor(*bg)
		if !ok {
			errorf("unknown background color %q", *bg)
			os.Exit(1)
		}
	}

	var write func(io.Writer, *layout.Layout) error
	switch *outformat {
	case "svg":
		write = svg.Write
	case "dot":
		write = func(w io.Writer, l *layout.Layout) error { return dot.Write(w, l) }
	case "json":
		write = json.Write
	case "txt", "text":
		write = func(w io.Writer, l *layout.Layout) error { return text.WriteOptions(w, l, textOpts) }
	case "graphml":
		write = func(w io.Writer, l *layout.Layout) error { return graphml.Write(w, l.Graph) }
	case "ans", "ansi":
		write = func(w io.Writer, l *layout.Layout) error { return text.WriteColor(w, l, textOpts) }
	default:
		errorf("unknown output format %q", *outformat)
		os.Exit(1)
		return
	}

	if *cpuprofile != "" {
		f, err := os.Create(*cpuprofile)
		if err != nil {
			errorf("unable to create cpu-profile %q: %v", *cpuprofile, err)
			os.Exit(1)
		}
		defer f.Close()
		if err := pprof.StartCPUProfile(f); err != nil {
			errorf("unable to start cpu-profile: %v", err)
			os.Exit(1)
		}
		defer pprof.StopCPUProfile()
	}

	if *memprofile != "" {
		defer func() {
			f, err := os.Create(*memprofile)
			if err != nil {
				errorf("unable to create mem-profile %q: %v", *memprofile, err)
				os.Exit(1)
			}
			defer f.Close()

			runtime.GC()
			if err := pprof.WriteHeapProfile(f); err != nil {
				errorf("unable to start mem-profile: %v", err)
				os.Exit(1)
			}
		}()
	}

	var graphs []*layout.Graph
	var err error

	infof("parsing %q", input)

	in := io.Reader(os.Stdin)
	if input != "-" {
		file, err := os.Open(input)
		if err != nil {
			errorf("unable to open %q: %v", input, err)
			os.Exit(1)
		}
		defer file.Close()
		in = file
	}
	switch *informat {
	case "dot":
		graphs, err = dot.Parse(in)
	case "graphml":
		graphs, err = graphml.Parse(in)
	default:
		errorf("unknown input format %q", *informat)
		flag.Usage()
		os.Exit(1)
		return
	}

	if err != nil || len(graphs) == 0 {
		if len(graphs) == 0 && err == nil {
			err = errors.New("file doesn't contain graphs")
		}
		errorf("failed to parse %q: %v", input, err)
		os.Exit(1)
		return
	}

	if len(graphs) != 1 {
		infof("parsed %v graphs", len(graphs))
	} else {
		infof("parsed 1 graph")
	}

	graph := graphs[0]
	if *pick != "" {
		graph = nil
		for i, g := range graphs {
			if g.ID == *pick || fmt.Sprint(i) == *pick {
				graph = g
			}
		}
		if graph == nil {
			errorf("no graph %q in %q", *pick, input)
			os.Exit(1)
		}
	} else if len(graphs) > 1 {
		errorf("%q contains %v graphs, pick one with -g", input, len(graphs))
		os.Exit(1)
	}

	// layout
	var opts layout.Options
	switch *quality {
	case "":
	case "fast":
		opts = layout.Fast
	case "quality":
		opts = layout.Quality
	default:
		errorf("unknown preset %q", *quality)
		os.Exit(1)
	}

	switch *ranks {
	case "auto":
	case "tied":
		opts.Ranks = layout.RanksTied
	case "free":
		opts.Ranks = layout.RanksFree
	default:
		errorf("unknown ranks %q", *ranks)
		os.Exit(1)
	}
	switch *align {
	case "balanced":
	case "left", "top":
		opts.Align = layout.AlignLeft
	case "right", "bottom":
		opts.Align = layout.AlignRight
	default:
		errorf("unknown alignment %q", *align)
		os.Exit(1)
	}

	switch *outformat {
	case "txt", "text", "ans", "ansi":
		opts.ForText = true
	}
	var result *layout.Layout
	switch *algorithm {
	case "hierarchical":
		result, err = layout.Hierarchical(graph, opts)
	case "force":
		result, err = layout.Force(graph, layout.ForceOptions{ForText: opts.ForText})
	default:
		err = fmt.Errorf("unknown algorithm %q", *algorithm)
	}

	if err != nil {
		errorf("layout failed: %v", err)
		os.Exit(1)
		return
	}

	// output
	var out io.Writer
	if output == "" {
		out = os.Stdout
	} else {
		file, err := os.Create(output)
		if err != nil {
			errorf("unable to create file %q: %v", output, err)
			os.Exit(1)
			return
		}
		defer file.Close()
		out = file
	}

	err = write(out, result)
	if err != nil {
		errorf("writing %q failed: %v", output, err)
		os.Exit(1)
		return
	}
}

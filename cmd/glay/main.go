// Command glay lays out a graph and writes it as an image.
//
// Usage:
//
//	glay [-s dot] [-t svg|dot|json|graphml|txt|ans] [-o output] [-g name] [-q fast|quality] [-l hierarchical|force] [-align balanced|left|right] [-ranks auto|tied|free] [-colors 16|truecolor] [-bg color] [-safe] [input]
//
// The input format is detected from the file extension when -s is not set;
// input "-" or no input reads stdin (dot unless -s is set). Files with
// several graphs need -g to pick one by name or index.
// GraphML exports the graph without computing drawing coordinates.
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
	"github.com/loov/layout/internal/output"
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

func main() {
	flag.Parse()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run does the work of main, returning instead of exiting so that the
// profiles are written and the files closed
func run() (err error) {
	if flag.NArg() > 2 || *outfile != "" && flag.NArg() > 1 {
		return errors.New("too many arguments")
	}
	input := flag.Arg(0)
	destination := *outfile
	if destination == "" {
		destination = flag.Arg(1)
	}
	if input == "" || input == "-" {
		input = "-"
		if *informat == "" {
			*informat = "dot"
		}
	}

	inFormat, outFormat := detectFormats(input, destination)
	if inFormat == "" || outFormat == "" {
		flag.Usage()
		return errors.New("unable to detect input or output format")
	}

	// ans options are checked for every format, so that typos show
	textOpts, err := textOptions()
	if err != nil {
		return err
	}

	var write func(io.Writer, *layout.Layout) error
	switch outFormat {
	case "svg":
		write = svg.Write
	case "dot":
		write = func(w io.Writer, l *layout.Layout) error { return dot.Write(w, l) }
	case "json":
		write = json.Write
	case "txt", "text":
		write = func(w io.Writer, l *layout.Layout) error { return text.WriteOptions(w, l, textOpts) }
	case "graphml":
		// GraphML uses the input graph directly.
	case "ans", "ansi":
		write = func(w io.Writer, l *layout.Layout) error { return text.WriteColor(w, l, textOpts) }
	default:
		return fmt.Errorf("unknown output format %q", outFormat)
	}

	paths := []string{input, destination, *cpuprofile, *memprofile}
	for i := 2; i < len(paths); i++ {
		if paths[i] == "" {
			continue
		}
		for j, other := range paths[:i] {
			if other != "" && !(j == 0 && input == "-") && sameFile(paths[i], other) {
				return fmt.Errorf("profile %q conflicts with %q", paths[i], other)
			}
		}
	}

	if *cpuprofile != "" {
		f, err := os.Create(*cpuprofile)
		if err != nil {
			return fmt.Errorf("unable to create cpu-profile %q: %w", *cpuprofile, err)
		}
		defer f.Close()
		if err := pprof.StartCPUProfile(f); err != nil {
			return fmt.Errorf("unable to start cpu-profile: %w", err)
		}
		defer pprof.StopCPUProfile()
	}

	if *memprofile != "" {
		defer func() {
			if merr := writeMemProfile(*memprofile); err == nil {
				err = merr
			}
		}()
	}

	infof("parsing %q", input)

	in := io.Reader(os.Stdin)
	if input != "-" {
		file, err := os.Open(input)
		if err != nil {
			return fmt.Errorf("unable to open %q: %w", input, err)
		}
		defer file.Close()
		in = file
	}
	var graphs []*layout.Graph
	switch inFormat {
	case "dot":
		graphs, err = dot.Parse(in)
	case "graphml":
		graphs, err = graphml.Parse(in)
	default:
		flag.Usage()
		return fmt.Errorf("unknown input format %q", inFormat)
	}

	if err != nil || len(graphs) == 0 {
		if len(graphs) == 0 && err == nil {
			err = errors.New("file doesn't contain graphs")
		}
		return fmt.Errorf("failed to parse %q: %w", input, err)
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
			if g.ID == *pick {
				graph = g
				break
			}
			if fmt.Sprint(i) == *pick {
				graph = g
			}
		}
		if graph == nil {
			return fmt.Errorf("no graph %q in %q", *pick, input)
		}
	} else if len(graphs) > 1 {
		return fmt.Errorf("%q contains %v graphs, pick one with -g", input, len(graphs))
	}

	opts, err := layoutOptions(outFormat)
	if err != nil {
		return err
	}
	if outFormat == "graphml" {
		if *algorithm != "hierarchical" && *algorithm != "force" {
			return fmt.Errorf("unknown algorithm %q", *algorithm)
		}
		return output.Write(destination, func(w io.Writer) error { return graphml.Write(w, graph) })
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
		return fmt.Errorf("layout failed: %w", err)
	}

	if err := output.Write(destination, func(w io.Writer) error { return write(w, result) }); err != nil {
		return fmt.Errorf("writing %q failed: %w", destination, err)
	}
	return nil
}

// sameFile also compares the directories when the output files do not exist yet.
func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, ex := os.Stat(a)
	y, ey := os.Stat(b)
	if ex == nil && ey == nil {
		return os.SameFile(x, y)
	}
	if filepath.Base(a) != filepath.Base(b) {
		return false
	}
	x, ex = os.Stat(filepath.Dir(a))
	y, ey = os.Stat(filepath.Dir(b))
	return ex == nil && ey == nil && os.SameFile(x, y)
}

// detectFormats returns the input and output formats, from the flags or
// else the file extensions, empty when unknown
func detectFormats(input, output string) (in, out string) {
	in, out = *informat, *outformat
	if in == "" {
		switch strings.ToLower(filepath.Ext(input)) {
		case ".dot", ".gv":
			in = "dot"
		case ".graphml":
			in = "graphml"
		}
	}

	if out == "" {
		switch strings.ToLower(filepath.Ext(output)) {
		case ".svg":
			out = "svg"
		case ".dot", ".gv":
			out = "dot"
		case ".json":
			out = "json"
		case ".txt":
			out = "txt"
		case ".ans":
			out = "ans"
		case ".graphml":
			out = "graphml"
		case "":
			if output == "" {
				out = "svg"
			}
		}
	}
	return in, out
}

// textOptions returns the txt and ans options the flags ask for
func textOptions() (text.Options, error) {
	opts := text.Options{NoLegacyGlyphs: *safe}
	switch *colors {
	case "16":
	case "truecolor", "24bit":
		opts.Palette = text.TrueColor
	default:
		return opts, fmt.Errorf("unknown colors %q", *colors)
	}

	if *bg != "" {
		var ok bool
		opts.Background, ok = layout.ParseColor(*bg)
		if !ok {
			return opts, fmt.Errorf("unknown background color %q", *bg)
		}
	}
	return opts, nil
}

// layoutOptions returns the layout options the flags ask for, for a
// drawing in outFormat
func layoutOptions(outFormat string) (layout.Options, error) {
	var opts layout.Options
	switch *quality {
	case "":
	case "fast":
		opts = layout.Fast
	case "quality":
		opts = layout.Quality
	default:
		return opts, fmt.Errorf("unknown preset %q", *quality)
	}

	switch *ranks {
	case "auto":
	case "tied":
		opts.Ranks = layout.RanksTied
	case "free":
		opts.Ranks = layout.RanksFree
	default:
		return opts, fmt.Errorf("unknown ranks %q", *ranks)
	}
	switch *align {
	case "balanced":
	case "left", "top":
		opts.Align = layout.AlignLeft
	case "right", "bottom":
		opts.Align = layout.AlignRight
	default:
		return opts, fmt.Errorf("unknown alignment %q", *align)
	}

	switch outFormat {
	case "txt", "text", "ans", "ansi":
		opts.ForText = true
	}
	return opts, nil
}

// writeMemProfile writes the heap profile to path
func writeMemProfile(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("unable to create mem-profile %q: %w", path, err)
	}
	defer f.Close()

	runtime.GC()
	if err := pprof.WriteHeapProfile(f); err != nil {
		return fmt.Errorf("unable to write mem-profile: %w", err)
	}
	return nil
}

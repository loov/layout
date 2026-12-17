package svg

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/loov/layout"
)

func TestSanitizeHTMLRemovesObfuscatedScriptURLs(t *testing.T) {
	for _, url := range []string{
		"javascript:alert(1)", "java&#x09;script:alert(1)",
		"java&#x0a;script:alert(1)", "java&#x0d;script:alert(1)",
		"&#x01;JaVaScRiPt:alert(1)", "da&#x09;ta:text/html,unsafe",
	} {
		t.Run(url, func(t *testing.T) {
			got := sanitizeHTML(`<a href="` + url + `">click</a>`)
			if strings.Contains(got, "href=") || !strings.Contains(got, "click") {
				t.Fatalf("unsafe URL retained: %s", got)
			}
		})
	}
}

func TestSanitizeHTMLPreservesSafeLinks(t *testing.T) {
	for _, url := range []string{"https://example.com/", "/relative", "#anchor", "mailto:someone@example.com"} {
		t.Run(url, func(t *testing.T) {
			got := sanitizeHTML(`<a href="` + url + `">click</a>`)
			if !strings.Contains(got, `href="`+url+`"`) {
				t.Fatalf("safe link removed: %s", got)
			}
		})
	}
}

func TestWriteIsWellFormedXML(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Node("a").Label = `<<b>x<!-- a -- b --></b><i 1a="v" foo:bar="w" ok="y" ok="z">i</i><foo:bar>t</foo:bar>>`
	graph.Node("b").Label = "x\x01y"
	graph.Node("b").Tooltip = "t\x02￾"
	graph.Edge("a", "b").Label = "<<u>e</u>&amp;<br>z\x0b>"
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(&out)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if start, ok := tok.(xml.StartElement); ok {
			names := []xml.Name{start.Name}
			for _, attr := range start.Attr {
				names = append(names, attr.Name)
			}
			for _, name := range names {
				if name.Space != "" && !strings.Contains(name.Space, "://") {
					t.Errorf("undeclared prefix in %s:%s", name.Space, name.Local)
				}
			}
		}
	}
}

func TestColorsKeepAlpha(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Node("a").FillColor = layout.RGBA{R: 0xFF, A: 0x80}
	graph.Node("b").LineColor = layout.RGB{G: 0xFF}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fill='rgba(255,0,0,0.502)'", "stroke='#00FF00'"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s in\n%s", want, out.String())
		}
	}
}

func TestHTMLClusterLabel(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Clusters = []*layout.Cluster{{ID: "c", Label: "<<b>bold</b>>", Nodes: []*layout.Node{graph.Node("a")}}}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "<b>bold</b></body></foreignObject>") || strings.Contains(out.String(), "&lt;b&gt;") {
		t.Errorf("cluster label not drawn as HTML:\n%s", out.String())
	}
}

func TestSanitizeHTMLRemovesRawTextElements(t *testing.T) {
	for _, tag := range []string{"noscript", "xmp", "noembed", "noframes", "plaintext"} {
		t.Run(tag, func(t *testing.T) {
			got := sanitizeHTML(`<b>ok</b><` + tag + `><img src="x" onerror="alert(1)"/></` + tag + `>`)
			if strings.Contains(got, "onerror") || strings.Contains(got, "<img") {
				t.Fatalf("raw text survived: %s", got)
			}
			if !strings.Contains(got, "<b>ok</b>") {
				t.Fatalf("safe markup removed: %s", got)
			}
		})
	}
}

// TestUnknownArrowDrawsNormal checks that arrow styles without a marker
// of their own still show the edge direction.
func TestUnknownArrowDrawsNormal(t *testing.T) {
	graph := layout.NewDigraph()
	edge := graph.Edge("a", "b")
	edge.ArrowHead, edge.ArrowTail = "diamond", "tee"
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"marker-end='url(#normal)'", "marker-start='url(#normal)'"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
}

// TestInvisible checks that invisible nodes, edges and clusters are left
// out of the drawing.
func TestInvisible(t *testing.T) {
	graph := layout.NewDigraph()
	graph.Node("hidden").Invisible = true
	graph.Edge("hidden", "a")
	graph.Edge("a", "b").Invisible = true
	graph.Edge("a", "b").Label = "secret"
	graph.Clusters = []*layout.Cluster{{ID: "c", Nodes: []*layout.Node{graph.Node("b")}, Invisible: true}}
	l, err := layout.Hierarchical(graph, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	svg := out.String()
	if got := strings.Count(svg, "class='node'"); got != 2 {
		t.Errorf("drew %d nodes, want 2", got)
	}
	if got := strings.Count(svg, "class='edge'"); got != 1 {
		t.Errorf("drew %d edges, want 1", got)
	}
	if strings.Contains(svg, "class='cluster'") || strings.Contains(svg, "secret") {
		t.Errorf("drew an invisible cluster or label:\n%s", svg)
	}
}

func TestRoundedPathCorner(t *testing.T) {
	// the outer control points lie on the segments, the inner ones meet
	// the midpoint along the chord
	path := layout.Path{{X: 0, Y: 0}, {X: 0, Y: 100}, {X: 100, Y: 100}}
	got := roundedPath(path, 8, 100)
	want := "M0,0 L0,92 C0,94 0,96 2,98 C4,100 6,100 8,100 L100,100 "
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestWires draws the edges of a net without markers as its wire, each
// line once
func TestWires(t *testing.T) {
	g := layout.NewDigraph()
	g.Splines = layout.SplinesOrtho
	s := g.Node("s")
	for _, to := range []string{"a", "b", "c"} {
		e := layout.NewEdge(s, g.Node(to))
		e.Net, e.ArrowHead = "n", layout.ArrowNone
		g.AddEdge(e)
	}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	if wires, paths := strings.Count(out.String(), "class='edge wire'"), strings.Count(out.String(), "<path class="); wires != 1 || paths != 1 {
		t.Errorf("%d wires in %d paths, want one:\n%s", wires, paths, out.String())
	}
}

func TestWireMembership(t *testing.T) {
	for _, name := range []string{"X", "Y"} {
		g := layout.NewGraph()
		a, b, c, d := layout.Vector{}, layout.Vector{X: 100, Y: 0}, layout.Vector{X: 0, Y: 100}, layout.Vector{X: 100, Y: 100}
		for i, p := range []*layout.Vector{&a, &b, &c, &d} {
			g.Node(string(rune('a' + i))).Pos = p
		}
		x, y, z := g.Edge("a", "b"), g.Edge("a", "c"), g.Edge("b", "d")
		z.FromField = "separate"
		x.Net, y.Net, z.Net = "X", name, name
		x.Directed = true
		x.Pos, y.Pos, z.Pos = layout.Path{a, b}, layout.Path{a, c}, layout.Path{b, d}
		y.LineWidth, z.LineWidth = 2, 3
		l, err := layout.Hierarchical(g, layout.Options{})
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := Write(&out, l); err != nil {
			t.Fatal(err)
		}
		var wires string
		for _, part := range strings.Split(out.String(), "<path class='edge wire'")[1:] {
			wires += strings.Split(part, "</path>")[0]
		}
		if strings.Count(wires, "M") != 2 || !strings.Contains(wires, "stroke-width='2'") || !strings.Contains(wires, "stroke-width='3'") || strings.Contains(wires, "L100,0 ") {
			t.Fatalf("%s: %s", name, wires)
		}
	}
}

func TestPinnedPrecisionAndWhitespace(t *testing.T) {
	g := layout.NewGraph()
	a, b := g.Node("a"), g.Node("b")
	a.Pos, b.Pos = &layout.Vector{X: 1000000000, Y: 100}, &layout.Vector{X: 1000000064, Y: 100}
	a.Label = "test    test"
	a.FixedSize = true
	g.Shape = layout.Box
	g.Edge("a", "b")
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"x='999999984'", "M1000000016,100 L1000000048,100", "xml:space='preserve'"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %s", part)
		}
	}
}

func TestPaintParentFirst(t *testing.T) {
	g := layout.NewGraph()
	n := g.Node("a")
	outer := &layout.Cluster{Label: "outer", Nodes: []*layout.Node{n}}
	inner := &layout.Cluster{Label: "inner", Nodes: outer.Nodes, Parent: outer}
	g.Clusters = []*layout.Cluster{inner, outer}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	if strings.Index(out.String(), ">outer<") >= strings.Index(out.String(), ">inner<") {
		t.Fatal("child painted before parent")
	}
}

func TestMultilineClusterLabel(t *testing.T) {
	g := layout.NewGraph()
	g.Clusters = []*layout.Cluster{{Nodes: []*layout.Node{g.Node("a")}, Label: "TOP\nMIDDLE\nBOTTOM"}}
	l, err := layout.Hierarchical(g, layout.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, l); err != nil {
		t.Fatal(err)
	}
	y := l.Clusters[0].TopLeft.Y + g.LineHeight/2
	if !strings.Contains(out.String(), "y='"+y.String()+"' font-size='14' fill='#000000'>TOP</text>") {
		t.Fatalf("first line should be centered at y=%v", y)
	}
}

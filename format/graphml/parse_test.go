package graphml

import (
	"strings"
	"testing"
)

func TestNestedGraphsUseTheirOwnEdgeDirectionDefault(t *testing.T) {
	for _, tc := range []struct {
		name, root, nested string
		want               bool
	}{
		{"undirected child", "directed", "undirected", false},
		{"directed child", "undirected", "directed", true},
		{"inherited directed", "directed", "", true},
		{"inherited undirected", "undirected", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `<graphml><graph edgedefault="` + tc.root + `"><node id="parent"><graph` + edgeDefault(tc.nested) + `><node id="a"/><node id="b"/><edge source="a" target="b"/><edge source="b" target="a" directed="true"/><edge source="a" target="a" directed="false"/></graph></node></graph></graphml>`
			graphs, err := Parse(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			edges := graphs[0].Edges
			if len(edges) != 3 {
				t.Fatalf("got %d edges", len(edges))
			}
			if edges[0].Directed != tc.want {
				t.Errorf("nested default = %v, want %v", edges[0].Directed, tc.want)
			}
			if !edges[1].Directed || edges[2].Directed {
				t.Error("explicit edge directions were not preserved")
			}
		})
	}
}

func edgeDefault(value string) string {
	if value == "" {
		return ""
	}
	return ` edgedefault="` + value + `"`
}

func TestInvalidDocument(t *testing.T) {
	for _, input := range []string{
		"<graphml/>trailing", "<graphml/><ERROR>", "<graphml/><graphml/>",
		`<graphml><graph edgedefault="bogus"/></graphml>`,
		`<graphml><graph><node id="a"/><node id="a"/></graph></graphml>`,
		`<graphml><graph><node id="a"/><edge source="a" target="b"/></graph></graphml>`,
	} {
		if _, err := ParseString(input); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestNestedForwardReference(t *testing.T) {
	gs, err := ParseString(`<graphml><graph><node id="a"><graph><edge source="a" target="b"/></graph></node><node id="b"/></graph></graphml> <!--end-->`)
	if err != nil {
		t.Fatal(err)
	}
	if gs[0].Edges[0].To != gs[0].Nodes[1] {
		t.Error("wrong target")
	}
}

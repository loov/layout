package main

import (
	"encoding/json"
	"github.com/loov/layout/internal/draw"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDrawingPaths(t *testing.T) {
	if !slices.Equal(pathsIn("a b.svg\x00c\nd.txt\x00"), []string{"a b.svg", "c\nd.txt"}) {
		t.Fatal("split a filename")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "nested")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"nested/a.svg": "svg", "diagnostics.txt": "a score=0\nnested/a score=800\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	changes, err := collectDirs(dir, dir, true)
	if err != nil || len(changes) != 1 || changes[0].OldStats["score"] != 800 {
		t.Fatalf("%v %v", changes, err)
	}
	var files drawingReader
	files.read(root, "nested")
	if files.err == nil {
		t.Fatal("directory read treated as deletion")
	}
}

// Editing a drawing in the browser runs a second implementation of TextStats.
func TestEditedStats(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	_, script, ok := strings.Cut(page, "function wide(ch)")
	script, _, end := strings.Cut(script, "// showEdited")
	if !ok || !end {
		t.Fatal("missing editor helpers")
	}
	for _, input := range []string{"┌───┐\n┊   ┊\n└ x ┘\n╂▲", "┌─┐ ┌─┐\n│🚀│ │界│\n└─┘ └─┘\n┿─┐"} {
		arg, _ := json.Marshal(input)
		out, err := exec.Command(node, "-e", "const stripColors=s=>s; function wide(ch)"+script+";console.log(JSON.stringify(textStats("+string(arg)+")))").CombinedOutput()
		var got map[string]float64
		if err != nil || json.Unmarshal(out, &got) != nil || !maps.Equal(got, draw.TextStats(input)) {
			t.Errorf("%q gave %s (%v), want %v", input, out, err, draw.TextStats(input))
		}
	}
}

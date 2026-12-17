package main

import (
	"os"
	"path/filepath"
	"slices"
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

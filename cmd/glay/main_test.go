package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidOutputFormatPreservesExistingFile(t *testing.T) {
	if os.Getenv("GLAY_TEST_PROCESS") == "1" {
		os.Args = []string{"glay", "-t", "png", "-o", os.Getenv("GLAY_TEST_OUTPUT")}
		main()
		return
	}
	path := filepath.Join(t.TempDir(), "existing.svg")
	const original = "existing drawing"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInvalidOutputFormatPreservesExistingFile$")
	cmd.Env = append(os.Environ(), "GLAY_TEST_PROCESS=1", "GLAY_TEST_OUTPUT="+path)
	cmd.Stdin = strings.NewReader("digraph {a -> b}")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "unknown output format") {
		t.Fatalf("error = %v, output = %s", err, output)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("output overwritten: %q", got)
	}
}

// glay runs main in a subprocess with args and the graph on stdin
func glay(t *testing.T, args ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestGlayProcess$")
	cmd.Env = append(os.Environ(), "GLAY_TEST_ARGS="+strings.Join(args, "\n"))
	cmd.Stdin = strings.NewReader("digraph {a -> b}")
	return cmd.CombinedOutput()
}

func TestGlayProcess(t *testing.T) {
	if args := os.Getenv("GLAY_TEST_ARGS"); args != "" {
		os.Args = append([]string{"glay"}, strings.Split(args, "\n")...)
		main()
	}
}

func TestOutputFormatFromExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.graphml")
	if output, err := glay(t, "-o", path); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "<graphml") {
		t.Errorf("not GraphML:\n%s", got)
	}

	path = filepath.Join(dir, "out.png")
	if output, err := glay(t, "-o", path); err == nil {
		t.Errorf("unknown extension accepted: %s", output)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("output written for an unknown extension")
	}
}

func TestInvalidTextOptionsFailForEveryFormat(t *testing.T) {
	for _, args := range [][]string{{"-bg", "nope", "-t", "txt"}, {"-colors", "8", "-t", "svg"}, {"-bg", "nope", "-t", "ans"}} {
		if output, err := glay(t, args...); err == nil {
			t.Errorf("%v accepted: %s", args, output)
		}
	}
}

func TestConflictingFiles(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "in.dot")
	alias := filepath.Join(dir, "alias.dot")
	output := filepath.Join(dir, "out.dot")
	const original = "digraph {a}"
	if err := os.WriteFile(input, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(input, alias); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-cpuprofile", input, input}, {"-memprofile", alias, input},
		{"-cpuprofile", output, "-memprofile", output, input},
		{"-memprofile", output, input, output},
		{input, alias, output}, {"-o", output, input, alias},
	} {
		if out, err := glay(t, args...); err == nil {
			t.Errorf("%v succeeded: %.60s", args, out)
		}
		if data, err := os.ReadFile(input); err != nil || string(data) != original {
			t.Fatalf("%v changed input: %v", args, err)
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatalf("%v created output", args)
		}
	}
}
func TestGraphNameBeforeIndex(t *testing.T) {
	input := filepath.Join(t.TempDir(), "in.dot")
	if err := os.WriteFile(input, []byte(`digraph "1" {first} digraph second {second}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := glay(t, "-g", "1", "-t", "graphml", input)
	if err != nil || !strings.Contains(string(out), `id="first"`) {
		t.Fatalf("wrong graph: %v %.120s", err, out)
	}
}

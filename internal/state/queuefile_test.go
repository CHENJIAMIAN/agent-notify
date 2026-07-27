package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadAndTruncateLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "queue.jsonl")
	if err := os.WriteFile(path, []byte("{\"a\":1}\n{\"b\":2}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	lines, err := ReadAndTruncateLines(path)
	if err != nil {
		t.Fatalf("ReadAndTruncateLines() error = %v", err)
	}
	want := []string{`{"a":1}`, `{"b":2}`}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("queue file should be truncated, got %q", string(data))
	}
}

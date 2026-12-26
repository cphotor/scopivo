package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeLog(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendLog(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func testLogWatcher(t *testing.T, content string, procStart float64) (*LogWatcher, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "llama.log")
	writeLog(t, p, content)
	return newLogWatcher(p, procStart, func() float64 { return 5000 }), p
}

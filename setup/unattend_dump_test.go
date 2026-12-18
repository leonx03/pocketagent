package main

import (
	"os"
	"testing"
)

// POCKETAGENT_UNATTEND_OUT=FILE writes the answer file with the advised choices, for the
// CI job that tries it on Windows.
func TestDumpAnswerFile(t *testing.T) {
	out := os.Getenv("POCKETAGENT_UNATTEND_OUT")
	if out == "" {
		t.Skip("set POCKETAGENT_UNATTEND_OUT to write the answer file")
	}
	b, err := RenderAnswerFile(choices(nil), debloatForTest(t), "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

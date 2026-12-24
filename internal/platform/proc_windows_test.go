//go:build windows

package platform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandBatchWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with space")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "echo args.cmd")
	if err := os.WriteFile(script, []byte("@echo off\r\necho [%~1] [%~2] [%3]\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := Command(context.Background(), script, `C:\some path\out.txt`, "two words", "plain").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != `[C:\some path\out.txt] [two words] [plain]` {
		t.Fatalf("output = %q", got)
	}
}

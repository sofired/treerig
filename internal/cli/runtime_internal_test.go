package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/registry/registrytest"
)

func TestDiscardInputOf(t *testing.T) {
	t.Run("gives nothing to flush for a reader that is not a file, as every in-process test hands Main", func(t *testing.T) {
		if discardInputOf(strings.NewReader("y\n")) != nil {
			t.Fatal("a strings.Reader got a flush")
		}
	})

	t.Run("gives nothing to flush for a nil file", func(t *testing.T) {
		var none *os.File
		if discardInputOf(none) != nil {
			t.Fatal("a nil file got a flush")
		}
	})

	t.Run("flushes the descriptor of the file it was given, which fails where that is no terminal", func(t *testing.T) {
		file, err := os.Create(filepath.Join(registrytest.TempDir(t), "stdin"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		flush := discardInputOf(file)
		if flush == nil {
			t.Fatal("a file got no flush")
		}
		if err := flush(); err == nil {
			t.Fatal("flushing a regular file succeeded")
		}
		_ = file.Close()
		if err := flush(); err == nil {
			t.Fatal("flushing a closed file succeeded")
		}
	})
}

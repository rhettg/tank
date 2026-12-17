package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSSHRefreshesLease(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	// Only the replacement VM accepts connections.
	script := `#!/bin/sh
for arg do
    if [ "$arg" = "tester@192.0.2.2" ]; then exit 0; fi
done
exit 255
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	lookup := func() (string, error) { return "192.0.2.2", nil }
	dest, err := waitForSSH(io.Discard, "tester", "192.0.2.1", lookup, nil, 0)
	if err != nil || dest != "tester@192.0.2.2" {
		t.Fatalf("destination %q, error %v", dest, err)
	}
}

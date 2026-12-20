package db

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestMigrationLineEndings(t *testing.T) {
	unix := []byte("SELECT 1;\nSELECT 2;\n")
	win := []byte("SELECT 1;\r\nSELECT 2;\r\n")
	for _, b := range [][]byte{unix, win} {
		a, c := migrationHashes(b)
		if a != fmt.Sprintf("%x", sha256.Sum256(unix)) || c != fmt.Sprintf("%x", sha256.Sum256(win)) {
			t.Fatal("platform-dependent checksum")
		}
	}
	changed, _ := migrationHashes([]byte("SELECT 3;\nSELECT 2;\n"))
	a, c := migrationHashes(unix)
	if changed == a || changed == c {
		t.Fatal("changed SQL accepted")
	}
}

package pgmanager

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/google/uuid"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Run the root suite against a private, temporary cluster. No shared DSN or credentials on disk.
func TestRootSuite(t *testing.T) {
	bin := os.Getenv("LR_TEST_PG_BIN")
	if bin == "" || os.Getenv("LR_ROOT_SUITE") != "1" {
		t.Skip("opt-in isolated integration suite")
	}
	p, e := platform.Instance(t.TempDir(), uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	l, e := p.Listen()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	secret := uuid.NewString()
	c, e := Open(context.Background(), p, bin, secret)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	url := fmt.Sprintf("postgres://lr_owner:%s@localhost:%d/postgres?sslmode=disable&host=%s", secret, c.port, c.host)
	args := []string{"test", "-count=1", "./..."}
	if name := os.Getenv("LR_ACCEPTANCE_CASE"); name != "" {
		args = []string{"test", "-count=1", "-v", "-run", name, "./internal/acceptance"}
	}
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = "../../.."
	cmd.Env = append(os.Environ(), "TEST_DATABASE_URL="+url)
	b, e := cmd.CombinedOutput()
	t.Log(strings.ReplaceAll(string(b), secret, "[hidden]"))
	if e != nil {
		t.Error(e)
	}
}

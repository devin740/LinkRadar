package platform

import (
	"context"
	"github.com/google/uuid"
	"io"
	"testing"
	"time"
)

func TestIPC(t *testing.T) {
	root := t.TempDir() + "/中文 空格"
	if _, e := Instance(root, "../test"); e == nil {
		t.Fatal("traversal")
	}
	p, e := Instance(root, uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	lock, e := p.Lock()
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Unlock()
	if _, e = p.Lock(); e == nil {
		t.Fatal("duplicate")
	}
	l, e := p.Listen()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			c.Write([]byte("ok"))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
	defer cancel()
	c, e := p.Dial(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	b, e := io.ReadAll(c)
	if e != nil || string(b) != "ok" {
		t.Fatal(e)
	}
}

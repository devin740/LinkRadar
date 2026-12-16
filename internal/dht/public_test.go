package dht

import (
	"context"
	"os"
	"testing"
	"time"
)

// This test contacts public peers and exposes the caller's public IP. It must
// never run as a side effect of enabling the worker or the regular test suite.
func TestPublicDHT(t *testing.T) {
	if os.Getenv("LR_TEST_PUBLIC_DHT") != "true" {
		t.Skip("public network test disabled")
	}
	var cursor Cursor
	items, stats, err := Crawl(context.Background(), Options{Bootstrap: os.Getenv("LR_DHT_BOOTSTRAP"), Samples: 24, Lookups: 32, Timeout: 50 * time.Second, Spacing: 125 * time.Millisecond}, &cursor)
	t.Logf("metadata=%d pending=%d stats=%+v", len(items), len(cursor.Queue), stats)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Replies == 0 {
		t.Fatalf("no valid DHT replies: %d queries, %d send errors, %d datagrams", stats.Queries, stats.SendErrors, stats.Datagrams)
	}
	if stats.Verified == 0 {
		t.Log("DHT replies received, metadata retrieval remains unverified")
	}
}

// Create a release manifest locally. Only latest.json and packages go to the web host.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/update"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"log"
	"os"
	"path/filepath"
)

func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func main() {
	initKey := flag.Bool("init", false, "create a new private release key and print the public key")
	key := flag.String("key", "", "path to private release seed outside the repository")
	dir := flag.String("dir", "", "directory with all four installation packages")
	flag.Parse()
	if !filepath.IsAbs(*key) {
		log.Fatal("absolute path to -key required")
	}
	if *initKey {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		must(e)
		f, e := os.OpenFile(*key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		must(e)
		_, e = f.Write(priv.Seed())
		must(e)
		must(f.Close())
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}
	b, e := os.ReadFile(*key)
	must(e)
	if len(b) != ed25519.SeedSize || *dir == "" {
		log.Fatal("invalid seed or missing directory")
	}
	priv := ed25519.NewKeyFromSeed(b)
	if !priv.Public().(ed25519.PublicKey).Equal(update.Key()) {
		log.Fatal("wrong release key")
	}
	feed := update.Feed{Version: wire.Version, Files: map[string]update.Artifact{}}
	for _, target := range []string{"windows-amd64", "darwin-arm64", "linux-amd64"} {
		file := filepath.Join(*dir, update.Filename(feed.Version, target))
		artifact, e := update.Describe(file)
		must(e)
		feed.Files[target] = artifact
	}
	intel, e := update.Describe(filepath.Join(*dir, update.Filename(feed.Version, "darwin-amd64")))
	must(e)
	feed.Intel = &intel
	data, e := feed.Sign(priv)
	must(e)
	must(os.WriteFile(filepath.Join(*dir, "latest.json"), data, 0644))
}

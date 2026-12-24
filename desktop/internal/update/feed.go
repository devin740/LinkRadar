// Package update verifies the stable desktop feed independently of any connected server.
package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const Origin = "https://linkradar.net/app"
const maxSize = 768 << 20
const publicKey = "tuIfDk3PMCrZ3mQqMZv8vUXbvT0pXsumSpOSuI/C9I8="

var formats = map[string]string{"windows-amd64": "exe", "darwin-arm64": "dmg", "linux-amd64": "deb"}
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})$`)
var invalid = errors.New("invalid LinkRadar update")

type Artifact struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Feed struct {
	// Legacy clients require exactly three files. Keep Intel in the signed payload outside that map.
	Intel   *Artifact           `json:"darwin-amd64,omitempty"`
	Version string              `json:"version"`
	Files   map[string]Artifact `json:"files"`
}
type envelope struct {
	Payload   json.RawMessage `json:"payload"`
	Signature []byte          `json:"signature"`
}

func Filename(version, target string) string {
	if target == "darwin-amd64" {
		return fmt.Sprintf("LinkRadar-%s-darwin-amd64.dmg", version)
	}
	return fmt.Sprintf("LinkRadar-%s-%s.%s", version, target, formats[target])
}
func Describe(path string) (Artifact, error) {
	f, err := os.Open(path)
	if err != nil {
		return Artifact{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxSize+1))
	if err != nil {
		return Artifact{}, err
	}
	if n <= 0 || n > maxSize {
		return Artifact{}, invalid
	}
	return Artifact{n, hex.EncodeToString(h.Sum(nil))}, nil
}
func (f Feed) artifact(target string) (Artifact, bool) {
	if target == "darwin-amd64" && f.Intel != nil {
		return *f.Intel, true
	}
	a, ok := f.Files[target]
	return a, ok
}
func (f Feed) validate() error {
	if !versionPattern.MatchString(f.Version) || len(f.Files) != len(formats) {
		return invalid
	}
	targets := []string{"windows-amd64", "darwin-arm64", "linux-amd64"}
	if f.Intel != nil {
		targets = append(targets, "darwin-amd64")
	}
	for _, target := range targets {
		a, _ := f.artifact(target)
		b, e := hex.DecodeString(a.SHA256)
		if e != nil || len(b) != sha256.Size || a.Size <= 0 || a.Size > maxSize {
			return invalid
		}
	}
	return nil
}
func (f Feed) Sign(k ed25519.PrivateKey) ([]byte, error) {
	if e := f.validate(); e != nil {
		return nil, e
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{data, ed25519.Sign(k, data)})
}
func Key() ed25519.PublicKey {
	b, _ := base64.StdEncoding.DecodeString(publicKey)
	return ed25519.PublicKey(b)
}
func verify(data []byte, k ed25519.PublicKey) (Feed, error) {
	var env envelope
	var f Feed
	if len(k) != ed25519.PublicKeySize || json.Unmarshal(data, &env) != nil || !ed25519.Verify(k, env.Payload, env.Signature) || json.Unmarshal(env.Payload, &f) != nil {
		return Feed{}, invalid
	}
	return f, f.validate()
}
func newer(candidate, current string) bool {
	if !versionPattern.MatchString(candidate) || !versionPattern.MatchString(current) {
		return false
	}
	b := strings.Split(current, ".")
	for i, x := range strings.Split(candidate, ".") {
		a, _ := strconv.Atoi(x)
		c, _ := strconv.Atoi(b[i])
		if a != c {
			return a > c
		}
	}
	return false
}

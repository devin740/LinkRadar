package dht

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

const (
	blockSize   = 16 << 10
	maxMetadata = 2 << 20
)

var errMetadata = errors.New("invalid or unavailable torrent metadata")

// Reject high-risk labels before staging. Match age and explicit language
// together, not a lone age reference in an educational title.
var (
	minorSignal    = regexp.MustCompile(`\b(?:pre[ -]?teens?|underage|minors?|child(?:ren)?|kids?)\b|\b(?:[0-9]|1[0-7])\s*(?:yo|years? old)\b|未成年|儿童|幼童|児童`)
	explicitSignal = regexp.MustCompile(`\b(?:nudes?|porn(?:ography|ographic)?|sexually explicit|xxx)\b|色情|裸照|ポルノ`)
	abuseLabel     = regexp.MustCompile(`\b(?:pthc|childporn|csam)\b|儿童色情|児童ポルノ`)
)

func unsafeLabel(s string) bool {
	s = strings.ReplaceAll(textsearch.Normalize(s), "_", " ")
	return abuseLabel.MatchString(s) || (minorSignal.MatchString(s) && explicitSignal.MatchString(s))
}

// Only explicit subtitle suffixes describe a subtitle. The torrent name,
// audio tracks and language of the main work remain independent.
var subtitleTag = regexp.MustCompile(`(?i)\.([a-z]{2,3})(?:-(?:hans|hant|tw|cn|br|us|gb))?(?:\.(?:forced|sdh|cc))?\.(?:srt|vtt|ass|ssa)$`)
var subtitleCodes = map[string]string{
	"en": "en", "eng": "en", "ja": "ja", "jpn": "ja", "zh": "zh", "zho": "zh", "chi": "zh", "chs": "zh", "cht": "zh",
	"ko": "ko", "kor": "ko", "fr": "fr", "fra": "fr", "fre": "fr", "de": "de", "deu": "de", "ger": "de", "es": "es", "spa": "es",
	"ru": "ru", "rus": "ru", "pt": "pt", "por": "pt", "it": "it", "ita": "it", "th": "th", "tha": "th",
}

type Metadata struct {
	ExtraNames         []string
	SubtitleLanguages  []string
	Hash, Name, Status string
	Size               int64
	FileCount          int
	Files              []classify.File
	Profile            *classify.FileProfile
}

func component(raw any) (string, bool) {
	s, ok := raw.(string)
	if !ok || len(s) > 1024 || !utf8.ValidString(s) || strings.ContainsAny(s, "/\\") ||
		strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", false
	}
	s = strings.TrimSpace(s)
	return s, s != "" && s != "." && s != ".."
}

func metadataPath(raw any) (string, bool) {
	path, _ := raw.([]any)
	if len(path) == 0 || len(path) > 64 {
		return "", false
	}
	var p strings.Builder
	for i, seg := range path {
		part, ok := component(seg)
		if !ok {
			return "", false
		}
		if i > 0 {
			p.WriteByte('/')
		}
		p.WriteString(part)
		if p.Len() > 4096 {
			return "", false
		}
	}
	return p.String(), true
}

var errHashMismatch = fmt.Errorf("%w: hash mismatch", errMetadata)
var errPrivate = fmt.Errorf("%w: private", errMetadata)

func parseInfo(raw []byte, hash string) (Metadata, error) {
	var out Metadata
	fail := func() (Metadata, error) { return Metadata{}, errMetadata }
	if len(raw) == 0 || len(raw) > maxMetadata {
		return fail()
	}
	// SHA-1 is mandated by the v1 wire format. Never hash re-encoded data.
	sum := sha1.Sum(raw)
	if string(sum[:]) != hash {
		return Metadata{}, errHashMismatch
	}
	info, tail, err := decode(raw)
	if err != nil || len(tail) != 0 {
		return fail()
	}
	if private, ok := info["private"]; ok && private != int64(0) {
		return Metadata{}, errPrivate
	}
	name, ok := component(info["name"])
	if !ok || unsafeLabel(name) {
		return fail()
	}
	if alias, valid := component(info["name.utf-8"]); valid {
		if unsafeLabel(alias) {
			return fail()
		}
		name = alias
	}
	out.Name = name
	out.Hash = hex.EncodeToString(sum[:])
	if val, multi := info["files"]; multi {
		files, ok := val.([]any)
		if !ok || len(files) == 0 || info["length"] != nil {
			return fail()
		}
		out.FileCount = len(files)
		out.Status = "multi"
		var empty bool
		for _, v := range files {
			file, _ := v.(dict)
			size, ok := file["length"].(int64)
			if !ok || size < 0 || size > math.MaxInt64-out.Size {
				return fail()
			}
			out.Size += size
			path, ok := metadataPath(file["path"])
			if !ok || unsafeLabel(name+"/"+path) {
				return fail()
			}
			if alias, exists := file["path.utf-8"]; exists {
				path, ok = metadataPath(alias)
				if !ok || unsafeLabel(name+"/"+path) {
					return fail()
				}
			}
			if size > 0 {
				if match := subtitleTag.FindStringSubmatch(path); match != nil {
					if lang := subtitleCodes[strings.ToLower(match[1])]; lang != "" && !slices.Contains(out.SubtitleLanguages, lang) {
						out.SubtitleLanguages = append(out.SubtitleLanguages, lang)
					}
				}
			}
			empty = empty || size == 0
			out.Files = append(out.Files, classify.File{Path: path, Size: size})
		}
		// Profile before truncation. Never retain the backing array of a
		// large file tree or let auxiliary files hide a later payload.
		if len(out.Files) > 100 || empty {
			out.Profile = classify.VerifiedFiles(out.Files)
			if len(out.Files) > 100 {
				// Retain only bounded basenames beyond the display preview.
				remaining := 16384
				for _, file := range out.Files[100:] {
					name := filepath.Base(file.Path)
					if len(name) > remaining || len(out.ExtraNames) >= 512 {
						break
					}
					if file.Size > 0 {
						out.ExtraNames = append(out.ExtraNames, name)
						remaining -= len(name)
					}
				}
				out.Files = append([]classify.File(nil), out.Files[:100]...)
			}
		}
	} else {
		out.Size, _ = info["length"].(int64)
		out.Status = "single"
		out.FileCount = 1
		out.Files = []classify.File{{Path: name, Size: out.Size}}
	}
	pl, _ := info["piece length"].(int64)
	pieces, _ := info["pieces"].(string)
	if out.Size <= 0 || pl <= 0 || len(pieces)%20 != 0 || int64(len(pieces)/20) != 1+(out.Size-1)/pl {
		return fail()
	}
	return out, nil
}

func sendExtension(w io.Writer, id byte, header dict) error {
	b := encode(header)
	packet := binary.BigEndian.AppendUint32(nil, uint32(len(b)+2))
	packet = append(packet, 20, id)
	_, err := w.Write(append(packet, b...))
	return err
}

// Fetch only ut_metadata. Extension IDs in the two directions are independent.
func (c *client) metadata(ctx context.Context, peer netip.AddrPort, hash string) (Metadata, error) {
	if !c.allow(peer) || len(hash) != 20 {
		return Metadata{}, errMetadata
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 1250 * time.Millisecond}).DialContext(ctx, "tcp4", peer.String())
	if err != nil {
		return Metadata{}, err
	}
	defer conn.Close()
	if c.stats != nil {
		c.stats.Connected++
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	// Keep the full transfer deadline for peers that negotiate BEP 9.
	// Silent sockets otherwise tie up both peer slots for five seconds.
	if handshake := time.Now().Add(1600 * time.Millisecond); handshake.Before(deadline) {
		conn.SetDeadline(handshake)
	} else {
		conn.SetDeadline(deadline)
	}
	window := 8
	h := make([]byte, 68)
	copy(h, "\x13BitTorrent protocol")
	h[25] = 0x10
	copy(h[28:48], hash)
	copy(h[48:], random(20))
	if _, err = conn.Write(h); err != nil {
		return Metadata{}, err
	}
	r := bufio.NewReader(conn)
	var reply [68]byte
	if _, err = io.ReadFull(r, reply[:]); err != nil {
		return Metadata{}, err
	}
	if !bytes.Equal(reply[:20], h[:20]) || reply[25]&0x10 == 0 ||
		string(reply[28:48]) != hash {
		return Metadata{}, errMetadata
	}
	if err = sendExtension(conn, 0, dict{"m": dict{"ut_metadata": 1}}); err != nil {
		return Metadata{}, err
	}
	var id byte
	var total, next, requested int
	var data []byte
	var got []bool
	// Limit both unrelated protocol messages and in-flight metadata blocks.
	for frames := 0; frames < maxMetadata/blockSize+32; frames++ {
		var size uint32
		if err = binary.Read(r, binary.BigEndian, &size); err != nil {
			return Metadata{}, err
		}
		if size > 64<<10 {
			return Metadata{}, errMetadata
		}
		msg := make([]byte, size)
		if _, err = io.ReadFull(r, msg); err != nil {
			return Metadata{}, err
		}
		if len(msg) < 2 || msg[0] != 20 || msg[1] > 1 {
			continue
		}
		m, block, err := decode(msg[2:])
		if err != nil {
			return Metadata{}, err
		}
		if msg[1] == 0 {
			if data != nil {
				continue
			}
			extensions, _ := m["m"].(dict)
			code, _ := extensions["ut_metadata"].(int64)
			n, _ := m["metadata_size"].(int64)
			if code < 1 || code > 255 || n < 1 || n > maxMetadata || len(block) != 0 {
				return Metadata{}, errMetadata
			}
			if c.stats != nil {
				c.stats.Negotiated++
			}
			conn.SetDeadline(deadline)
			if reqq, ok := m["reqq"].(int64); ok && reqq > 0 && reqq < int64(window) {
				window = int(reqq)
			}
			total, id = int(n), byte(code)
			if c.transfers != nil {
				select {
				case c.transfers <- struct{}{}:
					defer func() { <-c.transfers }()
				case <-ctx.Done():
					return Metadata{}, ctx.Err()
				}
			}
			data = make([]byte, total)
			got = make([]bool, (total+blockSize-1)/blockSize)
		} else {
			i, ok := m["piece"].(int64)
			if !ok || m["msg_type"] != int64(1) || m["total_size"] != int64(total) || i < 0 || i >= int64(requested) || got[i] {
				return Metadata{}, errMetadata
			}
			off := int(i) * blockSize
			if len(block) != min(blockSize, total-off) {
				return Metadata{}, errMetadata
			}
			copy(data[off:], block)
			got[i] = true
			next++
			if next == len(got) {
				return parseInfo(data, hash)
			}
		}
		for requested < len(got) && requested-next < window {
			err = sendExtension(conn, id, dict{"msg_type": 0, "piece": requested})
			if err != nil {
				return Metadata{}, err
			}
			requested++
		}
	}
	return Metadata{}, errMetadata
}

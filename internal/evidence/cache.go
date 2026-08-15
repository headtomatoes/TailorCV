package evidence

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Cache stores Evidence Packs on disk keyed by (format, owner, repo, head SHA).
// Packs are cheap to rebuild, so any read problem is treated as a miss and
// entries are safe to delete at any time.
type Cache struct {
	Dir string
}

// cacheFormat is bumped whenever the extractor changes what it puts in a Pack.
// The head SHA alone is not enough: it says the repository has not moved, not
// that TailorCV would still build the same pack from it. Without this, the noise
// filter added in extract.go would have gone on serving virtualenv-poisoned
// packs from disk — a fix nobody could see, and a stale recording made from one.
const cacheFormat = "v2"

func NewCache(dir string) *Cache {
	return &Cache{Dir: dir}
}

func (c *Cache) Get(owner, repo, sha string) (*Pack, bool) {
	data, err := os.ReadFile(c.path(owner, repo, sha))
	if err != nil {
		return nil, false
	}
	var p Pack
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, false
	}
	return &p, true
}

func (c *Cache) Put(p *Pack) error {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path(p.Owner, p.Repo, p.HeadSHA), data, 0o644)
}

func (c *Cache) path(owner, repo, sha string) string {
	name := fmt.Sprintf("%s-%s-%s-%s.json", cacheFormat, sanitize(owner), sanitize(repo), sanitize(sha))
	return filepath.Join(c.Dir, name)
}

// sanitize keeps cache filenames safe on every OS.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, s)
}

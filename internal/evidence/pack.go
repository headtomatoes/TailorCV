// Package evidence builds Evidence Packs: the curated, size-bounded set of
// facts about one repository that grounds every Project Bullet the LLM may
// write. Bullets can only claim what a Pack supports (see ADR-0001).
package evidence

import (
	"strings"
	"time"
)

// Pack is the sole source of truth about one repo for the rest of the
// pipeline. It is JSON-serializable so it can be cached on disk.
type Pack struct {
	Owner       string    `json:"owner"`
	Repo        string    `json:"repo"`
	Description string    `json:"description,omitempty"`
	Topics      []string  `json:"topics,omitempty"`
	HTMLURL     string    `json:"html_url"`
	HeadSHA     string    `json:"head_sha"`
	CreatedAt   time.Time `json:"created_at"`
	PushedAt    time.Time `json:"pushed_at"`

	// Languages maps language name to bytes of code, per GitHub.
	Languages map[string]int64 `json:"languages,omitempty"`

	// FileTree lists repo paths (noise-filtered, possibly capped). It is the
	// universe that Evidence Citations are validated against.
	FileTree      []string `json:"file_tree"`
	TreeTruncated bool     `json:"tree_truncated,omitempty"`

	// Files holds the contents of the curated evidence files, in curation
	// priority order.
	Files []File `json:"files"`

	BuiltAt time.Time `json:"built_at"`
}

// File is one curated file's content, possibly truncated to fit the budget.
type File struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

// HasFile reports whether path exists in the pack's file tree. This is the
// primitive the citation validator is built on: a bullet citing a path for
// which HasFile is false gets dropped.
func (p *Pack) HasFile(path string) bool {
	for _, f := range p.FileTree {
		if f == path {
			return true
		}
	}
	return false
}

// HasPathPrefix reports whether any file in the tree lives under dir.
// Citation validation accepts a directory citation when the directory really
// contains files — still evidence, just coarser-grained than a single file.
func (p *Pack) HasPathPrefix(dir string) bool {
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		return false
	}
	prefix := dir + "/"
	for _, f := range p.FileTree {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

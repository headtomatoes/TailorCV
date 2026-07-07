package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient("test-token")
	c.BaseURL = srv.URL
	return c
}

func TestRepoSendsAuthAndParses(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/headtomatoes/mangahub-cli" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		w.Write([]byte(`{
			"name": "mangahub-cli",
			"full_name": "headtomatoes/mangahub-cli",
			"description": "distributed manga reader",
			"topics": ["go", "grpc"],
			"default_branch": "main",
			"language": "Go",
			"created_at": "2025-10-01T00:00:00Z",
			"pushed_at": "2025-12-20T00:00:00Z"
		}`))
	})

	info, err := c.Repo(context.Background(), "headtomatoes", "mangahub-cli")
	if err != nil {
		t.Fatalf("Repo: %v", err)
	}
	if info.DefaultBranch != "main" || info.Language != "Go" || len(info.Topics) != 2 {
		t.Errorf("bad parse: %+v", info)
	}
}

func TestUserParsesProfileFields(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/headtomatoes" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Write([]byte(`{
			"login": "headtomatoes",
			"name": "Anh Phung",
			"location": "Hanoi, Vietnam",
			"email": null,
			"blog": "https://example.dev",
			"html_url": "https://github.com/headtomatoes"
		}`))
	})

	info, err := c.User(context.Background(), "headtomatoes")
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	if info.Name != "Anh Phung" || info.Location != "Hanoi, Vietnam" ||
		info.Blog != "https://example.dev" || info.Email != "" {
		t.Errorf("bad parse: %+v", info)
	}
}

func TestNotFoundIsSentinel(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})

	_, err := c.Repo(context.Background(), "nobody", "nothing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestRawFileUsesRawMediaTypeAndEscapesPath(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/contents/.github/workflows/ci.yml" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Accept"); got != "application/vnd.github.raw+json" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.URL.Query().Get("ref"); got != "main" {
			t.Errorf("ref = %q", got)
		}
		w.Write([]byte("name: ci"))
	})

	data, err := c.RawFile(context.Background(), "o", "r", ".github/workflows/ci.yml", "main")
	if err != nil {
		t.Fatalf("RawFile: %v", err)
	}
	if string(data) != "name: ci" {
		t.Errorf("content = %q", data)
	}
}

func TestReadmeUsesReadmeEndpointRaw(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/readme" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Accept"); got != "application/vnd.github.raw+json" {
			t.Errorf("Accept = %q", got)
		}
		w.Write([]byte("# Hello"))
	})

	data, err := c.Readme(context.Background(), "o", "r")
	if err != nil {
		t.Fatalf("Readme: %v", err)
	}
	if string(data) != "# Hello" {
		t.Errorf("content = %q", data)
	}
}

func TestTreeParsesEntriesAndTruncation(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("recursive"); got != "1" {
			t.Errorf("recursive = %q", got)
		}
		w.Write([]byte(`{
			"truncated": true,
			"tree": [
				{"path": "go.mod", "type": "blob", "size": 120},
				{"path": "internal", "type": "tree"}
			]
		}`))
	})

	entries, truncated, err := c.Tree(context.Background(), "o", "r", "main")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if !truncated || len(entries) != 2 || entries[0].Path != "go.mod" {
		t.Errorf("bad parse: truncated=%v entries=%+v", truncated, entries)
	}
}

func TestListUserReposPaginates(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "1":
			w.Write([]byte(page(100)))
		case "2":
			w.Write([]byte(page(3)))
		default:
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
			w.Write([]byte("[]"))
		}
	})

	repos, err := c.ListUserRepos(context.Background(), "headtomatoes")
	if err != nil {
		t.Fatalf("ListUserRepos: %v", err)
	}
	if len(repos) != 103 {
		t.Errorf("want 103 repos across two pages, got %d", len(repos))
	}
}

func page(n int) string {
	out := "["
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += `{"name":"r"}`
	}
	return out + "]"
}

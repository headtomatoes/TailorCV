package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/headtomatoes/tailorcv/internal/demo"
	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

// Temporary: writes a synthetic demo fixture so the redesigned UI can be looked
// at without waiting on a real recording. Set TAILORCV_FIXTURE_OUT to a path
// outside the repo — this is a test fixture, never the demo (docs/adr/0004).
func TestWriteLayoutFixture(t *testing.T) {
	dir := os.Getenv("TAILORCV_FIXTURE_OUT")
	if dir == "" {
		t.Skip("set TAILORCV_FIXTURE_OUT")
	}
	rec, err := demo.NewRecorder(dir)
	if err != nil {
		t.Fatal(err)
	}
	gh := rec.GitHub(layoutGitHub{})
	srv := newTestServer(&server{
		users:    gh,
		ranker:   rank.NewRanker(gh),
		packs:    rec.Packs(layoutPacks{}),
		writer:   llm.NewGenerator(rec.Provider(layoutProvider{})),
		provider: "ollama/qwen2.5:7b-instruct",
		recorder: rec,
	})
	defer srv.Close()

	if _, err := http.Get(srv.URL + "/api/profile/seeker"); err != nil {
		t.Fatal(err)
	}
	status, body := postJSON(t, srv.URL+"/api/generate", map[string]any{
		"user":      "seeker",
		"max_repos": 4,
		"jd": "Backend Engineer (Go). You will build services in Go with gRPC and " +
			"WebSockets, model data in PostgreSQL, cache in Redis, package with Docker " +
			"and run on Kubernetes. We are moving to Kafka. Observability with Grafana. " +
			"Comfortable on Linux, ideally with eBPF and networking internals.",
	})
	if status != http.StatusOK {
		t.Fatalf("status %d: %v", status, body)
	}
	if err := rec.Err(); err != nil {
		t.Fatalf("fixture incomplete: %v", err)
	}
	t.Logf("fixture written to %s", dir)
}

type layoutGitHub struct{}

func (layoutGitHub) User(_ context.Context, user string) (*github.UserInfo, error) {
	return &github.UserInfo{
		Login: user, Name: "Le Trong Anh", Location: "Ho Chi Minh City, Vietnam",
		Blog: "github.com/headtomatoes", HTMLURL: "https://github.com/headtomatoes",
	}, nil
}

func (layoutGitHub) ListUserRepos(context.Context, string) ([]github.RepoInfo, error) {
	return []github.RepoInfo{
		{Name: "mangahub", FullName: "seeker/mangahub", Language: "Go", DefaultBranch: "main",
			Description: "Distributed manga service in Go with gRPC and WebSockets",
			Topics:      []string{"go", "grpc", "docker", "postgresql", "redis"},
			CreatedAt:   date(2025, 10), PushedAt: date(2025, 12)},
		{Name: "ddos-early-warning", FullName: "seeker/ddos-early-warning", Language: "Python",
			DefaultBranch: "master", Description: "eBPF/XDP DDoS detection with Grafana dashboards",
			Topics: []string{"ebpf", "linux"}, CreatedAt: date(2026, 4), PushedAt: date(2026, 5)},
		{Name: "ebay-clone", FullName: "seeker/ebay-clone", Language: "Java", DefaultBranch: "main",
			Description: "Auction platform with WebSocket bidding and JWT auth",
			CreatedAt:   date(2025, 3), PushedAt: date(2025, 6)},
		{Name: "pre-thesis", FullName: "seeker/pre-thesis", Language: "Python", DefaultBranch: "main",
			Description: "Thesis prototype: Kafka streaming experiments",
			Topics:      []string{"kafka"}, CreatedAt: date(2026, 1), PushedAt: date(2026, 2)},
	}, nil
}

func (layoutGitHub) Languages(_ context.Context, _, repo string) (map[string]int64, error) {
	switch repo {
	case "mangahub":
		return map[string]int64{"Go": 637933, "PLpgSQL": 14867, "Dockerfile": 2885}, nil
	case "ddos-early-warning":
		return map[string]int64{"Python": 44526, "Go": 32979, "C": 10839, "Shell": 11147}, nil
	case "pre-thesis":
		return map[string]int64{"Python": 3120}, nil
	default:
		return map[string]int64{"Java": 252264, "JavaScript": 205376, "Dockerfile": 113}, nil
	}
}

func (layoutGitHub) Readme(_ context.Context, _, repo string) ([]byte, error) {
	switch repo {
	case "mangahub":
		return []byte("# mangahub\n\nGo services over gRPC and WebSockets, PostgreSQL and Redis, Docker Compose, Grafana dashboards.\n"), nil
	case "ddos-early-warning":
		return []byte("# DDoS Early Warning\n\neBPF/XDP kernel-bypass packet processing on Linux, XGBoost inference, Grafana and InfluxDB.\n"), nil
	case "pre-thesis":
		return []byte("# pre-thesis\n\nScratch notebooks exploring Kafka streaming. Nothing runs yet.\n"), nil
	default:
		return []byte("# ebay-clone\n\nSpring Boot auctions with WebSocket bidding, JWT authentication, Docker Compose.\n"), nil
	}
}

type layoutPacks struct{}

func (layoutPacks) Build(_ context.Context, owner, repo string) (*evidence.Pack, error) {
	p := &evidence.Pack{
		Owner: owner, Repo: repo, HeadSHA: "abc123",
		HTMLURL: "https://github.com/headtomatoes/" + repo,
		BuiltAt: time.Now().UTC(),
	}
	switch repo {
	case "mangahub":
		p.CreatedAt, p.PushedAt = date(2025, 10), date(2025, 12)
		p.Description = "Distributed manga service in Go"
		p.Languages = map[string]int64{"Go": 637933, "PLpgSQL": 14867, "Dockerfile": 2885}
		p.FileTree = []string{
			"Dockerfile", "Makefile", "README.md", "docker-compose.yml", "go.mod",
			"cmd/api-server/main.go", "cmd/cli/command/chat_room.go",
			"cmd/cli/command/client/grpc_client.go", "cmd/cli/command/client/ws_client.go",
			"internal/db/migrations/001_init.sql", "internal/cache/redis.go",
		}
		p.Files = []evidence.File{
			{Path: "README.md", Content: "gRPC and WebSocket clients, PostgreSQL, Redis, Docker Compose, Grafana."},
			{Path: "go.mod", Content: "module mangahub\n\nrequire google.golang.org/grpc v1.60.0\nrequire github.com/redis/go-redis/v9 v9.5.1"},
			{Path: "docker-compose.yml", Content: "services:\n  db:\n    image: postgres:16\n  cache:\n    image: redis:7\n  grafana:\n    image: grafana/grafana"},
		}
	case "pre-thesis":
		p.CreatedAt, p.PushedAt = date(2026, 1), date(2026, 2)
		p.Description = "Thesis prototype: Kafka streaming experiments"
		p.Languages = map[string]int64{"Python": 3120}
		p.FileTree = []string{"README.md", "notes.md"}
		p.Files = []evidence.File{
			{Path: "README.md", Content: "Scratch notebooks exploring Kafka streaming. Nothing runs yet."},
		}
	case "ddos-early-warning":
		p.CreatedAt, p.PushedAt = date(2026, 4), date(2026, 5)
		p.Description = "eBPF/XDP DDoS detection"
		p.Languages = map[string]int64{"Python": 44526, "Go": 32979, "C": 10839}
		p.FileTree = []string{
			"README.md", "controller/go.mod", "xdp/xdp_prog.c",
			"ml/train.py", "configs/grafana/dashboards/ddos-overview.json",
		}
		p.Files = []evidence.File{
			{Path: "README.md", Content: "eBPF/XDP kernel-bypass packet processing on Linux. XGBoost inference. Grafana and InfluxDB dashboards."},
			{Path: "controller/go.mod", Content: "module controller\n\ngo 1.25"},
		}
	default:
		p.CreatedAt, p.PushedAt = date(2025, 3), date(2025, 6)
		p.Description = "Auction platform"
		p.Languages = map[string]int64{"Java": 252264, "JavaScript": 205376}
		p.FileTree = []string{
			"README.md", "backend/pom.xml", "backend/Dockerfile", "docker-compose.yml",
			"backend/src/main/java/com/gambler99/ebay_clone/config/WebSocketConfig.java",
			"backend/src/main/java/com/gambler99/ebay_clone/config/SecurityConfig.java",
		}
		p.Files = []evidence.File{
			{Path: "README.md", Content: "Spring Boot auctions with WebSocket bidding and JWT authentication. Docker Compose."},
			{Path: "backend/pom.xml", Content: "<artifactId>spring-boot-starter-websocket</artifactId>"},
		}
	}
	return p, nil
}

// layoutProvider answers per repo, and deliberately includes claims the
// validator must drop, so the rail has something real to show.
type layoutProvider struct{}

func (layoutProvider) Name() string { return "ollama/qwen2.5:7b-instruct" }

func (layoutProvider) Complete(_ context.Context, req llm.Request) (string, error) {
	if strings.Contains(string(req.Schema), `"summary"`) {
		return `{"summary": "Backend engineer building services in Go over gRPC and WebSockets, with PostgreSQL and Redis behind Docker Compose. Comfortable close to Linux, from eBPF packet processing to Grafana dashboards. Senior engineer with 5+ years of experience leading teams in production."}`, nil
	}
	switch {
	case strings.Contains(req.User, "REPOSITORY: mangahub"):
		return `{"bullets": [
			{"text": "Built a distributed manga service in Go, exposing both gRPC and WebSocket clients from a shared command layer.", "citations": ["cmd/cli/command/client/grpc_client.go", "cmd/cli/command/client/ws_client.go"]},
			{"text": "Modelled the catalogue in PostgreSQL with versioned migrations, and cached hot reads in Redis.", "citations": ["internal/db/migrations/001_init.sql", "internal/cache/redis.go"]},
			{"text": "Packaged the stack with Docker Compose, running the API, PostgreSQL, Redis and Grafana as one local environment.", "citations": ["docker-compose.yml", "Dockerfile"]},
			{"text": "Deployed the service to Kubernetes with autoscaling across three regions.", "citations": ["docker-compose.yml"]}
		]}`, nil
	// Every bullet cites a path that is not in this repo's FILE TREE, so the
	// validator refuses the lot and the repo never becomes a Featured Repo.
	case strings.Contains(req.User, "REPOSITORY: pre-thesis"):
		return `{"bullets": [
			{"text": "Built a Kafka streaming pipeline processing millions of events per day.", "citations": ["src/pipeline.py"]},
			{"text": "Designed the consumer group topology and partitioning strategy.", "citations": ["src/consumer.py", "docs/design.md"]}
		]}`, nil
	case strings.Contains(req.User, "REPOSITORY: ddos-early-warning"):
		return `{"bullets": [
			{"text": "Wrote an eBPF/XDP program that classifies packets in the kernel before they reach userspace.", "citations": ["xdp/xdp_prog.c"]},
			{"text": "Trained an XGBoost classifier in Python and wired its inference into a Go controller.", "citations": ["ml/train.py", "controller/go.mod"]},
			{"text": "Instrumented detection latency on Grafana dashboards provisioned from source control.", "citations": ["configs/grafana/dashboards/ddos-overview.json"]},
			{"text": "Streamed detection events through Kafka to downstream consumers.", "citations": ["README.md"]}
		]}`, nil
	default:
		return `{"bullets": [
			{"text": "Implemented real-time auction bidding over WebSockets in a Spring Boot backend.", "citations": ["backend/src/main/java/com/gambler99/ebay_clone/config/WebSocketConfig.java"]},
			{"text": "Secured the API with JWT authentication and role-based access control.", "citations": ["backend/src/main/java/com/gambler99/ebay_clone/config/SecurityConfig.java"]},
			{"text": "Containerised the backend and its dependencies for one-command local startup.", "citations": ["backend/Dockerfile", "docker-compose.yml"]}
		]}`, nil
	}
}

func date(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

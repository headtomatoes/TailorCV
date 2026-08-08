package rank

import (
	"regexp"
	"strings"
	"sync"
)

// Entry is one recognizable skill or technology. The same entry is used to
// read the JD (via Aliases/Exact) and to find evidence in a repo (via
// Aliases/Exact against topics, name, description, README — and Languages
// against GitHub's linguist stats). Related links power Gap Report
// adjacency: a missing term's Related entries count as its closest evidence.
type Entry struct {
	Term      string   // canonical name, lowercase
	Display   string   // CV-ready capitalization; empty means title-case the Term
	Aliases   []string // case-insensitive, word-bounded matches
	Exact     []string // case-sensitive matches for short/ambiguous forms ("Go", "IDS", "ML")
	Languages []string // GitHub linguist language names evidencing this term
	Related   []string // canonical terms accepted as adjacent evidence

	// Generic marks architectural styles and practices (REST, OOP, agile)
	// rather than named technologies. A repo can genuinely embody these
	// without their name appearing anywhere in its files, so the bullet
	// claim-consistency check skips them; ranking and Gap Reports still use
	// them normally.
	Generic bool
}

var lexicon = []Entry{
	// Languages
	{Term: "go", Aliases: []string{"golang"}, Exact: []string{"Go"}, Languages: []string{"Go"}},
	{Term: "java", Aliases: []string{"java"}, Languages: []string{"Java"}},
	{Term: "javascript", Display: "JavaScript", Aliases: []string{"javascript", "js"}, Languages: []string{"JavaScript"}},
	{Term: "typescript", Display: "TypeScript", Aliases: []string{"typescript"}, Exact: []string{"TS"}, Languages: []string{"TypeScript"}, Related: []string{"javascript"}},
	{Term: "python", Aliases: []string{"python"}, Languages: []string{"Python", "Jupyter Notebook"}},
	{Term: "c++", Aliases: []string{"c++", "cpp"}, Languages: []string{"C++"}},
	{Term: "c#", Aliases: []string{"c#", "csharp", ".net"}, Languages: []string{"C#"}},
	{Term: "rust", Aliases: []string{"rust"}, Languages: []string{"Rust"}},
	{Term: "kotlin", Aliases: []string{"kotlin"}, Languages: []string{"Kotlin"}, Related: []string{"java"}},
	{Term: "php", Display: "PHP", Aliases: []string{"php"}, Languages: []string{"PHP"}},
	{Term: "sql", Display: "SQL", Aliases: []string{"sql"}, Languages: []string{"PLpgSQL", "TSQL", "SQL"}},
	{Term: "shell scripting", Aliases: []string{"shell scripting", "bash"}, Languages: []string{"Shell", "PowerShell"}, Related: []string{"linux"}},
	{Term: "assembly", Aliases: []string{"assembly language"}, Languages: []string{"Assembly"}},

	// Frameworks & APIs
	{Term: "react", Aliases: []string{"react", "react.js", "reactjs"}, Related: []string{"javascript"}},
	{Term: "next.js", Aliases: []string{"next.js", "nextjs"}, Related: []string{"react"}},
	{Term: "vue", Aliases: []string{"vue", "vue.js"}, Related: []string{"javascript"}},
	{Term: "angular", Aliases: []string{"angular"}, Related: []string{"typescript"}},
	{Term: "node.js", Aliases: []string{"node.js", "nodejs"}, Related: []string{"javascript"}},
	{Term: "express", Aliases: []string{"express.js", "expressjs"}, Related: []string{"node.js"}},
	{Term: "spring", Display: "Spring Boot", Aliases: []string{"spring boot", "springboot", "spring framework"}, Related: []string{"java"}},
	{Term: "gin", Aliases: []string{"gin"}, Related: []string{"go"}},
	{Term: "django", Aliases: []string{"django"}, Related: []string{"python"}},
	{Term: "flask", Aliases: []string{"flask"}, Related: []string{"python"}},
	{Term: "fastapi", Display: "FastAPI", Aliases: []string{"fastapi"}, Related: []string{"python"}},
	{Term: "grpc", Display: "gRPC", Aliases: []string{"grpc", "protobuf", "protocol buffers"}, Related: []string{"microservices"}},
	{Term: "graphql", Display: "GraphQL", Aliases: []string{"graphql"}, Related: []string{"rest"}},
	{Term: "rest", Display: "REST APIs", Aliases: []string{"restful", "rest api", "rest apis"}, Exact: []string{"REST"}, Generic: true},
	{Term: "websocket", Display: "WebSockets", Aliases: []string{"websocket", "websockets", "socket.io"}},
	{Term: "microservices", Aliases: []string{"microservice", "microservices", "micro-services"}, Related: []string{"docker", "grpc"}},
	{Term: "tailwind", Display: "Tailwind CSS", Aliases: []string{"tailwind", "tailwindcss"}, Related: []string{"react"}},

	// Data stores & messaging
	{Term: "mysql", Display: "MySQL", Aliases: []string{"mysql", "mariadb"}, Related: []string{"sql", "postgresql"}},
	{Term: "postgresql", Display: "PostgreSQL", Aliases: []string{"postgresql", "postgres"}, Related: []string{"sql", "mysql"}},
	{Term: "mongodb", Display: "MongoDB", Aliases: []string{"mongodb", "mongo"}},
	{Term: "redis", Aliases: []string{"redis"}},
	{Term: "sqlite", Display: "SQLite", Aliases: []string{"sqlite"}, Related: []string{"sql"}},
	{Term: "kafka", Aliases: []string{"kafka"}, Related: []string{"rabbitmq"}},
	{Term: "rabbitmq", Display: "RabbitMQ", Aliases: []string{"rabbitmq"}, Related: []string{"kafka"}},
	{Term: "elasticsearch", Aliases: []string{"elasticsearch", "opensearch"}},

	// Infrastructure & tooling
	{Term: "docker", Aliases: []string{"docker", "dockerfile", "containerization", "containerized", "containers"}, Languages: []string{"Dockerfile"}},
	{Term: "kubernetes", Aliases: []string{"kubernetes", "k8s"}, Related: []string{"docker"}},
	{Term: "aws", Display: "AWS", Aliases: []string{"amazon web services", "ec2", "s3"}, Exact: []string{"AWS"}, Related: []string{"docker", "linux"}},
	{Term: "gcp", Display: "GCP", Aliases: []string{"google cloud"}, Exact: []string{"GCP"}, Related: []string{"docker"}},
	{Term: "azure", Aliases: []string{"azure"}, Related: []string{"docker"}},
	{Term: "terraform", Aliases: []string{"terraform"}, Related: []string{"ci/cd"}},
	{Term: "ci/cd", Display: "CI/CD", Aliases: []string{"ci/cd", "cicd", "continuous integration", "continuous delivery", "continuous deployment", "github actions", "jenkins", "gitlab ci"}, Related: []string{"docker", "git"}},
	{Term: "linux", Aliases: []string{"linux", "ubuntu", "unix"}},
	{Term: "git", Aliases: []string{"git", "version control"}},
	{Term: "nginx", Aliases: []string{"nginx"}},
	// Not Generic: observability leaves artifacts — dashboards, exporters,
	// datasource configs — so a claim about it is evidence-checkable.
	{Term: "observability", Aliases: []string{"observability", "monitoring", "prometheus", "grafana", "influxdb", "opentelemetry"}},

	// Practices & domains
	{Term: "authentication", Display: "Authentication (JWT/OAuth)", Aliases: []string{"authentication", "authorization", "jwt", "oauth", "oauth2", "rbac", "access control"}},
	{Term: "security", Aliases: []string{"security", "cybersecurity", "penetration testing", "secure coding"}},
	{Term: "intrusion detection", Aliases: []string{"intrusion detection", "snort"}, Exact: []string{"IDS"}, Related: []string{"security", "networking"}},
	{Term: "ddos", Display: "DDoS analysis", Aliases: []string{"ddos", "denial of service"}, Related: []string{"security", "networking"}},
	{Term: "networking", Display: "Networking (TCP/IP)", Aliases: []string{"tcp/ip", "tcp", "udp", "network programming", "networking"}},
	// "bpf" is an alias because kernel-side code names itself that way
	// (bpf/xdp_prog.c, vmlinux.h) even where the prose says eBPF.
	{Term: "ebpf", Display: "eBPF", Aliases: []string{"ebpf", "xdp", "bpf"}, Related: []string{"networking", "linux", "security"}},
	{Term: "machine learning", Aliases: []string{"machine learning", "deep learning", "neural network", "neural networks"}, Exact: []string{"ML"}, Related: []string{"python"}},
	{Term: "pytorch", Display: "PyTorch", Aliases: []string{"pytorch"}, Related: []string{"python", "machine learning"}},
	{Term: "tensorflow", Display: "TensorFlow", Aliases: []string{"tensorflow", "keras"}, Related: []string{"python", "machine learning"}},
	{Term: "pandas", Display: "Pandas/NumPy", Aliases: []string{"pandas", "numpy"}, Related: []string{"python"}},
	{Term: "agile", Aliases: []string{"agile", "scrum", "kanban"}, Generic: true},
	{Term: "testing", Aliases: []string{"unit testing", "integration testing", "test-driven", "tdd"}, Generic: true},
	{Term: "oop", Display: "OOP", Aliases: []string{"oop", "object-oriented"}, Generic: true},
	{Term: "distributed systems", Aliases: []string{"distributed systems", "distributed system"}, Related: []string{"microservices"}},
}

// Hit is one JD keyword: a lexicon term found in the Job Description text.
// Display travels with Term so the lexicon stays the single source of a
// technology's name — nothing downstream has to keep its own capitalization
// table in step with this one.
type Hit struct {
	Term    string `json:"term"`
	Display string `json:"display"`
	Count   int    `json:"count"`
}

// DisplayName renders a canonical term the way it should appear to a reader
// ("grpc" → "gRPC"). Terms with no explicit Display are title-cased, which is
// right for the majority ("docker" → "Docker").
func DisplayName(term string) string {
	if e := entryFor(term); e != nil && e.Display != "" {
		return e.Display
	}
	if term == "" {
		return ""
	}
	return strings.ToUpper(term[:1]) + term[1:]
}

// ExtractKeywords returns the lexicon terms present in the JD, in lexicon
// order. An empty result means the JD contained no recognizable tech terms;
// ranking then degrades to zero scores rather than failing.
func ExtractKeywords(text string) []Hit {
	var hits []Hit
	for _, m := range compiled() {
		n := 0
		for _, re := range m.res {
			n += len(re.FindAllStringIndex(text, -1))
		}
		if n > 0 {
			hits = append(hits, Hit{Term: m.term, Display: DisplayName(m.term), Count: n})
		}
	}
	return hits
}

// TermMatchesText reports whether the canonical term's aliases occur in the
// text. Exposed for cross-package truth checks: the llm validator uses it to
// verify that tech terms claimed in a bullet are evidenced by the pack.
func TermMatchesText(term, text string) bool {
	return termMatches(term, text)
}

// RequiresEvidence reports whether a term claimed in a bullet must be
// literally evidenced in the Evidence Pack. Named technologies do; Generic
// architectural styles and practices don't.
func RequiresEvidence(term string) bool {
	e := entryFor(term)
	return e != nil && !e.Generic
}

// termMatches reports whether term's aliases occur in free text (used for
// repo topics, name/description, and README evidence).
func termMatches(term, text string) bool {
	m := matcherFor(term)
	if m == nil {
		return false
	}
	for _, re := range m.res {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

func entryFor(term string) *Entry {
	compiled()
	return byTerm[term]
}

type termMatcher struct {
	term string
	res  []*regexp.Regexp
}

var (
	compileOnce sync.Once
	matchers    []termMatcher
	matcherIdx  map[string]*termMatcher
	byTerm      map[string]*Entry
)

func compiled() []termMatcher {
	compileOnce.Do(func() {
		byTerm = make(map[string]*Entry, len(lexicon))
		matcherIdx = make(map[string]*termMatcher, len(lexicon))
		for i := range lexicon {
			e := &lexicon[i]
			byTerm[e.Term] = e
			m := termMatcher{term: e.Term}
			for _, a := range e.Aliases {
				m.res = append(m.res, regexp.MustCompile("(?i)"+pattern(a)))
			}
			for _, a := range e.Exact {
				m.res = append(m.res, regexp.MustCompile(pattern(a)))
			}
			matchers = append(matchers, m)
			matcherIdx[e.Term] = &matchers[len(matchers)-1]
		}
	})
	return matchers
}

func matcherFor(term string) *termMatcher {
	compiled()
	return matcherIdx[term]
}

// pattern builds a word-bounded regex for an alias. Word boundaries are only
// applied where the alias starts/ends with a word character, so "c++" and
// ".net" still anchor correctly. Spaces match across hyphens too, so the
// alias "spring boot" also hits the topic "spring-boot".
func pattern(alias string) string {
	esc := regexp.QuoteMeta(alias)
	esc = strings.ReplaceAll(esc, " ", `[\s\-]+`)
	if isWordChar(alias[0]) {
		esc = `\b` + esc
	}
	if isWordChar(alias[len(alias)-1]) {
		esc += `\b`
	}
	return esc
}

func isWordChar(b byte) bool {
	return b == '_' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

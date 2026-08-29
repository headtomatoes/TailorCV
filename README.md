# TailorCV

![TailorCV Demo](docs/demo.webp)

An evidence-based CV generator. Provide your GitHub username and a job description (JD) and TailorCV will generate a targeted "Projects" section for your CV. 

Unlike standard LLM wrappers, TailorCV strictly enforces honesty: **every generated claim must be backed by citations to actual files in your public repositories**. Unsupported claims are aggressively dropped by a built-in citation validator.

## Quick Start (Demo)

Run a pre-recorded demo without installing any models or providing GitHub tokens:

```sh
go run ./cmd/server -demo
# Opens http://localhost:8080/
```

## Running Locally

To run the pipeline on your own repositories, you need a local Ollama instance or an API key for Claude/Gemini.

### 1. Requirements

- [Ollama](https://ollama.ai/) installed locally
- `qwen2.5:7b-instruct` model pulled (`ollama pull qwen2.5:7b-instruct`)

### 2. Configuration (Optional)
Create a `.env` file in the root to configure API limits or alternative LLMs:

```env
# Highly recommended: raises GitHub API limit from 60 to 5000 req/h
GITHUB_TOKEN=ghp_your_token

# Provider config (ollama is default)
TAILORCV_PROVIDER=ollama
OLLAMA_HOST=http://127.0.0.1:11434

# Alternative Providers:
# TAILORCV_PROVIDER=gemini
# GEMINI_API_KEY=your_key
```

### 3. Start the Server

```sh
go run ./cmd/server
```

Open `http://localhost:8080/`, enter your username and JD, select your repositories, and hit **Generate**.

> **Note**: Local generation may take several minutes per repository depending on your GPU.

## Features

- **Evidenced Projects**: Generates bullet points for your chosen repositories with inline file citations.
- **Skill Matching**: Automatically extracts and maps skills from the JD to your repositories.
- **Gap Report**: Highlights JD requirements that are entirely missing from your repositories.
- **Validation Log**: See exactly which bullets the model hallucinated and why the validator dropped them.

## Architecture

- **`internal/evidence`**: Extracts code structure, READMEs, and metadata from GitHub.
- **`internal/rank`**: Deterministically scores repositories against JD keywords using a strict lexicon.
- **`internal/llm`**: Generates and strictly validates claims and citations against the evidence pack.
- **`web/`**: Zero-dependency vanilla JS frontend.

## Testing

```sh
go test ./...
```

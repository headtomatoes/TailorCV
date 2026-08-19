package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	// 1. Ollama Check
	if !isOllamaRunning() {
		log.Println("Ollama is not running. Attempting to start 'ollama serve'...")
		cmd := exec.Command("ollama", "serve")
		err := cmd.Start()
		if err != nil {
			log.Fatalf("Failed to start Ollama: %v\nPlease start Ollama manually.", err)
		}
		// Wait a bit for it to spin up
		time.Sleep(5 * time.Second)
		if !isOllamaRunning() {
			log.Fatalf("Ollama did not start successfully. Please start it manually.")
		}
	} else {
		log.Println("Ollama is already running.")
	}

	// 2. Clear Cache
	cacheDir := filepath.Join(".tailorcv", "cache")
	log.Printf("Clearing cache directory: %s", cacheDir)
	if err := os.RemoveAll(cacheDir); err != nil {
		log.Fatalf("Failed to remove cache: %v", err)
	}

	// 3. Build Server to easily manage process
	log.Println("Building server...")
	buildCmd := exec.Command("go", "build", "-o", "server.exe", "./cmd/server")
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		log.Fatalf("Failed to build server: %v", err)
	}
	defer os.Remove("server.exe")

	// 4. Start Server
	log.Println("Starting server in record mode...")
	serverCmd := exec.Command("./server.exe", "-record", filepath.Join("testdata", "demo"))

	var serverOut bytes.Buffer
	mw := io.MultiWriter(os.Stdout, &serverOut)
	serverCmd.Stdout = mw
	serverCmd.Stderr = mw

	if err := serverCmd.Start(); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}

	defer func() {
		log.Println("Stopping server...")
		serverCmd.Process.Kill()
	}()

	// Wait for server to be ready
	waitForServer()

	// 5. Trigger Generation
	jdBytes, err := os.ReadFile(filepath.Join("testdata", "demo-jd.txt"))
	if err != nil {
		log.Fatalf("Failed to read demo-jd.txt: %v", err)
	}

	payload := map[string]any{
		"user": "headtomatoes",
		"jd":   string(jdBytes),
		// Must match meta.json's "repos" in the committed fixture. The selection is
		// part of the question a recording answers, so a different list here
		// quietly replaces the recording rather than reproducing it.
		"repos": []string{"mangahub", "ddos-early-warning", "Ebay-clone", "CA"},
	}

	payloadBytes, _ := json.Marshal(payload)
	log.Println("Triggering generation. This will take 20-40 minutes...")

	req, err := http.NewRequest("POST", "http://localhost:8080/api/generate", bytes.NewReader(payloadBytes))
	if err != nil {
		log.Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// No timeout since generation takes a long time
	client := &http.Client{Timeout: 0}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("Generation request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		log.Fatalf("Generation failed with status %d: %s", resp.StatusCode, string(body))
	}

	log.Printf("Generation completed in %v", time.Since(start))

	// 6. Verify and Cleanup
	if strings.Contains(serverOut.String(), "WARNING: this run was not fully recorded.") {
		log.Fatalf("Recording failed: found 'WARNING: this run was not fully recorded.' in server logs.")
	}

	log.Println("Recording finished successfully!")
}

func isOllamaRunning() bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://localhost:11434/api/tags")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func waitForServer() {
	client := &http.Client{Timeout: 1 * time.Second}
	for i := 0; i < 30; i++ {
		resp, err := client.Get("http://localhost:8080/")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
				return
			}
		}
		time.Sleep(1 * time.Second)
	}
	log.Fatalf("Server did not become ready in time")
}

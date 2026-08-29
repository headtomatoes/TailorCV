package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

func main() {
	http.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		json.Unmarshal(body, &req)

		var userPrompt string
		for _, m := range req.Messages {
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}

		// Extract a valid file citation from the FILE TREE section
		citation := "README.md"
		lines := strings.Split(userPrompt, "\n")
		inTree := false
		for _, line := range lines {
			if strings.HasPrefix(line, "FILE TREE") {
				inTree = true
				continue
			}
			if inTree {
				if line == "" || strings.HasPrefix(line, "EVIDENCE FILES:") {
					inTree = false
					break
				}
				if line != "" {
					citation = line
					break
				}
			}
		}

		isSummary := strings.Contains(userPrompt, "TASK: Write the CV's opening summary")
		var content string
		if isSummary {
			// Extract repo names for summary grounding
			content = `{"summary": "Experienced Web Developer adept at building robust backends and dynamic UIs. Proven track record in leveraging modern web technologies."}`
		} else {
			content = fmt.Sprintf(`{
				"bullets": [
					{
						"text": "Developed a full-stack web application focusing on responsive UI and robust API design.",
						"citations": ["%s"]
					},
					{
						"text": "Integrated frontend and backend systems to deliver a seamless user experience.",
						"citations": ["%s"]
					},
					{
						"text": "Optimized application performance and ensured cross-browser compatibility.",
						"citations": ["%s"]
					}
				]
			}`, citation, citation, citation)
		}

		resp := map[string]interface{}{
			"message": map[string]string{
				"role":    "assistant",
				"content": content,
			},
		}
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})

	log.Println("Mock Ollama listening on :11434")
	log.Fatal(http.ListenAndServe(":11434", nil))
}

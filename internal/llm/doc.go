// Package llm will define the Provider interface behind which all model
// access lives (Ollama by default, Claude API via configuration — see
// docs/adr/0002), plus the citation validator that drops any Project Bullet
// whose cited files are not in the Evidence Pack (docs/adr/0001).
//
// Not yet implemented; the pipeline is being built back-to-front starting
// with Evidence Pack extraction.
package llm

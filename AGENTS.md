# Local model routing

For each task, decide whether a small, self-contained subtask can be handled by local Qwen3. Use `scripts/Invoke-LocalQwen.ps1` for suitable code snippets, documentation drafts, explanations, and test boilerplate. Supply a concise prompt and only the necessary non-sensitive context. The helper returns suggestions and never edits files or runs generated code.

Keep architecture, security-sensitive work, complex debugging, multi-file changes, and ambiguous requirements with Codex. Avoid routing trivial work when preparing a local request would cost more effort than doing it directly.

Example: `& .\scripts\Invoke-LocalQwen.ps1 -Prompt 'Draft unit tests for this function' -Context $snippet`

Review every suggestion before applying it, verify it against the repository, and run relevant tests. Treat model output as untrusted. If Ollama is unavailable, times out, or produces incomplete output, continue with Codex. Never include credentials or private keys in prompts. Local inference uses laptop resources and may be slower for long contexts.

# ContextOS (`.cos`)

> **Local memory and context manager for AI coding — built in Go.**

`ContextOS` (`.cos`) is an open-source, terminal-first tool that sits between developers, their code, and LLMs (Gemini, Claude, OpenAI).

Just as `.git` tracks your **source code**, `.cos` tracks your **code context and team decisions** locally. It sends only the code needed for a task, cuts AI token usage, reduces wrong guesses, and remembers *why* changes were made.

---

## Install

- **Go devs (requires CGO / `gcc`):** `go install github.com/pratapP3453S/contextos/cmd/cos@latest`
- **Everyone else:** Download the ready-made binary for Windows, macOS, or Linux from [GitHub Releases](https://github.com/pratapP3453S/contextos/releases).

---

## Quick Navigation

- **[ContextOS Go Guide (Start Here)](docs/CONTEXTOS_GO_GUIDE.md)** — Short, easy-to-read guide with diagrams for the **Go** version.
- **[Database Schema Design (SQLite)](docs/DB_SCHEMA.md)** — Complete `.cos/index.db` tables for code, graph, memory, and AI conversations.
- **[Step-by-Step Execution Plans (Phases 1–7.2)](docs/execution-plans/README.md)** — Agent-ready build guide for Go, 12 Tree-sitter languages, Charm v2 CLI, MCP server, multi-key Orchestrator, horizontal chats, `cos graph`, 3-pane merge lanes, and `Ctrl+O` engine drawer.
- **Original Rust Reference Docs (Detailed):**
  - [Requirements & Architecture Spec (Rust)](docs/REQUIREMENTS_AND_ARCHITECTURE.md)
  - [Visual System Architecture & Flow Diagrams (Rust)](docs/ARCHITECTURE_AND_SYSTEM_FLOWS.md)
  - [DSA Blueprint](docs/REQUIREMENTS_AND_ARCHITECTURE.md#4-data-structures--algorithms-dsa-blueprint)
  - [Rust Tech Stack](docs/REQUIREMENTS_AND_ARCHITECTURE.md#5-technology-stack-rust-native)
  - [Implementation Phases](docs/REQUIREMENTS_AND_ARCHITECTURE.md#7-implementation-phases)

package ui

import (
	"os"
	"path/filepath"
	"strings"
)

// IntentKind is the deterministic local route for one shell input.
type IntentKind int

const (
	IntentSlash IntentKind = iota // starts with '/'
	IntentGreeting                // hi, hello, hey, help, what can you do
	IntentStatus                  // status, overview, branch, frameworks, repo info
	IntentFind                    // where is X, find X, search X, show symbols in X
	IntentBlast                   // what breaks if X, who calls X, impact of X, blast X
	IntentWhy                     // why X, history of X, who changed X, recent commits
	IntentGitAction               // commit, push, sync, doctor, mcp, setup
	IntentAsk                     // everything else (AI if key set, else local brief)
)

// IntentNames maps each kind to a stable lowercase label (for tests and debug).
func (k IntentKind) String() string {
	switch k {
	case IntentSlash:
		return "slash"
	case IntentGreeting:
		return "greeting"
	case IntentStatus:
		return "status"
	case IntentFind:
		return "find"
	case IntentBlast:
		return "blast"
	case IntentWhy:
		return "why"
	case IntentGitAction:
		return "git_action"
	default:
		return "ask"
	}
}

var gitActionWords = map[string]bool{
	"commit": true, "push": true, "sync": true, "doctor": true, "mcp": true, "setup": true,
}

// ClassifyInput routes a natural input to a deterministic intent. It uses no
// LLM calls and no network. It is case-insensitive and predictable.
func ClassifyInput(raw string) (IntentKind, string) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return IntentAsk, ""
	}
	lower := strings.ToLower(t)
	fields := strings.Fields(lower)

	// Slash commands.
	if strings.HasPrefix(t, "/") {
		return IntentSlash, strings.TrimSpace(strings.TrimPrefix(t, "/"))
	}

	// Greetings / conversational / help.
	if lower == "help" || lower == "commands" || lower == "getting started" || lower == "start" ||
		lower == "what can you do" || lower == "what can you do?" ||
		lower == "who are you" || lower == "who are you?" ||
		lower == "how are you" || lower == "how are you?" || lower == "how r u" ||
		lower == "whats up" || lower == "what's up" || lower == "what's up?" ||
		lower == "thanks" || lower == "thank you" || lower == "thx" || lower == "ty" ||
		lower == "ok" || lower == "okay" || lower == "cool" || lower == "nice" || lower == "great" ||
		lower == "good morning" || lower == "good afternoon" || lower == "good evening" ||
		lower == "namaste" || lower == "hola" || lower == "yo" || lower == "sup" ||
		lower == "bye" || lower == "goodbye" ||
		isGreetingWord(lower) {
		return IntentGreeting, t
	}
	if len(fields) <= 2 && isGreetingWord(fields[0]) {
		return IntentGreeting, t
	}

	// Git / tool actions (whole input starts with the action word).
	if len(fields) > 0 && gitActionWords[fields[0]] {
		rest := strings.TrimSpace(t[len(fields[0]):])
		return IntentGitAction, strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "?"))
	}

	// Status / overview.
	if lower == "status" || lower == "overview" || lower == "repo info" || lower == "repo" ||
		lower == "branch" || lower == "what branch" || lower == "what branch am i on" ||
		lower == "where am i" || lower == "project info" || lower == "project status" ||
		strings.HasPrefix(lower, "status ") || strings.HasPrefix(lower, "show status") ||
		strings.HasPrefix(lower, "project overview") {
		return IntentStatus, strings.TrimSpace(strings.TrimSuffix(t, "?"))
	}

	// Blast radius (check before "why"/"find"; phrase prefixes are specific).
	if rest, ok := stripAnyPrefix(t, lower, []string{
		"what breaks if i touch ",
		"what breaks if i change ",
		"what breaks if i edit ",
		"what breaks if we touch ",
		"what breaks if you touch ",
		"what breaks if ",
		"what will break if ",
		"what breaks ",
		"who calls ",
		"who uses ",
		"who imports ",
		"impact of ",
		"blast radius for ",
		"blast radius of ",
		"blast radius ",
		"blast ",
	}); ok {
		return IntentBlast, cleanTarget(rest)
	}

	// Find / search.
	if rest, ok := stripAnyPrefix(t, lower, []string{
		"where is ",
		"where are ",
		"where's ",
		"show symbols in ",
		"symbols in ",
		"find ",
		"search ",
		"locate ",
		"look for ",
	}); ok {
		return IntentFind, cleanTarget(rest)
	}

	// Why / history.
	if rest, ok := stripAnyPrefix(t, lower, []string{
		"why ",
		"why's ",
		"history of ",
		"who changed ",
		"what changed ",
		"commits for ",
		"commit history ",
	}); ok {
		return IntentWhy, cleanTarget(rest)
	}
	if lower == "recent commits" || lower == "history" || lower == "commit history" {
		return IntentWhy, ""
	}

	return IntentAsk, t
}

// isGreetingWord matches friendly variations like hi, hii, hiii, hey, heyy, hello, helloo.
func isGreetingWord(w string) bool {
	s := strings.Trim(strings.ToLower(strings.TrimSpace(w)), "!.?,")
	if s == "" {
		return false
	}
	if s == "hi" || s == "hey" || s == "hello" || s == "helo" || s == "hlo" {
		return true
	}
	// Match elongated greetings: hii, hiii, heyy, heyyy, helloo, etc.
	if strings.HasPrefix(s, "hi") && strings.Trim(s[2:], "i") == "" {
		return true
	}
	if strings.HasPrefix(s, "hey") && strings.Trim(s[3:], "y") == "" {
		return true
	}
	if strings.HasPrefix(s, "hello") && strings.Trim(s[5:], "o") == "" {
		return true
	}
	return false
}

// stripAnyPrefix returns the remainder when lower starts with one of the
// prefixes, sliced from the original text to keep its casing.
func stripAnyPrefix(t, lower string, prefixes []string) (string, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			if len(t) < len(p) {
				return "", true
			}
			return strings.TrimSpace(t[len(p):]), true
		}
	}
	return "", false
}

// cleanTarget trims a natural-language target: trailing '?' and surrounding quotes.
func cleanTarget(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "?")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'`")
	return strings.TrimSpace(s)
}

// FindCosRoot walks upward from startDir looking for a .cos directory.
// It returns the project root (the folder containing .cos) and true when found.
func FindCosRoot(startDir string) (string, bool) {
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	cur := abs
	for {
		if info, err := os.Stat(filepath.Join(cur, ".cos")); err == nil && info.IsDir() {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", false
}

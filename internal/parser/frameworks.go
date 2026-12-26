package parser

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DetectFrameworks inspects project manifests at repoRoot and returns sorted, unique framework names.
func DetectFrameworks(repoRoot string) []string {
	found := map[string]bool{}
	add := func(name string) { found[name] = true }

	checkFile := func(name string, rules [][2]string) {
		b, err := os.ReadFile(filepath.Join(repoRoot, name))
		if err != nil {
			return
		}
		content := strings.ToLower(string(b))
		for _, r := range rules {
			if strings.Contains(content, strings.ToLower(r[0])) {
				add(r[1])
			}
		}
	}

	checkFile("go.mod", [][2]string{
		{"gin-gonic/gin", "gin"},
		{"gofiber/fiber", "fiber"},
		{"labstack/echo", "echo"},
		{"go-chi/chi", "chi"},
	})
	checkFile("package.json", [][2]string{
		{`"next"`, "nextjs"},
		{`"@nestjs/core"`, "nestjs"},
		{`"@angular/core"`, "angular"},
		{`"react"`, "react"},
		{`"vue"`, "vue"},
		{`"express"`, "express"},
		{`"fastify"`, "fastify"},
		{`"vite"`, "vite"},
	})
	checkFile("pyproject.toml", pyRules)
	checkFile("requirements.txt", pyRules)
	checkFile("pom.xml", jvmRules)
	checkFile("Cargo.toml", [][2]string{
		{"axum", "axum"},
		{"actix-web", "actix-web"},
		{"tokio", "tokio"},
	})
	checkFile("composer.json", [][2]string{
		{"laravel/framework", "laravel"},
		{"symfony/", "symfony"},
	})
	checkFile("Gemfile", [][2]string{
		{"rails", "rails"},
	})

	// build.gradle / build.gradle.kts
	entries, _ := os.ReadDir(repoRoot)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, "build.gradle") {
			checkFile(n, jvmRules)
		}
		if strings.HasSuffix(strings.ToLower(n), ".csproj") {
			checkFile(n, [][2]string{
				{"Microsoft.AspNetCore", "aspnet-core"},
			})
		}
	}

	if len(found) == 0 {
		return nil
	}
	out := make([]string, 0, len(found))
	for k := range found {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var pyRules = [][2]string{
	{"django", "django"},
	{"fastapi", "fastapi"},
	{"flask", "flask"},
	{"torch", "pytorch"},
}

var jvmRules = [][2]string{
	{"spring-boot", "spring-boot"},
	{"quarkus", "quarkus"},
	{"micronaut", "micronaut"},
}

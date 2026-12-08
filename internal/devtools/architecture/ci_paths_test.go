package architecture_test

import (
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"
)

func TestCIPathFiltersReferenceExistingPaths(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}

	workflow := string(raw)

	filters := map[string]string{
		"e2e_paths":       extractShellAssignment(t, workflow, "e2e_paths"),
		"e2e_exclude":     extractShellAssignment(t, workflow, "e2e_exclude"),
		"container_paths": extractShellAssignment(t, workflow, "container_paths"),
	}

	for name, pattern := range filters {
		parsed, err := syntax.Parse(pattern, syntax.POSIX)
		if err != nil {
			t.Fatalf("%s is not valid POSIX ERE %q: %v", name, pattern, err)
		}

		for _, candidate := range expandLiteralPaths(parsed) {
			trimmed := strings.TrimSuffix(candidate, "/")

			info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(trimmed)))
			if statErr != nil {
				t.Errorf("%s names %q, which does not exist: %v", name, candidate, statErr)
				continue
			}

			if strings.HasSuffix(candidate, "/") && !info.IsDir() {
				t.Errorf("%s names directory %q, which is not a directory", name, candidate)
			}
		}
	}

	e2eInclude := regexp.MustCompile(filters["e2e_paths"])
	e2eExclude := regexp.MustCompile(filters["e2e_exclude"])
	triggersE2E := func(path string) bool {
		return !e2eExclude.MatchString(path) && e2eInclude.MatchString(path)
	}

	for _, tc := range []struct {
		path string
		want bool
	}{
		{"internal/shopping/service.go", true},
		{"internal/futurepackage/file.go", true},
		{"internal/devtools/scalefixture/fixture.go", true},
		{"internal/devtools/architecture/dependencies_test.go", false},
		{"cmd/savorum/main.go", true},
		{"cmd/scalecheck/main.go", true},
		{"cmd/futuretool/main.go", true},
		{"cmd/openapi/main.go", false},
		{"cmd/savorum-ocr/main.go", false},
		{"README.md", false},
	} {
		if got := triggersE2E(tc.path); got != tc.want {
			t.Errorf("triggersE2E(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func extractShellAssignment(t *testing.T, content, name string) string {
	t.Helper()

	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(name) + `='([^']+)'`)

	match := re.FindStringSubmatch(content)
	if len(match) != 2 {
		t.Fatalf("missing %s assignment in .github/workflows/ci.yml", name)
	}

	return match[1]
}

// expandLiteralPaths expands a literal/alternation/concatenation regex AST
// into the concrete repository paths it names.
func expandLiteralPaths(node *syntax.Regexp) []string {
	switch node.Op { //nolint:exhaustive // Non-literal regex operators do not name concrete repository paths.
	case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText, syntax.OpEmptyMatch:
		return []string{""}
	case syntax.OpLiteral:
		return []string{string(node.Rune)}
	case syntax.OpCapture:
		if len(node.Sub) == 0 {
			return []string{""}
		}

		return expandLiteralPaths(node.Sub[0])
	case syntax.OpAlternate:
		var out []string
		for _, sub := range node.Sub {
			out = append(out, expandLiteralPaths(sub)...)
		}

		return out
	case syntax.OpConcat:
		acc := []string{""}

		for _, sub := range node.Sub {
			parts := expandLiteralPaths(sub)

			next := make([]string, 0, len(acc)*len(parts))
			for _, prefix := range acc {
				for _, part := range parts {
					next = append(next, prefix+part)
				}
			}

			acc = next
		}

		return acc
	default:
		return nil
	}
}

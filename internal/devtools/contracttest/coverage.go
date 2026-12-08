package contracttest

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
)

// CoverageEnvironment names the file that collects the operations whose
// responses were validated. Test processes append to it; Uncovered reads it.
const CoverageEnvironment = "SAVORUM_CONTRACT_COVERAGE"

var recording sync.Mutex

func record(operation Operation, status int) {
	path := os.Getenv(CoverageEnvironment)
	if path == "" {
		return
	}

	recording.Lock()
	defer recording.Unlock()

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // The path comes from the test environment.
	if err != nil {
		return
	}

	defer file.Close()

	_, _ = fmt.Fprintf(file, "%s %s %d\n", operation.Method, operation.Path, status)
}

// Uncovered lists the operations that never produced a validated success or
// redirect response, or the declared 405 for a HEAD operation that refuses access.
func (c *Contract) Uncovered(path string) ([]Operation, error) {
	file, err := os.Open(path) //nolint:gosec // The path is the recorded-coverage file the caller names.
	if err != nil {
		return nil, fmt.Errorf("open coverage: %w", err)
	}

	defer file.Close()

	succeeded := map[Operation]bool{}
	refused := map[Operation]bool{}

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 {
			continue
		}

		operation := Operation{Method: fields[0], Path: fields[1]}
		if strings.HasPrefix(fields[2], "2") || strings.HasPrefix(fields[2], "3") {
			succeeded[operation] = true
		}

		if operation.Method == http.MethodHead && fields[2] == "405" {
			refused[operation] = true
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read coverage: %w", err)
	}

	var missing []Operation

	for _, operation := range c.Operations() {
		if !succeeded[operation] && (!refused[operation] || !c.declaresRefusal(operation)) {
			missing = append(missing, operation)
		}
	}

	slices.SortFunc(missing, func(a, b Operation) int { return strings.Compare(a.Path+" "+a.Method, b.Path+" "+b.Method) })

	return missing, nil
}

func (c *Contract) declaresRefusal(operation Operation) bool {
	responses := c.Details(operation).Responses

	for status := range responses {
		if strings.HasPrefix(status, "2") || strings.HasPrefix(status, "3") {
			return false
		}
	}

	_, declared := responses["405"]

	return declared
}

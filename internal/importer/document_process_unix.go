//go:build linux || darwin

package importer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Arguments remain positional shell parameters. File blocks use 1024 bytes,
// giving at most 8 MiB on both supported shells (512 or 1024 byte blocks).
// Soft limits precede hard limits for shells that apply -H independently.
const (
	documentLimitScript = `ulimit -S -c 0 && ulimit -H -c 0 && ulimit -S -t 15 && ulimit -H -t 15 && ulimit -S -f 8192 && ulimit -H -f 8192 && ` + documentMemoryLimitScript + `exec "$@"`
	ocrLimitScript      = `ulimit -S -c 0 && ulimit -H -c 0 && ulimit -S -t 120 && ulimit -H -t 120 && ulimit -S -f 8192 && ulimit -H -f 8192 && exec "$@"`
)

func documentCommand(ctx context.Context, name string, arguments ...string) (*exec.Cmd, error) {
	return boundedCommand(ctx, documentLimitScript, []string{"LC_ALL=C", "OMP_THREAD_LIMIT=1", "OMP_NUM_THREADS=1"}, name, arguments...)
}

func ocrCommand(ctx context.Context, name string, arguments ...string) (*exec.Cmd, error) {
	return boundedCommand(ctx, ocrLimitScript, []string{"LC_ALL=C", "OMP_THREAD_LIMIT=1", "OMP_NUM_THREADS=1", "GOMEMLIMIT=192MiB"}, name, arguments...)
}

func boundedCommand(ctx context.Context, script string, extraEnv []string, name string, arguments ...string) (*exec.Cmd, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("find document tool %s: %w", name, err)
	}

	args := []string{"-c", script, "savorum-document", path}
	args = append(args, arguments...)
	command := exec.CommandContext(ctx, "/bin/sh", args...) //nolint:gosec // fixed script; executable and arguments are positional parameters

	command.Env = append(documentEnvironment(os.Environ()), extraEnv...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return stopDocumentProcess(command) }

	return command, nil
}

// documentInheritedVariables are the only server variables document tools
// receive, so credentials and deployment configuration never reach them.
var documentInheritedVariables = map[string]bool{"PATH": true, "TMPDIR": true, "TESSDATA_PREFIX": true, "SAVORUM_OCR_MODELS": true}

func documentEnvironment(environment []string) []string {
	kept := []string{}

	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if documentInheritedVariables[name] {
			kept = append(kept, entry)
		}
	}

	return kept
}

func stopDocumentProcess(command *exec.Cmd) error {
	if command.Process == nil {
		return nil
	}

	if err := unix.Kill(-command.Process.Pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("stop document process group: %w", err)
	}

	return nil
}

package controllertest

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// uosExecer is the one container method the boot diagnostics need, so the
// capture can be tested without a console.
type uosExecer interface {
	Exec(ctx context.Context, cmd []string, options ...tcexec.ProcessOption) (int, io.Reader, error)
}

// uosBootDiagnostics are run inside a console that never became ready,
// before it is removed. The seeded console's unifi-core start-pre has timed
// out in CI with nothing recorded about which step blocked.
var uosBootDiagnostics = [][]string{
	{
		"journalctl", "-o", "short-precise",
		"-u", "unifi-core", "-u", "postgresql@14-main", "-u", "postgresql-cluster@14-main",
		"-u", "nginx", "-u", "systemd-networkd-wait-online", "-u", "uos-seed-owner",
		"--no-pager",
	},
	{"systemctl", "list-jobs"},
	{"ps", "-ef", "--forest"},
	// The image's own readiness check, and the markers it leaves at each
	// stage it passes.
	{"python3", "-m", "unifi_runtime.healthcheck", "seeded"},
	{"ls", "-la", "/tmp/unifi-ready", "/tmp/unifi-login-ready"},
}

// uosEarlyProcessDelay is when the process tree is snapshotted during boot,
// while a slow unifi-core start-pre, retried after each 90-second timeout,
// is still running.
const uosEarlyProcessDelay = 2 * time.Minute

// uosBootSnapshot holds the process tree captured early in the boot, for
// printing only if the console then fails to become ready.
type uosBootSnapshot struct {
	mu   sync.Mutex
	text string
}

func (s *uosBootSnapshot) set(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text = text
}

func (s *uosBootSnapshot) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text
}

// captureEarly snapshots the process tree after delay unless done closes
// first, which it does once the boot has finished either way.
func (s *uosBootSnapshot) captureEarly(c uosExecer, delay time.Duration, done <-chan struct{}) {
	select {
	case <-done:
		return
	case <-time.After(delay):
	}
	s.set(uosExec(c, []string{"ps", "-ef", "--forest"}))
}

// writeUOSBootDiagnostics writes the early snapshot and every diagnostic
// command's output to w, each under a header naming it.
func writeUOSBootDiagnostics(w io.Writer, c uosExecer, early string) {
	redact := uosDiagnosticRedactor(c)
	fmt.Fprintf(w, "==== UniFi OS console did not become ready: boot diagnostics ====\n")
	fmt.Fprintf(w, "---- ps -ef --forest at about %s into the boot ----\n", uosEarlyProcessDelay)
	if early == "" {
		early = "(not captured)\n"
	}
	fmt.Fprint(w, redact.Replace(early))
	for _, cmd := range uosBootDiagnostics {
		fmt.Fprintf(w, "---- %s ----\n", strings.Join(cmd, " "))
		fmt.Fprint(w, redact.Replace(uosExec(c, cmd)))
	}
	if l, ok := c.(uosLogger); ok {
		fmt.Fprintf(w, "---- docker logs (last %d lines) ----\n", uosLogTailLines)
		fmt.Fprint(w, redact.Replace(uosLogTail(l)))
	}
	fmt.Fprintf(w, "==== end of boot diagnostics ====\n")
}

// uosLogger is the container's log stream, where the image's readiness
// probe reports why it is refusing.
type uosLogger interface {
	Logs(ctx context.Context) (io.ReadCloser, error)
}

const uosLogTailLines = 200

func uosLogTail(l uosLogger) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rc, err := l.Logs(ctx)
	if err != nil {
		return fmt.Sprintf("(logs failed: %v)\n", err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		return fmt.Sprintf("(read failed: %v)\n", err)
	}
	lines := strings.SplitAfter(string(raw), "\n")
	if len(lines) > uosLogTailLines {
		lines = lines[len(lines)-uosLogTailLines:]
	}
	text := strings.Join(lines, "")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// uosRedacted replaces every secret value in the diagnostics. The capture
// lands in CI job logs, and the console's own services have printed its
// API key to the journal.
const uosRedacted = "[REDACTED]"

// uosMinSecretLen keeps short fixture passwords such as "admin" out of the
// replacer: they are not secrets, and replacing them would garble the
// journal wherever the word appears.
const uosMinSecretLen = 8

// uosDiagnosticRedactor collects the secret values the capture could
// contain: the API key the console wrote, if it got that far, and the
// credentials the harness exported for the provider.
func uosDiagnosticRedactor(c uosExecer) *strings.Replacer {
	secrets := []string{os.Getenv("UNIFI_API_KEY"), os.Getenv("UNIFI_PASSWORD")}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if code, out, err := c.Exec(ctx, []string{"cat", uosAPIKeyPath}, tcexec.Multiplexed()); err == nil && code == 0 {
		if raw, err := io.ReadAll(out); err == nil {
			secrets = append(secrets, strings.TrimSpace(string(raw)))
		}
	}
	var pairs []string
	for _, s := range secrets {
		if len(s) >= uosMinSecretLen {
			pairs = append(pairs, s, uosRedacted)
		}
	}
	return strings.NewReplacer(pairs...)
}

// uosExec runs cmd with its own deadline, since the caller's context may
// already have expired, and returns the output with any failure noted in it.
func uosExec(c uosExecer, cmd []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	code, out, err := c.Exec(ctx, cmd, tcexec.Multiplexed())
	if err != nil {
		return fmt.Sprintf("(exec failed: %v)\n", err)
	}
	raw, readErr := io.ReadAll(out)
	text := string(raw)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if readErr != nil {
		text += fmt.Sprintf("(read failed: %v)\n", readErr)
	}
	if code != 0 {
		text += fmt.Sprintf("(exit %d)\n", code)
	}
	return text
}

// uosSeedMarkers pick the owner seed's own account of the boot out of the
// console's log: how long the fresh API key was refused, when Network linked
// to UniFi OS, and whether the seed gave up. Stop removes the container and
// its log with it, so on a passing run these lines are otherwise lost, and
// with them how close the boot came to its budget.
var uosSeedMarkers = []string{
	"fresh API key accepted after",
	"Network linked to UniFi OS",
	"uos-seed-owner gave up",
}

// writeUOSSeedLines copies the seed lines from the console's log, once each:
// the seed prints to the console and the entrypoint also tails its log file,
// so every line can appear twice.
func writeUOSSeedLines(w io.Writer, l uosLogger) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fmt.Fprintf(w, "---- UniFi OS console seed ----\n")
	rc, err := l.Logs(ctx)
	if err != nil {
		fmt.Fprintf(w, "(logs failed: %v)\n", err)
		return
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		fmt.Fprintf(w, "(read failed: %v)\n", err)
		return
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if seen[line] || !slices.ContainsFunc(uosSeedMarkers, func(m string) bool { return strings.Contains(line, m) }) {
			continue
		}
		seen[line] = true
		fmt.Fprintln(w, line)
	}
	if len(seen) == 0 {
		fmt.Fprintln(w, "(no seed lines in the console log)")
	}
}

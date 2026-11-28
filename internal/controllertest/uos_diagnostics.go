package controllertest

import (
	"context"
	"fmt"
	"io"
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
// out on the forge with nothing recorded about which step blocked.
var uosBootDiagnostics = [][]string{
	{
		"journalctl", "-o", "short-precise",
		"-u", "unifi-core", "-u", "postgresql@14-main", "-u", "postgresql-cluster@14-main",
		"-u", "nginx", "-u", "systemd-networkd-wait-online", "-u", "uos-seed-owner",
		"--no-pager",
	},
	{"systemctl", "list-jobs"},
	{"ps", "-ef", "--forest"},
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
	fmt.Fprintf(w, "==== UniFi OS console did not become ready: boot diagnostics ====\n")
	fmt.Fprintf(w, "---- ps -ef --forest at about %s into the boot ----\n", uosEarlyProcessDelay)
	if early == "" {
		early = "(not captured)\n"
	}
	fmt.Fprint(w, early)
	for _, cmd := range uosBootDiagnostics {
		fmt.Fprintf(w, "---- %s ----\n", strings.Join(cmd, " "))
		fmt.Fprint(w, uosExec(c, cmd))
	}
	fmt.Fprintf(w, "==== end of boot diagnostics ====\n")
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

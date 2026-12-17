package controllertest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

type fakeExecer struct {
	ran     [][]string
	outputs map[string]string
	codes   map[string]int
	fail    map[string]error
}

func (f *fakeExecer) Exec(_ context.Context, cmd []string, _ ...tcexec.ProcessOption) (int, io.Reader, error) {
	f.ran = append(f.ran, cmd)
	key := cmd[0]
	if err := f.fail[key]; err != nil {
		return 0, nil, err
	}
	return f.codes[key], strings.NewReader(f.outputs[key]), nil
}

func TestWriteUOSBootDiagnosticsRunsEveryCommandUnderItsHeader(t *testing.T) {
	c := &fakeExecer{
		outputs: map[string]string{
			"journalctl": "unifi-core.service: start-pre operation timed out",
			"systemctl":  "JOB UNIT TYPE STATE\n",
			"ps":         "UID PID PPID\n",
		},
		codes: map[string]int{"systemctl": 1},
		fail:  map[string]error{},
	}
	var out bytes.Buffer
	writeUOSBootDiagnostics(&out, c, "early tree\n")

	if len(c.ran) != len(uosBootDiagnostics)+1 {
		t.Fatalf("ran %d commands, want %d (the key read plus every diagnostic)", len(c.ran), len(uosBootDiagnostics)+1)
	}
	text := out.String()
	for _, want := range []string{
		"---- ps -ef --forest at about 2m0s into the boot ----\nearly tree\n",
		"---- journalctl -o short-precise -u unifi-core",
		"unifi-core.service: start-pre operation timed out\n",
		"---- systemctl list-jobs ----\nJOB UNIT TYPE STATE\n(exit 1)\n",
		"---- ps -ef --forest ----\nUID PID PPID\n",
		"==== end of boot diagnostics ====",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostics lack %q:\n%s", want, text)
		}
	}
}

func TestWriteUOSBootDiagnosticsReportsAFailedExecAndAMissingSnapshot(t *testing.T) {
	c := &fakeExecer{fail: map[string]error{"journalctl": errors.New("container gone")}}
	var out bytes.Buffer
	writeUOSBootDiagnostics(&out, c, "")
	text := out.String()
	if !strings.Contains(text, "(not captured)") {
		t.Errorf("a missing early snapshot is not reported:\n%s", text)
	}
	if !strings.Contains(text, "(exec failed: container gone)") {
		t.Errorf("a failed exec is not reported:\n%s", text)
	}
	if len(c.ran) != len(uosBootDiagnostics)+1 {
		t.Errorf("a failed command stopped the rest: ran %d of %d", len(c.ran), len(uosBootDiagnostics)+1)
	}
}

func TestCaptureEarlyStopsWhenTheBootFinishesFirst(t *testing.T) {
	c := &fakeExecer{outputs: map[string]string{"ps": "tree\n"}}
	done := make(chan struct{})
	close(done)
	var s uosBootSnapshot
	s.captureEarly(c, time.Hour, done)
	if len(c.ran) != 0 || s.get() != "" {
		t.Errorf("captured after the boot finished: ran %v, snapshot %q", c.ran, s.get())
	}

	s.captureEarly(c, 0, make(chan struct{}))
	if s.get() != "tree\n" {
		t.Errorf("snapshot = %q, want the process tree", s.get())
	}
}

func TestWriteUOSBootDiagnosticsRedactsTheConsoleKeyAndHarnessSecrets(t *testing.T) {
	t.Setenv("UNIFI_API_KEY", "harness-exported-key-value")
	t.Setenv("UNIFI_PASSWORD", "admin")
	const consoleKey = "loSIbuJQ5OsHvopXiQESakfCYW5NrsR-"
	c := &fakeExecer{
		outputs: map[string]string{
			"cat":        consoleKey + "\n",
			"journalctl": "uos-seed-owner: minted API key 'unifi-containers-seeded': " + consoleKey + " -> /unifi/api-key\nowner 'admin' created\n",
			"systemctl":  "UNIFI_API_KEY=harness-exported-key-value\n",
			"ps":         "\n",
		},
		fail: map[string]error{},
	}
	var out bytes.Buffer
	writeUOSBootDiagnostics(&out, c, "early "+consoleKey+"\n")
	text := out.String()
	for _, secret := range []string{consoleKey, "harness-exported-key-value"} {
		if strings.Contains(text, secret) {
			t.Errorf("diagnostics leak %q:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "minted API key 'unifi-containers-seeded': [REDACTED]") {
		t.Errorf("the console key is not replaced in place:\n%s", text)
	}
	if !strings.Contains(text, "owner 'admin' created") {
		t.Errorf("a short fixture password was redacted, garbling the journal:\n%s", text)
	}
}

type fakeLoggingExecer struct {
	fakeExecer
	logs string
}

func (f *fakeLoggingExecer) Logs(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.logs)), nil
}

func TestWriteUOSBootDiagnosticsTailsAndRedactsTheContainerLog(t *testing.T) {
	t.Setenv("UNIFI_API_KEY", "")
	t.Setenv("UNIFI_PASSWORD", "")
	const consoleKey = "loSIbuJQ5OsHvopXiQESakfCYW5NrsR-"
	var logs strings.Builder
	logs.WriteString("dropped first line\n")
	for i := 0; i < uosLogTailLines; i++ {
		logs.WriteString("readyz: refusing at stage v2-settle (HTTP 503)\n")
	}
	logs.WriteString("key " + consoleKey + "\n")
	c := &fakeLoggingExecer{
		fakeExecer: fakeExecer{outputs: map[string]string{"cat": consoleKey}, fail: map[string]error{}},
		logs:       logs.String(),
	}
	var out bytes.Buffer
	writeUOSBootDiagnostics(&out, c, "")
	text := out.String()
	if !strings.Contains(text, "---- docker logs (last 200 lines) ----\n") {
		t.Fatalf("no container log section:\n%s", text)
	}
	if strings.Contains(text, "dropped first line") {
		t.Error("the log is not cut to its last lines")
	}
	if !strings.Contains(text, "refusing at stage v2-settle") || !strings.Contains(text, "key [REDACTED]") {
		t.Errorf("the log tail is missing or unredacted:\n%s", text)
	}
}

type fakeConsoleLog struct{ logs string }

func (f fakeConsoleLog) Logs(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.logs)), nil
}

func TestWriteUOSSeedLinesKeepsEachSeedLineOnce(t *testing.T) {
	logs := strings.Join([]string{
		"readyz: refusing at stage v2-settle (HTTP 503)",
		"uos-seed-owner: fresh API key accepted after 42s of refusals",
		"uos-seed-owner: fresh API key accepted after 42s of refusals",
		"uos-seed-owner: Network linked to UniFi OS: 2026-12-17T15:53:10Z",
		"uos-seed-owner: probing /api/system",
		"",
	}, "\n")
	var out bytes.Buffer
	writeUOSSeedLines(&out, fakeConsoleLog{logs})
	want := "---- UniFi OS console seed ----\n" +
		"uos-seed-owner: fresh API key accepted after 42s of refusals\n" +
		"uos-seed-owner: Network linked to UniFi OS: 2026-12-17T15:53:10Z\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestWriteUOSSeedLinesReportsAGaveUpAndAnEmptyLog(t *testing.T) {
	var out bytes.Buffer
	writeUOSSeedLines(&out, fakeConsoleLog{"uos-seed-owner gave up: this console will never have an owner or API key; stopping the container (exit 70)\n"})
	if !strings.Contains(out.String(), "uos-seed-owner gave up") {
		t.Errorf("gave-up line missing:\n%s", out.String())
	}
	out.Reset()
	writeUOSSeedLines(&out, fakeConsoleLog{"unrelated\n"})
	if !strings.Contains(out.String(), "(no seed lines in the console log)") {
		t.Errorf("empty log not reported:\n%s", out.String())
	}
}

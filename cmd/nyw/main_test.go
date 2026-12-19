package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "help", args: []string{"help"}, wantCode: exitOK, wantStdout: "Usage:"},
		{name: "help flag", args: []string{"--help"}, wantCode: exitOK, wantStdout: "Usage:"},
		{name: "version", args: []string{"version"}, wantCode: exitOK, wantStdout: "nyw "},
		{name: "no command", args: nil, wantCode: exitUsage, wantStderr: "missing command"},
		{name: "unknown command", args: []string{"frobnicate"}, wantCode: exitUsage, wantStderr: `unknown command "frobnicate"`},
		{name: "unknown flag", args: []string{"--nope"}, wantCode: exitUsage, wantStderr: "-nope"},
		{name: "extra argument", args: []string{"version", "now"}, wantCode: exitUsage, wantStderr: "version takes no argument"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}

			checkOutput(t, "stdout", stdout.String(), tt.wantStdout)
			checkOutput(t, "stderr", stderr.String(), tt.wantStderr)
		})
	}
}

// checkOutput fails if got does not contain want, or is not empty when want is.
func checkOutput(t *testing.T, stream, got, want string) {
	t.Helper()

	if want == "" && got != "" {
		t.Errorf("%s = %q, want it empty", stream, got)
	}

	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", stream, got, want)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("disk full")
}

func TestRunReportsWriteErrors(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer

	if code := run([]string{"version"}, failingWriter{}, &stderr); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}

	checkOutput(t, "stderr", stderr.String(), "disk full")
}

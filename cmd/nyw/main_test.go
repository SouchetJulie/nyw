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
		{name: "config show", args: []string{"config", "show", "--max-usd", "2"}, wantCode: exitOK, wantStdout: "(--max-usd)"},
		{name: "config without subcommand", args: []string{"config"}, wantCode: exitUsage, wantStderr: "config needs a subcommand"},
		{name: "config help", args: []string{"config", "help"}, wantCode: exitOK, wantStdout: "nyw config <subcommand>"},
		{name: "config --help", args: []string{"config", "--help"}, wantCode: exitOK, wantStdout: "nyw config <subcommand>"},
		{name: "config -h", args: []string{"config", "-h"}, wantCode: exitOK, wantStdout: "Flags of \"show\""},
		{name: "config show --help", args: []string{"config", "show", "--help"}, wantCode: exitOK, wantStdout: "--max-usd n"},
		{name: "config help argument", args: []string{"config", "help", "show"}, wantCode: exitUsage, wantStderr: "config help takes no argument"},
		{name: "unknown config subcommand", args: []string{"config", "list"}, wantCode: exitUsage, wantStderr: `unknown config subcommand "list"`},
		{name: "help mentions config", args: []string{"help"}, wantCode: exitOK, wantStdout: "nyw config help"},
		{name: "config show argument", args: []string{"config", "show", "now"}, wantCode: exitUsage, wantStderr: "takes no argument"},
		{name: "config show bad flag", args: []string{"config", "show", "--max-usd", "free"}, wantCode: exitUsage, wantStderr: "not a number"},
		{name: "invalid configuration", args: []string{"config", "show", "--config", "missing.yaml"}, wantCode: exitError, wantStderr: "configuration:"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			if code := run(tt.args, &stdout, &stderr, testSystem(t)); code != tt.wantCode {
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

	if code := run([]string{"version"}, failingWriter{}, &stderr, testSystem(t)); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}

	checkOutput(t, "stderr", stderr.String(), "disk full")
}

// testSystem is an empty machine: no environment, no home, a fresh directory.
func testSystem(t *testing.T) system {
	t.Helper()

	return system{dir: t.TempDir()}
}

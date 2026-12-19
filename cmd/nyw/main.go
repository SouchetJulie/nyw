// Command nyw is a cost-bounded, adversarial code review tool.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usage = `nyw reviews code changes with LLMs, within a fixed budget.

Usage:

  nyw <command>

Commands:

  version   print the version
  help      print this help
`

// Exit codes returned by the command line.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// errUsage marks errors caused by how the command was called.
var errUsage = errors.New("usage error")

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes the command line and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	err := dispatch(args, stdout)
	if err == nil {
		return exitOK
	}

	// Nothing useful can be done if stderr itself fails.
	_, _ = fmt.Fprintf(stderr, "nyw: %v\n", err)

	if errors.Is(err, errUsage) {
		_, _ = fmt.Fprintln(stderr, `Run "nyw help" for usage.`)

		return exitUsage
	}

	return exitError
}

func dispatch(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("nyw", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // errors are reported once, by run

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return printHelp(stdout)
		}

		return fmt.Errorf("%w: %w", errUsage, err)
	}

	if flags.NArg() == 0 {
		return fmt.Errorf("%w: missing command", errUsage)
	}

	command, rest := flags.Arg(0), flags.Args()[1:]
	if len(rest) > 0 {
		return fmt.Errorf("%w: %s takes no argument, got %q", errUsage, command, rest)
	}

	switch command {
	case "help":
		return printHelp(stdout)
	case "version":
		return printVersion(stdout)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
}

func printHelp(w io.Writer) error {
	if _, err := io.WriteString(w, usage); err != nil {
		return fmt.Errorf("print help: %w", err)
	}

	return nil
}

func printVersion(w io.Writer) error {
	if _, err := fmt.Fprintf(w, "nyw %s\n", version()); err != nil {
		return fmt.Errorf("print version: %w", err)
	}

	return nil
}

// version returns the version recorded by the Go toolchain at build time.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}

	return info.Main.Version
}

// Command nyw is a cost-bounded, adversarial code review tool.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/SouchetJulie/nyw/internal/config"
)

const usage = `nyw reviews code changes with LLMs, within a fixed budget.

Usage:

  nyw <command> [flags]

Commands:

  config    inspect the configuration (run "nyw config help")
  version   print the version
  help      print this help
`

const configUsage = `nyw config inspects the configuration of a run.

Usage:

  nyw config <subcommand> [flags]

Subcommands:

  show   print each setting, its value and where it comes from
  help   print this help

Flags of "show":

  --base ref     branch or ref the change is compared with (default main)
  --config file  repository configuration file (default .nyw.yaml)
  --ci           read the repository configuration from the base branch,
                 as in CI (also when CI=true)
  --max-usd n    hard budget of the run, in US dollars

Sources, strongest first: flags, NYW_* variables, .nyw.yaml, the files it
extends, ~/.nyw/config.yaml, defaults. See docs/configuration.md.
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
	sys := system{env: os.Environ()}
	sys.home, _ = os.UserHomeDir() // no home: no user settings
	sys.dir, _ = os.Getwd()        // no directory: git reports the error

	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, sys))
}

// system is what the commands read from the machine, so that tests can
// replace it.
type system struct {
	env  []string
	home string
	dir  string
}

// run executes the command line and returns the process exit code.
func run(args []string, stdout, stderr io.Writer, sys system) int {
	err := dispatch(args, stdout, sys)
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

func dispatch(args []string, stdout io.Writer, sys system) error {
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

	switch command {
	case "config":
		return configCommand(rest, stdout, sys)
	case "help", "version":
		if len(rest) > 0 {
			return fmt.Errorf("%w: %s takes no argument, got %q", errUsage, command, rest)
		}

		if command == "help" {
			return printHelp(stdout)
		}

		return printVersion(stdout)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
}

func configCommand(args []string, stdout io.Writer, sys system) error {
	switch {
	case len(args) == 0:
		return fmt.Errorf("%w: config needs a subcommand: show or help", errUsage)
	case args[0] == "help" || args[0] == "-h" || args[0] == "-help" || args[0] == "--help":
		if len(args) > 1 {
			return fmt.Errorf("%w: config help takes no argument, got %q", errUsage, args[1:])
		}

		return printText(stdout, configUsage)
	case args[0] != "show":
		return fmt.Errorf("%w: unknown config subcommand %q", errUsage, args[0])
	}

	flags := flag.NewFlagSet("config show", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configFlags := config.BindFlags(flags)

	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return printText(stdout, configUsage)
		}

		return fmt.Errorf("%w: %w", errUsage, err)
	}

	if flags.NArg() > 0 {
		return fmt.Errorf("%w: config show takes no argument, got %q", errUsage, flags.Args())
	}

	ctx := context.Background()
	root := repoRoot(ctx, sys.dir)

	cfg, err := config.Load(ctx, config.Inputs{
		Root:  root,
		Flags: configFlags,
		Env:   sys.env,
		Home:  sys.home,
		Git:   config.ExecGit{Dir: root},
		Fetch: config.HTTPFetcher{CacheDir: cacheDir(sys)},
	})
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	return config.Show(stdout, cfg) //nolint:wrapcheck // Show already says what failed
}

// repoRoot returns the root of the git repository around dir, or dir itself
// outside a repository.
func repoRoot(ctx context.Context, dir string) string {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir

	out, err := cmd.Output()
	if err != nil {
		return dir
	}

	return strings.TrimSpace(string(out))
}

// cacheDir keeps downloaded extended files: ~/.nyw/cache.
func cacheDir(sys system) string {
	if sys.home == "" {
		return ""
	}

	return filepath.Join(sys.home, ".nyw", "cache")
}

func printHelp(w io.Writer) error {
	return printText(w, usage)
}

func printText(w io.Writer, text string) error {
	if _, err := io.WriteString(w, text); err != nil {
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

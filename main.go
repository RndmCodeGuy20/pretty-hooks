// Command pretty-hooks (alias: ph) runs pretty, configurable git hooks.
//
// Usage:
//
//	pretty-hooks init [--preset go|node|hygiene|minimal] [--force]
//	pretty-hooks run <hook> [hook-args...] [--config PATH] [--skip NAME]... [--fix] [--no-cache] [--ci]
//	pretty-hooks workflow run <name> [--config PATH] [--skip NAME]... [--fix] [--no-cache] [--ci]
//	pretty-hooks doctor [--config PATH]
//	pretty-hooks stats [--hook NAME]
//	pretty-hooks upgrade
//	pretty-hooks version
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/RndmCodeGuy20/pretty-hooks/internal/config"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/doctor"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/initcmd"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/render"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/runner"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/stats"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/upgrade"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

const toolName = "pretty-hooks"

func main() {
	os.Exit(dispatch(os.Args[1:], os.Stdout))
}

func dispatch(args []string, out *os.File) int {
	if len(args) == 0 {
		usage(out)
		return 2
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:], out)
	case "run":
		return cmdRun(args[1:], out, false)
	case "workflow":
		return cmdWorkflow(args[1:], out)
	case "doctor":
		return cmdDoctor(args[1:], out)
	case "stats":
		return cmdStats(args[1:], out)
	case "upgrade":
		return cmdUpgrade(out)
	case "version", "--version", "-v":
		fmt.Fprintln(out, toolName, version)
		return 0
	case "help", "--help", "-h":
		usage(out)
		return 0
	default:
		fmt.Fprintf(out, "unknown command %q\n\n", args[0])
		usage(out)
		return 2
	}
}

func usage(out *os.File) {
	fmt.Fprintf(out, `usage: %s <command> [flags]

commands:
  init [--preset go|node|minimal] [--force]   scaffold config + install git shims
  run <hook> [--config PATH] [--skip NAME]... [--fix] [--no-cache] [--ci]
                                              execute a hook's steps (fail-fast)
  workflow run <name> [--config PATH] [--skip NAME]... [--fix] [--no-cache] [--ci]
                                              execute a named workflow
  doctor [--config PATH]                      check setup (shims, binaries, CI pins)
  stats [--hook NAME]                         show step timing history
  upgrade                                     update to the latest release
  version                                     print version

env:
  HOOKS_OFF=1   skip execution (emergency kill-switch)
  PH_FIX=1      same as --fix (repair, re-stage, re-run once)
  NO_COLOR=1    force plain output
`, toolName)
}

func cmdInit(args []string, out *os.File) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(out)
	preset := fs.String("preset", "go", "scaffold preset: go|node|minimal")
	force := fs.Bool("force", false, "overwrite existing config and foreign hook files")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	r := render.New(out)
	cwd, _ := os.Getwd()
	if err := initcmd.Execute(cwd, *preset, *force, r); err != nil {
		r.Error(err.Error())
		return 1
	}
	return 0
}

func cmdStats(args []string, out *os.File) int {
	hook := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--hook" && i+1 < len(args):
			i++
			hook = args[i]
		case strings.HasPrefix(a, "--hook="):
			hook = strings.TrimPrefix(a, "--hook=")
		case a == "--help" || a == "-h":
			fmt.Fprintln(out, "usage: pretty-hooks stats [--hook NAME]")
			return 0
		default:
			fmt.Fprintf(out, "unknown argument %q\n", a)
			return 2
		}
	}
	root := runner.RepoRoot("")
	if root == "" {
		if cwd, err := os.Getwd(); err == nil {
			root = cwd
		}
	}
	r := render.New(out)
	r.Info(stats.Format(stats.Aggregate(root, hook)))
	return 0
}

func cmdUpgrade(out *os.File) int {
	r := render.New(out)
	msg, err := upgrade.Upgrade(version)
	if err != nil {
		r.Error(err.Error())
		return 1
	}
	r.Info(msg)
	return 0
}

func cmdDoctor(args []string, out *os.File) int {
	cfgPath := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--config" && i+1 < len(args):
			i++
			cfgPath = args[i]
		case strings.HasPrefix(a, "--config="):
			cfgPath = strings.TrimPrefix(a, "--config=")
		case a == "--help" || a == "-h":
			fmt.Fprintln(out, "usage: pretty-hooks doctor [--config PATH]")
			return 0
		default:
			fmt.Fprintf(out, "unknown argument %q\n", a)
			return 2
		}
	}
	r := render.New(out)
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		var err error
		cfgPath, err = config.Find(cwd)
		if err != nil {
			r.Error(err.Error())
			return 1
		}
	}
	root := runner.RepoRoot("")
	if root == "" {
		if cwd, err := os.Getwd(); err == nil {
			root = cwd
		}
	}
	results, err := doctor.Run(root, cfgPath)
	if err != nil {
		r.Error(err.Error())
		return 1
	}
	failed := false
	for _, res := range results {
		var mark string
		switch res.Level {
		case doctor.OK:
			mark = "ok"
		case doctor.Warn:
			mark = "warn"
		default:
			mark = "FAIL"
			failed = true
		}
		r.Info(fmt.Sprintf("%-4s %-16s %s", mark, res.Name, res.Detail))
	}
	if failed {
		return 1
	}
	return 0
}

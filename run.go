package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RndmCodeGuy20/pretty-hooks/internal/config"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/render"
	"github.com/RndmCodeGuy20/pretty-hooks/internal/runner"
)

const runFlags = "[--config PATH] [--skip NAME]... [--fix] [--no-cache] [--ci]"
const hookUsage = "usage: pretty-hooks run <hook> [hook-args...] " + runFlags
const workflowUsage = "usage: pretty-hooks workflow run <name> " + runFlags

func cmdWorkflow(args []string, out *os.File) int {
	if len(args) > 0 {
		switch args[0] {
		case "run":
			return cmdRun(args[1:], out, true)
		case "--help", "-h", "help":
			fmt.Fprintln(out, workflowUsage)
			return 0
		}
		fmt.Fprintf(out, "unknown workflow command %q\n", args[0])
	}
	fmt.Fprintln(out, workflowUsage)
	return 2
}

func cmdRun(args []string, out *os.File, direct bool) int {
	usage := hookUsage
	if direct {
		usage = workflowUsage
	}
	// Manual parsing (instead of flag.FlagSet) so flags may appear
	// before or after the hook name: 'run pre-push --skip lint'.
	var skips []string
	cfgPath := ""
	fixFlag := false
	noCache := false
	ciFlag := false
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--skip" && i+1 < len(args):
			i++
			skips = append(skips, args[i])
		case strings.HasPrefix(a, "--skip="):
			skips = append(skips, strings.TrimPrefix(a, "--skip="))
		case a == "--config" && i+1 < len(args):
			i++
			cfgPath = args[i]
		case strings.HasPrefix(a, "--config="):
			cfgPath = strings.TrimPrefix(a, "--config=")
		case a == "--fix":
			fixFlag = true
		case a == "--no-cache":
			noCache = true
		case a == "--ci":
			ciFlag = true
		case a == "--help" || a == "-h":
			fmt.Fprintln(out, usage)
			return 0
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(out, "unknown flag %q\n", a)
			return 2
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) == 0 || (direct && len(positional) != 1) {
		fmt.Fprintln(out, usage)
		return 2
	}
	name := positional[0]
	r := render.New(out)
	if ciFlag || os.Getenv("GITHUB_ACTIONS") == "true" {
		r.EnableCI()
	}
	// Hook arguments (commit-msg file, pre-push remote details) reach steps
	// as PH_NARGS and PH_ARG_0..N. Shims forward "$@" here.
	if !direct {
		for i, a := range positional[1:] {
			_ = os.Setenv(fmt.Sprintf("PH_ARG_%d", i), a)
		}
		_ = os.Setenv("PH_NARGS", fmt.Sprintf("%d", len(positional)-1))
		if os.Getenv("HOOKS_OFF") == "1" {
			r.Warn("HOOKS_OFF=1, skipping " + name)
			return 0
		}
	}

	path := cfgPath
	if path == "" {
		cwd, _ := os.Getwd()
		var err error
		path, err = config.Find(cwd)
		if err != nil {
			r.Error(err.Error())
			return 1
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		r.Error(err.Error())
		return 1
	}
	runKey := name
	var steps []config.Step
	if direct {
		steps, err = cfg.WorkflowSteps(name)
		runKey = "workflow:" + name
	} else {
		steps, err = cfg.StepsFor(name)
	}
	if err != nil {
		r.Error(err.Error())
		return 1
	}
	preCommit := !direct && name == "pre-commit"

	root := runner.RepoRoot("")
	if root == "" {
		if direct {
			root, err = filepath.Abs(filepath.Dir(path))
		} else {
			root, err = os.Getwd()
		}
		if err != nil {
			r.Error(err.Error())
			return 1
		}
	}

	var staged []string
	filterChanged := false
	if preCommit {
		// Best effort: if git can't tell us, run everything.
		filterChanged = true
		staged, _ = runner.StagedFiles(root)
	}

	skip := map[string]bool{}
	for _, s := range skips {
		skip[s] = true
	}
	fix := fixFlag || os.Getenv("PH_FIX") == "1"
	if direct {
		for _, s := range steps {
			if !skip[s.Name] && (strings.Contains(s.Run, "{staged_files}") ||
				(fix && strings.Contains(s.Fix, "{staged_files}"))) {
				r.Error(fmt.Sprintf("workflow %q step %q uses {staged_files}; run it from a pre-commit hook", name, s.Name))
				return 1
			}
		}
	}

	r.Header(toolName, runKey, len(steps))
	for _, s := range steps {
		if s.Cache && len(s.CacheInputs) == 0 && len(s.OnlyIfChanged) == 0 {
			r.Warn(fmt.Sprintf("step %q sets cache without inputs; add cache_inputs or only_if_changed", s.Name))
		}
	}
	results, runErr := runner.Run(steps, r, out, runner.Options{
		Skip:          skip,
		Staged:        staged,
		FilterChanged: filterChanged,
		Fix:           fix,
		Stash:         preCommit && cfg.Hooks[name].Stash,
		Hook:          runKey,
		NoCache:       noCache,
		RootDir:       root,
	})
	r.Summary(results)
	if runErr != nil {
		r.Error(runErr.Error())
		return 1
	}
	return 0
}

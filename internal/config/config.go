// Package config loads and validates pretty-hooks YAML configuration.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// PrimaryConfigName is the canonical config file name.
	PrimaryConfigName = ".pretty-hooks.yml"
	// AltConfigName is accepted as a fallback extension variant.
	AltConfigName = ".pretty-hooks.yaml"
)

// Step is a single command executed by a hook or workflow.
type Step struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
	// Fix repairs failure causes (formatters with --write). Runs once on
	// failure when --fix is passed, then the step runs one final time.
	Fix string `yaml:"fix,omitempty"`
	// Group runs this step concurrently with adjacent steps sharing the
	// name. Empty means sequential. Groups run in order, fail-fast.
	Group string `yaml:"group,omitempty"`
	// Cache skips the step when inputs are unchanged since the last pass.
	// Inputs default to OnlyIfChanged; without either, caching is off.
	Cache       bool     `yaml:"cache,omitempty"`
	CacheInputs []string `yaml:"cache_inputs,omitempty"`
	// Workdir is resolved relative to the repository root. Empty means repo root.
	Workdir string `yaml:"workdir,omitempty"`
	// Env adds (or overrides) environment variables for this step.
	// Values go through os.ExpandEnv.
	Env map[string]string `yaml:"env,omitempty"`
	// OnlyIfChanged holds glob patterns matched against staged files.
	// Each pattern matches the full repo-relative path or the basename.
	// Only evaluated for pre-commit; ignored by pre-push (all steps run).
	OnlyIfChanged []string `yaml:"only_if_changed,omitempty"`
}

// Hook defines inline steps or references a named workflow.
type Hook struct {
	Steps    []Step `yaml:"steps"`
	Workflow string `yaml:"workflow,omitempty"`
	// Stash hides unstaged changes while steps run (pre-commit).
	// Untracked files are left alone.
	Stash bool `yaml:"stash,omitempty"`
}

// Workflow is a named sequence of reusable steps.
type Workflow struct {
	Steps []Step `yaml:"steps"`
}

// File is the root of the YAML config.
type File struct {
	Hooks     map[string]Hook     `yaml:"hooks"`
	Workflows map[string]Workflow `yaml:"workflows"`
}

// Find walks up from startDir looking for a config file, stopping at the
// filesystem root or the first directory containing a .git entry.
func Find(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		for _, name := range []string{PrimaryConfigName, AltConfigName} {
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, nil
			}
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return "", fmt.Errorf("no %s found (searched up to repo root %s)", PrimaryConfigName, dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s found", PrimaryConfigName)
		}
		dir = parent
	}
}

// Load reads, parses, and validates a config file.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", path, err)
	}
	return &f, nil
}

// Validate rejects empty names, empty commands, and duplicate step names per hook.
func (f *File) Validate() error {
	if len(f.Hooks) == 0 && len(f.Workflows) == 0 {
		return fmt.Errorf("no hooks or workflows defined (expected a \"hooks:\" or \"workflows:\" mapping)")
	}
	for _, name := range sortedNames(f.Workflows) {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("workflow has an empty name")
		}
		if err := validateSteps(fmt.Sprintf("workflow %q", name), f.Workflows[name].Steps); err != nil {
			return err
		}
	}
	for _, name := range sortedNames(f.Hooks) {
		h := f.Hooks[name]
		subject := fmt.Sprintf("hook %q", name)
		if h.Workflow != "" {
			if h.Steps != nil {
				return fmt.Errorf("%s defines both steps and a workflow", subject)
			}
			if _, ok := f.Workflows[h.Workflow]; !ok {
				return fmt.Errorf("%s references unknown workflow %q", subject, h.Workflow)
			}
			continue
		}
		if err := validateSteps(subject, h.Steps); err != nil {
			return err
		}
	}
	return nil
}

func validateSteps(subject string, steps []Step) error {
	if len(steps) == 0 {
		return fmt.Errorf("%s has no steps", subject)
	}
	seen := map[string]bool{}
	for i, s := range steps {
		if s.Name == "" {
			return fmt.Errorf("%s step %d has no name", subject, i+1)
		}
		if s.Run == "" {
			return fmt.Errorf("%s step %q has no run command", subject, s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("%s has duplicate step name %q", subject, s.Name)
		}
		seen[s.Name] = true
	}
	return nil
}

// StepsFor returns the steps for a hook, or an error listing known hooks.
func (f *File) StepsFor(hook string) ([]Step, error) {
	h, ok := f.Hooks[hook]
	if !ok {
		return nil, fmt.Errorf("no %q hook configured (known: %v)", hook, sortedNames(f.Hooks))
	}
	if h.Workflow != "" {
		return f.WorkflowSteps(h.Workflow)
	}
	return h.Steps, nil
}

// WorkflowSteps returns the steps for a named workflow.
func (f *File) WorkflowSteps(name string) ([]Step, error) {
	w, ok := f.Workflows[name]
	if !ok {
		return nil, fmt.Errorf("no %q workflow configured (known: %v)", name, sortedNames(f.Workflows))
	}
	return w.Steps, nil
}

func sortedNames[V any](entries map[string]V) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

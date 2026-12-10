package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedWorkflows(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GITHUB_ACTIONS", "false")
	cfg := `workflows:
  verify:
    steps:
      - name: probe
        run: echo "PROBE-${PH_ARG_0:-manual}"
hooks:
  pre-push:
    workflow: verify
`
	if err := os.WriteFile(".pretty-hooks.yml", []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		args     []string
		hooksOff string
		want     string
	}{
		{"manual", []string{"workflow", "run", "verify"}, "1", "\n    PROBE-manual\n"},
		{"hook", []string{"run", "pre-push", "origin"}, "0", "\n    PROBE-origin\n"},
		{"skip", []string{"workflow", "run", "verify", "--skip", "probe"}, "0", "skipped (--skip)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOOKS_OFF", tc.hooksOff)
			t.Setenv("PH_ARG_0", "")
			t.Setenv("PH_NARGS", "")
			out, err := os.Create(filepath.Join(t.TempDir(), "output"))
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			code := dispatch(tc.args, out)
			data, err := os.ReadFile(out.Name())
			if err != nil {
				t.Fatal(err)
			}
			if code != 0 || !strings.Contains(string(data), tc.want) {
				t.Fatalf("exit %d, output %q; want success with %q", code, data, tc.want)
			}
		})
	}
}

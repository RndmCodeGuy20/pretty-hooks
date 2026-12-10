package runner

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

const stashMessage = "pretty-hooks pre-commit"

// stashPushIfDirty stashes unstaged changes to tracked files so steps test
// staged content only. An empty OID means there was nothing to stash.
func stashPushIfDirty(root string) (string, error) {
	dirty, err := hasUnstagedChanges(root)
	if err != nil {
		return "", err
	}
	if !dirty {
		return "", nil
	}
	before := stashHead(root)
	cmd := exec.Command("git", "stash", "push", "--keep-index", "-m", stashMessage)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("stash push: %v: %s", err, strings.TrimSpace(string(out)))
	}
	after := stashHead(root)
	if after == "" || after == before {
		return "", fmt.Errorf("stash push created no new entry for the unstaged changes")
	}
	return after, nil
}

func stashHead(root string) string {
	cmd := exec.Command("git", "rev-parse", "--verify", "refs/stash")
	cmd.Dir = root
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

func hasUnstagedChanges(root string) (bool, error) {
	cmd := exec.Command("git", "status", "--porcelain=v1", "--untracked-files=no")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("git status: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		// Second column holds the worktree state; blank means clean.
		if len(line) >= 2 && line[1] != ' ' {
			return true, nil
		}
	}
	return false, nil
}

// The stash's second parent contains the original index. Applying its diff
// against the stashed worktree restores only the unstaged edits.
func stashPop(root, oid string) error {
	if stashHead(root) != oid {
		return fmt.Errorf("stash %s is no longer the latest entry (inspect with git stash list)", oid)
	}
	diff := exec.Command("git", "diff", "--binary", "--no-ext-diff", "--no-textconv",
		"--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", oid+"^2", oid, "--")
	diff.Dir = root
	patch, err := diff.Output()
	if err != nil {
		return fmt.Errorf("read stash %s: %w (inspect with git stash list)", oid, err)
	}
	if len(patch) > 0 {
		apply := exec.Command("git", "apply", "--whitespace=nowarn")
		apply.Dir = root
		apply.Stdin = bytes.NewReader(patch)
		if out, err := apply.CombinedOutput(); err != nil {
			return fmt.Errorf("restore unstaged edits from stash %s: %w: %s (stash retained; inspect with git stash list)", oid, err, strings.TrimSpace(string(out)))
		}
	}
	if stashHead(root) != oid {
		return fmt.Errorf("restored unstaged edits, but stash %s is no longer the latest entry and was retained", oid)
	}
	drop := exec.Command("git", "stash", "drop", "stash@{0}")
	drop.Dir = root
	if out, err := drop.CombinedOutput(); err != nil {
		return fmt.Errorf("drop stash %s after restoring unstaged edits: %w: %s", oid, err, strings.TrimSpace(string(out)))
	}
	return nil
}

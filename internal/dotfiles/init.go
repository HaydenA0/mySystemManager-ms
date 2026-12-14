// Package dotfiles sets up a config folder (~/.config) as a clone of a
// dotfiles repo, keeping what is already there unless told to overwrite it.
package dotfiles

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Init makes dir a clone of url. The repo is cloned without its files, its
// .git is moved into dir, then each top-level folder or file of the repo is
// put in place. One that already exists in dir is overwritten or skipped, as
// answered on in; an overwritten one is first moved to a backup folder next
// to dir. A skipped one is left as it is, so git shows how it differs.
func Init(url, dir string, in io.Reader, out io.Writer) error {
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git is not installed; install it with: sudo pacman -S git")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		origin, _ := git(dir, "remote", "get-url", "origin")
		if origin == url || origin == sshURL(url) {
			fmt.Fprintf(out, "%s is already a clone of %s\n", dir, url)
			return nil
		}
		return fmt.Errorf("%s is already a git repo (origin %q)", dir, origin)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// next to dir, so moving .git out of it is a rename on the same disk
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".ms-init-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	fmt.Fprintf(out, "cloning %s\n", url)
	if _, err := git("", "clone", "--no-checkout", "--quiet", url, tmp); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(tmp, ".git"), filepath.Join(dir, ".git")); err != nil {
		return err
	}
	// the index of a --no-checkout clone is empty; match it to the repo
	// without touching any file in dir
	if _, err := git(dir, "reset", "--quiet"); err != nil {
		return err
	}
	if push := sshURL(url); push != "" {
		if _, err := git(dir, "remote", "set-url", "--push", "origin", push); err != nil {
			return err
		}
		fmt.Fprintf(out, "pulls use %s, pushes use %s\n", url, push)
	}

	list, err := git(dir, "ls-tree", "--name-only", "HEAD")
	if err != nil {
		return err
	}
	answers := bufio.NewReader(in)
	backup := ""
	var skipped []string
	for _, name := range strings.Split(list, "\n") {
		if name == "" {
			continue
		}
		path := filepath.Join(dir, name)
		note := ""
		if _, err := os.Lstat(path); err == nil {
			overwrite, err := ask(answers, out, name)
			if err != nil {
				return err
			}
			if !overwrite {
				fmt.Fprintf(out, "  ↷ %s skipped, yours is kept\n", name)
				skipped = append(skipped, name)
				continue
			}
			if backup == "" {
				backup = dir + ".ms-backup-" + time.Now().Format("20060102-150405")
				if err := os.MkdirAll(backup, 0o755); err != nil {
					return err
				}
			}
			if err := os.Rename(path, filepath.Join(backup, name)); err != nil {
				return err
			}
			note = ", yours is in " + filepath.Join(backup, name)
		}
		if _, err := git(dir, "checkout", "--", name); err != nil {
			return err
		}
		fmt.Fprintf(out, "  ✓ %s%s\n", name, note)
	}

	fmt.Fprintf(out, "%s is now a clone of %s\n", dir, url)
	if len(skipped) > 0 {
		fmt.Fprintf(out, "skipped: %s; see how they differ from the repo with: git -C %s status\n",
			strings.Join(skipped, ", "), dir)
	}
	return nil
}

// ask asks whether to overwrite name, until it gets an answer.
func ask(in *bufio.Reader, out io.Writer, name string) (bool, error) {
	for {
		fmt.Fprintf(out, "  %s already exists: [o]verwrite or [s]kip? ", name)
		line, err := in.ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "o", "overwrite":
			return true, nil
		case "s", "skip":
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("no answer for %s", name)
		}
	}
}

var githubHTTPS = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+?)(\.git)?/?$`)

// sshURL is the SSH address of a GitHub HTTPS url, or "" for other urls.
// Cloning over HTTPS needs no login; pushing over SSH works once a key is set
// up.
func sshURL(url string) string {
	m := githubHTTPS.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	return "git@github.com:" + m[1] + "/" + m[2] + ".git"
}

// git runs git, in dir unless it is "", and returns its trimmed output.
func git(dir string, args ...string) (string, error) {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

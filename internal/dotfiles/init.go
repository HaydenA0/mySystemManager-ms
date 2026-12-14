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

// RepoURL turns the repo given to ms init into a url: owner/repo is a GitHub
// repo, cloned over HTTPS; anything else is used as it is.
func RepoURL(repo string) (string, error) {
	switch {
	case strings.Contains(repo, "://"), strings.HasPrefix(repo, "git@"),
		strings.HasPrefix(repo, "/"), strings.HasPrefix(repo, "."):
		return repo, nil
	case ownerRepo.MatchString(repo):
		return "https://github.com/" + strings.TrimSuffix(repo, ".git") + ".git", nil
	}
	return "", fmt.Errorf("%q is not a repo: want owner/repo, like HaydenA0/dotfiles", repo)
}

var ownerRepo = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// Init makes dir a clone of repo (see RepoURL), asking for it on in when it
// is "". git is installed first if it is missing. The repo is cloned without
// its files, its .git is moved into dir, then each top-level folder or file of
// the repo is put in place. One that already exists in dir is overwritten or
// skipped, as answered on in; an overwritten one is first moved to a backup
// folder next to dir. A skipped one is left as it is, so git shows how it
// differs.
func Init(repo, dir string, in io.Reader, out io.Writer) error {
	if err := ensureGit(out); err != nil {
		return err
	}
	answers := bufio.NewReader(in)
	var url string
	for {
		r := repo
		if r == "" {
			fmt.Fprint(out, "dotfiles repo on GitHub (owner/repo): ")
			line, err := answers.ReadString('\n')
			if r = strings.TrimSpace(line); r == "" && err != nil {
				return errors.New("no repo given")
			}
			if r == "" {
				continue
			}
		}
		var err error
		url, err = RepoURL(r)
		if err == nil {
			var done bool
			if done, err = alreadyCloned(url, dir, out); done || err != nil {
				return err
			}
			err = reachable(url)
		}
		if err == nil {
			break
		}
		if repo != "" {
			return err
		}
		fmt.Fprintln(out, err) // asked: ask again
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

// alreadyCloned reports whether dir is already a clone of url, and fails if it
// is a clone of something else.
func alreadyCloned(url, dir string, out io.Writer) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false, nil
	}
	origin, _ := git(dir, "remote", "get-url", "origin")
	if origin == url || origin == sshURL(url) {
		fmt.Fprintf(out, "%s is already a clone of %s\n", dir, url)
		return true, nil
	}
	return false, fmt.Errorf("%s is already a git repo (origin %q)", dir, origin)
}

// installGit installs git with pacman; tests replace it.
var installGit = func(out io.Writer) error {
	c := exec.Command("sudo", "pacman", "-S", "--needed", "--noconfirm", "git")
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, out, out
	return c.Run()
}

// ensureGit installs git if it is missing: on a new machine, it usually is.
func ensureGit(out io.Writer) error {
	if _, err := exec.LookPath("git"); err == nil {
		return nil
	}
	fmt.Fprintln(out, "git is missing; installing it with: sudo pacman -S git")
	if err := installGit(out); err != nil {
		return fmt.Errorf("installing git: %w", err)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git is still missing after installing it")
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

// reachable checks that url is a repo git can read, with a clear message if
// not, instead of git's.
func reachable(url string) error {
	out, err := command("", "ls-remote", url, "HEAD").CombinedOutput()
	msg := string(out)
	switch {
	case err == nil && strings.TrimSpace(msg) == "":
		return fmt.Errorf("the repo %s is empty", url)
	case err == nil:
		return nil
	case strings.Contains(msg, "Could not resolve host"), strings.Contains(msg, "Failed to connect"),
		strings.Contains(msg, "Network is unreachable"):
		return fmt.Errorf("can't reach %s: check the network", url)
	// GitHub asks for a login for a repo that doesn't exist, as for a
	// private one; with prompts off, that is "could not read Username"
	case strings.Contains(msg, "not found"), strings.Contains(msg, "could not read Username"),
		strings.Contains(msg, "Authentication failed"), strings.Contains(msg, "does not appear to be a git repository"):
		return fmt.Errorf("no repo at %s: check the name (or it is private)", url)
	}
	return fmt.Errorf("can't read %s:\n%s", url, strings.TrimSpace(msg))
}

// command is git with args, in dir unless it is "", never asking for a login.
func command(dir string, args ...string) *exec.Cmd {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return c
}

// git runs git, in dir unless it is "", and returns its trimmed output.
func git(dir string, args ...string) (string, error) {
	out, err := command(dir, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

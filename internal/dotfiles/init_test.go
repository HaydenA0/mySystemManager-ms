package dotfiles

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo makes a git repo with nvim/init.lua, sway/config and .gitignore, and
// returns its path, usable as a clone url.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "nvim/init.lua", "repo nvim")
	write(t, dir, "sway/config", "repo sway")
	write(t, dir, ".gitignore", "*.log\n")
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "dotfiles"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// answers is an Ask that writes each question to out and answers with the
// next line of s, then "no answer".
func answers(out io.Writer, s string) Ask {
	lines := strings.Split(s, "\n")
	return func(question, hint string) (string, error) {
		fmt.Fprintf(out, "%s %s ", question, hint)
		if len(lines) <= 1 && (len(lines) == 0 || lines[0] == "") {
			return "", errors.New("no answer")
		}
		answer := lines[0]
		lines = lines[1:]
		return strings.TrimSpace(answer), nil
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInitSkipKeepsYoursAndGitShowsIt(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	write(t, config, "sway/config", "my sway")
	write(t, config, "other/file", "not in the repo")

	var out strings.Builder
	if err := Init(url, config, answers(&out, "s\n"), &out, nil); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := read(t, filepath.Join(config, "nvim/init.lua")); got != "repo nvim" {
		t.Errorf("nvim not put in place: %q", got)
	}
	if got := read(t, filepath.Join(config, "sway/config")); got != "my sway" {
		t.Errorf("skipped sway was changed: %q", got)
	}
	if got := read(t, filepath.Join(config, "other/file")); got != "not in the repo" {
		t.Errorf("folder not in the repo was changed: %q", got)
	}
	status, err := git(config, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	// only the skipped folder differs (the first space is trimmed by git());
	// other/ is simply untracked
	if want := "M sway/config\n?? other/"; status != want {
		t.Errorf("git status:\n%s\nwant:\n%s", status, want)
	}
	if !strings.Contains(out.String(), "skipped: sway") {
		t.Errorf("output doesn't list skipped:\n%s", out.String())
	}
}

func TestInitOverwriteBacksUpYours(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	write(t, config, "sway/config", "my sway")
	write(t, config, ".gitignore", "mine")

	// .gitignore comes first; "x" is not an answer and it is asked again
	var out strings.Builder
	if err := Init(url, config, answers(&out, "x\no\noverwrite\n"), &out, nil); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := read(t, filepath.Join(config, "sway/config")); got != "repo sway" {
		t.Errorf("sway not overwritten: %q", got)
	}
	backups, _ := filepath.Glob(config + ".ms-backup-*")
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	if got := read(t, filepath.Join(backups[0], "sway/config")); got != "my sway" {
		t.Errorf("backup of sway: %q", got)
	}
	if got := read(t, filepath.Join(backups[0], ".gitignore")); got != "mine" {
		t.Errorf("backup of .gitignore: %q", got)
	}
	if status, _ := git(config, "status", "--porcelain"); status != "" {
		t.Errorf("git status not clean:\n%s", status)
	}
	if n := strings.Count(out.String(), ".gitignore already exists"); n != 2 {
		t.Errorf("asked about .gitignore %d times, want 2:\n%s", n, out.String())
	}
}

func TestInitIntoMissingFolder(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	if err := Init(url, config, answers(io.Discard, ""), &strings.Builder{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(config, "sway/config")); got != "repo sway" {
		t.Errorf("got %q", got)
	}
	// the temporary clone is gone
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(config), ".ms-init-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestInitAgain(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	if err := Init(url, config, answers(io.Discard, ""), &strings.Builder{}, nil); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Init(url, config, answers(&out, ""), &out, nil); err != nil || !strings.Contains(out.String(), "already a clone") {
		t.Errorf("same repo again: %v\n%s", err, out.String())
	}
	if err := Init(repo(t), config, answers(&out, ""), &out, nil); err == nil || !strings.Contains(err.Error(), "already a git repo") {
		t.Errorf("other repo: got %v", err)
	}
}

func TestInitNoAnswer(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	write(t, config, "sway/config", "my sway")
	err := Init(url, config, answers(io.Discard, ""), &strings.Builder{}, nil)
	if err == nil || !strings.Contains(err.Error(), "sway: no answer") {
		t.Fatalf("got %v", err)
	}
	if got := read(t, filepath.Join(config, "sway/config")); got != "my sway" {
		t.Errorf("sway changed without an answer: %q", got)
	}
}

func TestSSHURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/HaydenA0/MyDotFiles.git": "git@github.com:HaydenA0/MyDotFiles.git",
		"https://github.com/HaydenA0/MyDotFiles":     "git@github.com:HaydenA0/MyDotFiles.git",
		"https://github.com/HaydenA0/MyDotFiles/":    "git@github.com:HaydenA0/MyDotFiles.git",
		"git@github.com:HaydenA0/MyDotFiles.git":     "",
		"https://gitlab.com/someone/dots.git":        "",
	} {
		if got := SSHURL(url); got != want {
			t.Errorf("%s: got %q, want %q", url, got, want)
		}
	}
}

func TestRepoURL(t *testing.T) {
	for repo, want := range map[string]string{
		"HaydenA0/dotfiles":                    "https://github.com/HaydenA0/dotfiles.git",
		"HaydenA0/dotfiles.git":                "https://github.com/HaydenA0/dotfiles.git",
		"https://github.com/HaydenA0/dotfiles": "https://github.com/HaydenA0/dotfiles",
		"git@github.com:HaydenA0/dotfiles.git": "git@github.com:HaydenA0/dotfiles.git",
		"/srv/dotfiles":                        "/srv/dotfiles",
		"dotfiles":                             "",
		"a/b/c":                                "",
	} {
		got, err := RepoURL(repo)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("%s: got %q, %v; want %q", repo, got, err, want)
		}
	}
}

func TestInitChecksTheRepoFirst(t *testing.T) {
	config := filepath.Join(t.TempDir(), ".config")
	missing := filepath.Join(t.TempDir(), "nope")
	err := Init(missing, config, answers(io.Discard, ""), &strings.Builder{}, nil)
	if err == nil || !strings.Contains(err.Error(), "no repo at") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(config); err == nil {
		t.Error("created the config folder for a repo that doesn't exist")
	}
}

func TestInitAsksForTheRepo(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	missing := filepath.Join(t.TempDir(), "nope")
	// empty, not owner/repo, not reachable: asked again each time
	typed := "\nnope\n" + missing + "\n" + url + "\n"
	var out strings.Builder
	if err := Init("", config, answers(&out, typed), &out, nil); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if n := strings.Count(out.String(), "(owner/repo) "); n != 4 {
		t.Errorf("asked %d times, want 4:\n%s", n, out.String())
	}
	for _, want := range []string{`"nope" is not a repo`, "no repo at " + missing} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if got := read(t, filepath.Join(config, "sway/config")); got != "repo sway" {
		t.Errorf("got %q", got)
	}
	if err := Init("", t.TempDir(), answers(io.Discard, ""), &strings.Builder{}, nil); err == nil || err.Error() != "no answer" {
		t.Errorf("no answer: got %v", err)
	}
}

func TestInitInstallsMissingGit(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	installed := false
	installGit := func() error {
		installed = true
		return os.Symlink(realGit, filepath.Join(bin, "git"))
	}

	var out strings.Builder
	if err := Init(repo2(t, realGit), filepath.Join(t.TempDir(), ".config"), answers(&out, ""), &out, installGit); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !installed || !strings.Contains(out.String(), "git is missing, installing it") {
		t.Errorf("installed %v:\n%s", installed, out.String())
	}
}

// repo2 is repo, made with git at an absolute path, for when PATH has no git.
func repo2(t *testing.T, git string) string {
	t.Helper()
	path := os.Getenv("PATH")
	t.Setenv("PATH", filepath.Dir(git)+":"+path)
	defer t.Setenv("PATH", path)
	return repo(t)
}

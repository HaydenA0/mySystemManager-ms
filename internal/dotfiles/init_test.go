package dotfiles

import (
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
	if err := Init(url, config, strings.NewReader("s\n"), &out); err != nil {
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
	if err := Init(url, config, strings.NewReader("x\no\noverwrite\n"), &out); err != nil {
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
	if err := Init(url, config, strings.NewReader(""), &strings.Builder{}); err != nil {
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
	if err := Init(url, config, strings.NewReader(""), &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Init(url, config, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), "already a clone") {
		t.Errorf("same repo again: %v\n%s", err, out.String())
	}
	if err := Init(repo(t), config, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "already a git repo") {
		t.Errorf("other repo: got %v", err)
	}
}

func TestInitNoAnswer(t *testing.T) {
	url := repo(t)
	config := filepath.Join(t.TempDir(), ".config")
	write(t, config, "sway/config", "my sway")
	err := Init(url, config, strings.NewReader(""), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "no answer for sway") {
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
		if got := sshURL(url); got != want {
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
	err := Init(missing, config, strings.NewReader(""), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "no repo at") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(config); err == nil {
		t.Error("created the config folder for a repo that doesn't exist")
	}
}

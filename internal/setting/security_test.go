package setting

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/genai-io/san/internal/tool/perm"
)

func TestFilePermissionsFollowSensitiveSymlinks(t *testing.T) {
	dir := t.TempDir()
	git := filepath.Join(dir, ".git")
	if err := os.Mkdir(git, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(git, "config")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "ordinary.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	dirLink := filepath.Join(dir, "ordinary-dir")
	if err := os.Symlink(git, dirLink); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "new-link")
	if err := os.Symlink(filepath.Join(git, "missing-file"), dangling); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(git, "inner")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	innerLink := filepath.Join(dir, "inner-link")
	if err := os.Symlink(inner, innerLink); err != nil {
		t.Fatal(err)
	}
	traversal := innerLink + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "new-file"
	d := NewData()
	s := &SessionPermissions{Mode: ModeAutoAccept, WorkingDirectories: []string{dir}}
	for _, tool := range []string{"Write", "Edit"} {
		for _, path := range []string{target, link, dangling, traversal, filepath.Join(dirLink, "new-dir", "new-file")} {
			args := map[string]any{"file_path": path}
			if tool == "Edit" {
				args = editArgs(path)
			}
			decision := d.HasPermissionToUseTool(tool, args, s)
			if decision.Behavior != perm.Prompt || decision.Judgeable {
				t.Errorf("%s(%s) = %+v, want human confirmation", tool, path, decision)
			}
		}
	}
	// A sensitive name remains sensitive even when it links to a harmless target.
	startup := filepath.Join(dir, ".zshrc")
	if err := os.Symlink(filepath.Join(dir, "missing"), startup); err != nil {
		t.Fatal(err)
	}
	if isSensitivePath(startup) == "" {
		t.Fatal("sensitive original name was ignored")
	}
}

func TestEditDenyUsesPayloadTarget(t *testing.T) {
	d := NewData()
	d.Permissions.Deny = []string{"Edit(**/.env)"}
	s := &SessionPermissions{Mode: ModeAutoAccept}
	args := map[string]any{"payload": "*** SM:EDIT /repo/.env\n*** SM:FIND\nold\n*** SM:PUT\nnew"}
	if got := d.HasPermissionToUseTool("Edit", args, s); got.Behavior != perm.Reject {
		t.Fatalf("Edit deny = %+v, want Reject", got)
	}
}

// The classifier is oh-my-pi's: a command is read-only unless it matches a
// destructive pattern. Everything else runs without a prompt, including code
// runners and redirections written in a form the patterns do not name.
func TestIsReadOnlyBashCommand(t *testing.T) {
	readOnly := []string{
		"rg -n pattern ./src",
		"rg --ignore-case TODO | head -50",
		"grep -rn foo internal",
		"find . -name '*.go' -mtime -1",
		"fd -e go tool",
		"ls -la internal/tool",
		"cat go.mod | wc -l",
		"head -100 README.md",
		"tree -L 2 internal",
		"cd internal && rg -l Register",
		"git status",
		"git log --oneline -20",
		"git diff --stat && git status",
		"git show --stat HEAD",
		"git ls-files",
		"which rg",
		"stat -f%z go.sum",
		"echo hi",
		"sha256sum go.sum",
		"base64 -d secrets.b64",
		// Fail-open: nothing names these as destructive, so they are reads.
		"mytool --help",
		"npm ls",
		"npm --version",
		"node --version",
		"python3 -V",
		"python -c 'print(1)'",
		"gofmt -w x.go",
		"sed -i s/a/b/ file.go",
		"make",
		"go build ./...",
		"cargo build",
		"npm run build",
		"docker ps",
		"gh pr list",
		"xargs ls",
		"awk 'BEGIN{system(\"id\")}'",
		"echo $HOME",
		"echo \"${PATH}\"",
		"eval ls",
		"cat `which rg`",
		"rg $(cat cmds.txt)",
		// Redirects that write nothing stay reads.
		"echo hi 2>&1",
		"cat x 2>/dev/null",
		// Quoted text is data handed to the command, not shell syntax.
		`rg -n "func truncateShellOutput|maxShell|truncate" internal/tool/fs`,
		`grep -rn "rm cp mv" docs`,
		`git log --grep "truncate"`,
		`echo "x > y"`,
	}
	for _, cmd := range readOnly {
		if !IsReadOnlyBashCommand(cmd) {
			t.Errorf("IsReadOnlyBashCommand(%q) = false, want true", cmd)
		}
	}

	notReadOnly := []string{
		"rm -rf /tmp/x",
		"rmdir x",
		"mv a b",
		"cp a b",
		"mkdir out",
		"touch f",
		"chmod 777 f",
		"chown user f",
		"chgrp group f",
		"ln -s a b",
		"tee out.txt",
		"truncate -s 0 f",
		"dd if=/dev/zero of=/dev/sda",
		"shred f",
		// Any ">" that is not "<>" or ">>" and targets a real file.
		"ls > files.txt",
		"cat foo 2>errors.log",
		"echo hi >> log",
		"npm install",
		"npm ci",
		"yarn add left-pad",
		"pnpm install",
		"pip install x",
		"apt-get install x",
		"brew install x",
		"git add .",
		"git commit -m msg",
		"git push origin main",
		"git pull",
		"git merge main",
		"git rebase main",
		"git reset --hard",
		"git checkout -b feat",
		"git branch -d old",
		"git branch -D old",
		"git stash",
		"git cherry-pick HEAD~1",
		"git revert HEAD",
		"git tag v1",
		"git init",
		"git clone url",
		"sudo ls",
		"su -",
		"kill 1",
		"pkill rg",
		"killall node",
		"reboot",
		"shutdown now",
		"systemctl restart nginx",
		"service nginx start",
		"vim x",
		"nano x",
		"emacs x",
		"code .",
		"subl x",
		// Quoting does not make an executed operand inert.
		`sh -c "rm -rf /tmp/x"`,
		`bash -c 'git commit -m x'`,
		`timeout 5 sh -c 'rm -rf /tmp/x'`,
		`ssh host "rm -rf /"`,
		`python3 -c 'import os; os.system("rm -rf /tmp/x")'`,
		`xargs rm -rf`,
		`find . -exec rm -rf {} \;`,
	}
	for _, cmd := range notReadOnly {
		if IsReadOnlyBashCommand(cmd) {
			t.Errorf("IsReadOnlyBashCommand(%q) = true, want false", cmd)
		}
	}
}

// A command substitution runs even when it sits inside double quotes.
func TestIsReadOnlyBashCommandKeepsQuotedSubstitutions(t *testing.T) {
	if IsReadOnlyBashCommand(`echo "$(rm -rf /tmp/x)"`) {
		t.Error("a quoted command substitution was treated as data")
	}
	if !IsReadOnlyBashCommand(`echo "$(cat go.mod | wc -l)"`) {
		t.Error("a quoted read-only substitution was treated as destructive")
	}
}

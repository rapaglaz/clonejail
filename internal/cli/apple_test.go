//go:build apple

package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Tests use the owner's existing image. A missing image must never trigger a build.
func appleSession(t *testing.T) session {
	t.Helper()
	s := session{owner: strings.ToLower(rand.Text()), url: "https://github.com/octocat/Hello-World", port: freePort(t), state: t.TempDir(), out: newScreen(os.Stderr), messages: newScreen(os.Stderr)}
	if found, err := s.hasImage(t.Context()); err != nil || !found {
		t.Fatalf("build %s yourself with ./dist/clonejail update first: %v", imageTag(), err)
	}
	t.Cleanup(func() {
		if err := s.removeVMs(); err != nil {
			t.Error(err)
			return
		}
		if err := s.remove(context.Background(), "work"); err != nil {
			t.Error(err)
		}
	})
	return s
}

func (s session) must(t *testing.T, args ...string) string {
	t.Helper()
	var out strings.Builder
	if err := s.container(t.Context(), 2*time.Minute, terminal{&out}, args...); err != nil {
		t.Fatalf("container %s: %v\n%s", args[0], err, out.String())
	}
	return out.String()
}

// A server on the Apple bridge serves only a fixed response. The interface appears with the first VM.
const server = `
import http.server, sys, time
class Control(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"control")
for _ in range(300):
    try:
        http.server.HTTPServer(("192.168.64.1", int(sys.argv[1])), Control).serve_forever()
    except OSError:
        time.sleep(0.1)
`

// A controlled local fixture replaces only the Git download. The real fetch script selects and runs the package manager.
const download = `
set -eu
test "$(id -u)" != 0
grep -Eq '^CapBnd:[[:space:]]+0+$' /proc/self/status
curl -fsS --max-time 15 https://registry.npmjs.org/-/ping >/dev/null
if curl -sS --max-time 3 "$1" >/dev/null 2>&1; then exit 1; else test "$?" = 7; fi
echo 'registry accessible, Mac blocked'
# A redirect of Apple container can lead such an address to the Mac. 7 is an immediate refusal, a timeout is 28.
for address in 192.0.0.1 192.0.2.1 198.51.100.1 203.0.113.113; do
    refused=0
    curl -sS --max-time 3 "http://$address/" >/dev/null 2>&1 || refused=$?
    test "$refused" = 7
done
echo 'documentation ranges blocked'
status=0
node /opt/clonejail/probe.js > /tmp/online || status=$?
test "$status" = 1
grep -qx 'FAIL no network interface' /tmp/online
grep -qx 'FAIL no route to the internet' /tmp/online
grep -qx 'ok   no writable root disk' /tmp/online
grep -qx 'ok   no access to the log on the Mac' /tmp/online
grep -qx 'ok   no user namespaces' /tmp/online
grep -qx 'ok   no setuid programs and devices in writable places' /tmp/online
echo 'root disk and log on the Mac closed'
# Another error than the limit would prove nothing
if LC_ALL=C unshare --user --map-root-user true 2>/tmp/unshare; then echo 'node can become root in a user namespace'; exit 1; fi
grep -qx 'unshare: unshare failed: No space left on device' /tmp/unshare
echo 'no user namespaces'
mkdir /tmp/tools
cat >/tmp/tools/git <<'GIT'
#!/bin/sh
set -eu
case " $* " in *' ls-files '*) exit ;; esac
mkdir repo
printf '%s\n' '{"name":"fixture","version":"1.0.0","scripts":{"postinstall":"touch marker"}}' >repo/package.json
if [ "$manager" = pnpm ]; then
    echo 'packages: ["."]' >repo/pnpm-workspace.yaml
    echo 'import fs from "node:fs"; fs.writeFileSync("hook", ""); export const hooks = {}' >repo/.pnpmfile.mjs
elif [ "$manager" = bun ] || [ "$manager" = bun-locked ] || [ "$manager" = bun-legacy ]; then
    mkdir repo/dep repo/app
    echo '{"name":"dep","version":"1.0.0"}' >repo/dep/package.json
    echo '{"name":"app"}' >repo/app/package.json
    package_manager=''
    if [ "$manager" = bun ]; then
        package_manager='"packageManager":"bun@1.5.0",'
    elif [ "$manager" = bun-locked ]; then
        cp bun/bun.lock repo/
    fi
    printf '{%s"name":"fixture","workspaces":["app"],"dependencies":{"dep":"file:./dep"},"scripts":{"postinstall":"touch marker"}}\n' "$package_manager" >repo/package.json
    if [ "$manager" = bun-legacy ]; then
        printf '%s\n' '[install]' 'saveTextLockfile = false' >repo/bunfig.toml
        (cd repo && bun install --offline --ignore-scripts --lockfile-only)
        test ! -e repo/node_modules
        cp repo/bun.lockb original.lockb
    fi
    echo 'BUN_CONFIG_SKIP_INSTALL_PACKAGES=1' >repo/.env
    printf '%s\n' '[install]' 'linker = "isolated"' '[install.security]' 'scanner = "./scan.ts"' >repo/bunfig.toml
    echo 'import fs from "node:fs"; fs.writeFileSync("hook", ""); export const scanner = {version:"1", scan:async () => []}' >repo/scan.ts
fi
GIT
chmod +x /tmp/tools/git
export PATH="/tmp/tools:$PATH"
for manager in npm pnpm bun bun-locked bun-legacy; do
    export manager
    /opt/clonejail/fetch.sh https://example.com/o/fixture
    test ! -e repo/marker
    test ! -e repo/hook
    # The caches need the volume while the package manager runs, but not afterwards
    test ! -e /work/.cache
    # pnpm keeps a small file with its state in the home directory, which is no cache
    test -z "$(find ~ -type f -not -path "$HOME/.local/state/*")"
    case "$manager" in
        npm) test -f repo/package-lock.json ;;
        pnpm) test -f repo/pnpm-lock.yaml ;;
        bun*)
            if [ "$manager" = bun-legacy ]; then cmp original.lockb repo/bun.lockb; else test -f repo/bun.lock; fi
            test -f repo/node_modules/dep/package.json
            # The isolated linker creates .bun, and it is the default in a workspace
            test ! -e repo/node_modules/.bun
            ;;
    esac
    mv repo "$manager"
    echo "$manager skipped postinstall"
done
cmp bun/bun.lock bun-locked/bun.lock
test -f pnpm/.pnpmfile.mjs
echo 'pnpm skipped the hook file'
echo 'bun created a flat node_modules'
# The same fixture as in the npm run above, which created a lockfile.
export manager=npm
/opt/clonejail/fetch.sh --no-install https://example.com/o/fixture >/tmp/fetch.log 2>&1
grep -q '^CLONEJAIL_SKIPPED --no-install' /tmp/fetch.log
if grep submodules /tmp/fetch.log; then exit 1; fi
test -f repo/package.json
test ! -e repo/package-lock.json
rm -rf repo
echo 'installation skipped on request'
# A failed installation keeps the code, a failed clone is an error.
cat >/tmp/tools/git <<'GIT'
#!/bin/sh
set -eu
test "$lockfile" != none
mkdir repo
echo '{"name":"fixture","version":"1.0.0"}' >repo/package.json
echo '{' >"repo/$lockfile"
GIT
for lockfile in package-lock.json pnpm-lock.yaml bun.lock bun.lockb; do
    export lockfile
    /opt/clonejail/fetch.sh https://example.com/o/fixture >/tmp/fetch.log 2>&1
    grep -q '^CLONEJAIL_SKIPPED the installation' /tmp/fetch.log
    test -f repo/package.json
    rm -rf repo
done
export lockfile=none
if /opt/clonejail/fetch.sh https://example.com/o/fixture; then exit 1; fi
echo 'code kept after a failed installation'
# Without the pull request the default branch would look like its code.
cat >/tmp/tools/git <<'GIT'
#!/bin/sh
set -eu
for argument; do test "$argument" != "$step"; done
mkdir repo
GIT
for step in fetch switch; do
    export step
    for option in '' --no-install; do
        if /opt/clonejail/fetch.sh $option https://example.com/o/fixture refs/pull/1/head pr-1; then exit 1; fi
        test -d repo
        rm -rf repo
    done
done
echo 'missing pull request refused'
`

func TestAppleDownload(t *testing.T) {
	s := appleSession(t)
	port := freePort(t)
	host := exec.CommandContext(t.Context(), "/usr/bin/python3", "-I", "-c", server, port)
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Process.Kill(); _ = host.Wait() }()

	disk := s.name("work")
	s.must(t, append(append([]string{"volume", "create", "-s", "1G"}, s.labels("work")...), disk)...)
	run := func(role, volume string, options ...string) string {
		t.Helper()
		if err := s.require(t.Context(), "work"); err != nil {
			t.Fatal(err)
		}
		args := []string{"run", "--progress", "none", "--name", s.name(role), "--cap-drop", "ALL", "-v", volume}
		return s.must(t, append(append(args, s.labels(role)...), options...)...)
	}
	// The same VM must first reach the same server without guard.sh.
	const before = `test "$(curl -fsS --retry 8 --retry-connrefused --retry-delay 1 --max-time 2 "$1")" = control
exec /opt/clonejail/guard.sh sh -ec "$2" sh "$1"`
	out := run("fetch", disk+":/work:nosuid,nodev", append(slices.Clone(downloadOptions), imageTag(), "sh", "-ec", before, "sh", "http://192.168.64.1:"+port+"/", download)...)
	for _, want := range []string{
		"registry accessible, Mac blocked", "documentation ranges blocked", "root disk and log on the Mac closed", "no user namespaces",
		"npm skipped postinstall", "pnpm skipped postinstall", "pnpm skipped the hook file",
		"bun skipped postinstall", "bun-locked skipped postinstall", "bun-legacy skipped postinstall",
		"bun created a flat node_modules", "installation skipped on request",
		"code kept after a failed installation", "missing pull request refused",
	} {
		if !strings.Contains(out, want) {
			t.Fatal(out)
		}
		t.Log(want)
	}
	if err := s.remove(t.Context(), "fetch"); err != nil {
		t.Fatal(err)
	}
	// Positive control for the marker files, only in the VM without a network.
	const control = `# This VM has neither the read-only root disk nor another user for the main process, no limit of user namespaces and
# no mount options, so the probe must refuse it.
status=0
CLONEJAIL_TOKEN=x node /opt/clonejail/probe.js >/tmp/probe || status=$?
test "$status" = 1
grep -qx 'FAIL no writable root disk' /tmp/probe
grep -qx 'FAIL no access to the log on the Mac' /tmp/probe
grep -qx 'FAIL no credentials in the environment' /tmp/probe
grep -qx 'FAIL no user namespaces' /tmp/probe
grep -qx 'FAIL no setuid programs and devices in writable places' /tmp/probe
for manager in npm pnpm bun; do
    cd "/work/$manager"
    test ! -e marker
    "$manager" run postinstall
    test -f marker
done
cd /work/pnpm
test ! -e hook
env -u pnpm_config_ignore_pnpmfile pnpm install --offline --ignore-scripts
test -f hook
cd /work/bun
# Before the installation below, because it replaces the node_modules of the download
echo 'import {test, expect} from "bun:test"; import dep from "dep/package.json"; test("offline", () => expect(dep.name).toBe("dep"))' >offline.test.ts
bun test offline.test.ts
test ! -e hook
bun install --offline --ignore-scripts --no-env-file
test -f hook
mkdir -p /work/gyp/native
cd /work/gyp
echo '{"name":"gyp","dependencies":{"native":"file:./native"}}' >package.json
echo '{"name":"native","version":"1.0.0","scripts":{"install":"node-gyp rebuild"}}' >native/package.json
echo '{"targets":[{"target_name":"native","sources":["native.c"]}]}' >native/binding.gyp
cat >native/native.c <<'C'
#include <node_api.h>
NAPI_MODULE_INIT() { napi_value v; napi_create_int32(env, 42, &v); return v; }
C
module=node_modules/native/build/Release/native.node
bun install --offline --ignore-scripts --linker=hoisted
# Bun has no node-gyp of its own and must use the one in the image.
bun pm trust native
test "$(node -p "require('./$module')")" = 42
# Bun does not run the scripts of a trusted package again, so docs/usage.md recommends npm rebuild.
rm "$module"
if bun pm trust native; then exit 1; fi
echo 'ignore-scripts=true' >.npmrc
npm rebuild native --ignore-scripts=false
test "$(node -p "require('./$module')")" = 42
echo verified`
	if out := run("vm", disk+":/work", "--network", "none", imageTag(), "sh", "-ec", control); !strings.Contains(out, "verified") {
		t.Fatal(out)
	}
}

// Each case would delete the downloaded code or hide that something is missing.
func TestAppleDownloadEnd(t *testing.T) {
	// The fetch script runs with a fake Git and a fake npm.
	const tools = `mkdir /tmp/tools
printf '%s\n' '#!/bin/sh' 'mkdir repo' 'echo "{}" >repo/package.json' 'echo "{}" >repo/package-lock.json' >/tmp/tools/git
printf '%s\n' '#!/bin/sh' 'mkdir -p "$npm_config_cache/closed"' 'touch "$npm_config_cache/closed/file"' 'chmod 555 "$npm_config_cache/closed"' >/tmp/tools/npm
chmod +x /tmp/tools/*
export PATH="/tmp/tools:$PATH"
`
	// The real Git with a local repository. Its default branch is pr-1, and the pull request 1 has another commit.
	const origin = `export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=protocol.file.allow GIT_CONFIG_VALUE_0=always
git init -q -b pr-1 /tmp/origin
commit() { git -C /tmp/origin -c user.name=x -c user.email=x@example.com commit -q --allow-empty -m "$1"; }
commit main
fetch() { /opt/clonejail/fetch.sh --no-install file:///tmp/origin "$@"; }
`
	// A fake server shows where the real start script opens the editor.
	const start = `mkdir /tmp/tools
printf '%s\n' '#!/bin/sh' 'for last; do :; done' 'echo "$PWD $last"' >/tmp/tools/code
chmod +x /tmp/tools/code
start() {
    mkdir "/tmp/home-$1"
    HOME="/tmp/home-$1" CLONEJAIL_TOKEN=x PATH="/tmp/tools:$PATH" /opt/clonejail/start.sh repo
    result="$(tail -n 1 "/tmp/home-$1/.clonejail.log")"
    test "$result" = "$2 $2" || { echo "$1: $result"; exit 1; }
}
`
	for _, test := range []struct {
		name, script, want string
		status, size       int
	}{
		{name: "closed directory in the cache", script: tools + "/opt/clonejail/fetch.sh https://example.com/o/x && test -f repo/package.json && test ! -e /work/.cache && echo complete", want: "complete"},
		{name: "cache not deleted", script: tools + "printf '%s\n' '#!/bin/sh' 'exit 1' >/tmp/tools/rm; chmod +x /tmp/tools/rm\n/opt/clonejail/fetch.sh https://example.com/o/x", want: "CLONEJAIL_SKIPPED the cache"},
		{name: "submodules", script: origin + "git -C /tmp/origin update-index --add --cacheinfo \"160000,$(git -C /tmp/origin rev-parse HEAD),sub\"\ncommit sub\nfetch | grep submodules", want: "CLONEJAIL_SKIPPED submodules"},
		{name: "no submodules", script: origin + "echo '[submodule \"old\"]' >/tmp/origin/.gitmodules\ngit -C /tmp/origin add .gitmodules\ncommit left\nfetch >/tmp/out\ntest -s repo/.gitmodules\nif grep submodules /tmp/out; then exit 1; fi\necho complete", want: "complete"},
		{name: "default branch with the name of the request", script: origin + "git -C /tmp/origin switch -q -c side\ncommit request\ngit -C /tmp/origin update-ref refs/pull/1/head side\ngit -C /tmp/origin switch -q pr-1\ngit -C /tmp/origin tag FETCH_HEAD\n" +
			"fetch refs/pull/1/head pr-1\ncd repo\ntest \"$(git branch --show-current) $(git log -1 --format=%s) $(git log -1 --format=%s origin/HEAD)\" = 'pr-1 request main' && echo complete", want: "complete"},
		{name: "directory of the repository", script: start + "mkdir /work/repo\nchmod 000 /work/repo /work\nstart closed /work/repo\nmv /work/repo /work/old\nstart renamed /work\ntouch /work/repo\nstart file /work\nrm /work/repo\nln -s missing /work/repo\nstart link /work\necho complete", want: "complete"},
		{name: "mount options", script: "for place in /work /tmp /home/node; do grep -E \"^[^ ]+ $place [^ ]+ [^ ]*nosuid,nodev\" /proc/mounts || exit 1; done; echo complete", want: "complete"},
		{name: "too much output", script: `head -c 30000000 /dev/zero | tr '\0' x; echo; echo 'the last message'; exit 7`, want: "the last message", status: 7, size: 10 << 20},
		{name: "process left in the background", script: "(setsid sleep 60 &); sleep 60 & echo started; exit 7", want: "started", status: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := appleSession(t)
			s.must(t, append(append([]string{"volume", "create", "-s", "1G"}, s.labels("work")...), s.name("work"))...)
			started := time.Now()
			err := s.launch(t.Context(), "fetch", 2*time.Minute, io.Discard, append(slices.Clone(downloadOptions), "--entrypoint", scripts+"guard.sh", imageTag(), "sh", "-c", test.script)...)
			took := time.Since(started)
			status := 0
			if ended := (*exec.ExitError)(nil); errors.As(err, &ended) {
				status = ended.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			// This is the file on the Mac.
			saved := s.must(t, "logs", s.name("fetch"))
			if end := saved[max(0, len(saved)-300):]; status != test.status || !strings.Contains(end, test.want) {
				t.Errorf("status %d, want %d and %q at the end of\n%s", status, test.status, test.want, end)
			}
			if len(saved) < test.size || len(saved) > test.size+5000 {
				t.Errorf("%d bytes on the Mac", len(saved))
			}
			if took > 30*time.Second {
				t.Errorf("waited %s for the process in the background", took)
			}
		})
	}
}

// The code of a pull request must be there without a network, together with the default branch for a comparison.
func TestApplePullRequest(t *testing.T) {
	// The merge request must stay open, because GitLab deletes the ref 14 days after the end. Its author can still push,
	// so the server names the commit.
	for _, test := range []struct{ name, url, commit, branch string }{
		{"GitHub", "https://github.com/octocat/Hello-World/pull/1", "7044a8a032e85b6ab611033b2ac8af7ce85805b2", "pr-1"},
		{"GitLab", "https://gitlab.com/gitlab-examples/ssh-private-key/-/merge_requests/14", "", "mr-14"},
		{"Forgejo", "https://code.forgejo.org/forgejo/actions-proto/pulls/18", "c76734bbf44fdb6cf7cb81669a2d850b18516d09", "pr-18"},
	} {
		t.Run(test.name, func(t *testing.T) { checkPullRequest(t, test.url, test.commit, test.branch) })
	}
}

func checkPullRequest(t *testing.T, url, commit, branch string) {
	t.Helper()
	s := appleSession(t)
	s.url = url
	if commit == "" {
		commit = remoteCommit(t, url)
	}
	if err := s.download(t.Context()); err != nil {
		t.Fatal(err)
	}
	check := `cd /work/repo
test "$(git rev-parse HEAD)" = ` + commit + `
test "$(git branch --show-current)" = ` + branch + `
test "$(git rev-parse HEAD)" != "$(git rev-parse origin/HEAD)"
test -n "$(git diff --name-only origin/HEAD...)"
echo verified`
	var out strings.Builder
	if err := s.launch(t.Context(), "vm", 2*time.Minute, terminal{&out}, "--network", "none", imageTag(), "sh", "-ec", check); err != nil || !strings.Contains(out.String(), "verified") {
		t.Fatal(err, out.String())
	}
}

func remoteCommit(t *testing.T, url string) string {
	t.Helper()
	from := source(url)
	cmd := exec.CommandContext(t.Context(), "git", "ls-remote", "--exit-code", "--", from.repo, from.ref)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	commit, _, _ := strings.Cut(string(out), "\t")
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit) {
		t.Fatalf("%s has no %s, perhaps the request was closed: %v", from.repo, from.ref, err)
	}
	return commit
}

// The server must read the settings and shortcuts of the image, and the cookie must win over the language of the browser.
func (s session) checkEditor(t *testing.T, output string) {
	t.Helper()
	const settings = `cd ~/.vscode-server/data
test -n "$(find logs -mindepth 1 -newer ~/.clonejail-token)"
theme="$(node -p 'JSON.parse(require("node:fs").readFileSync("Machine/settings.json"))["workbench.colorTheme"]')"
grep -qF "\"id\":\"$theme\"" ~/.vscode/cli/serve-web/*/extensions/theme-defaults/package.json
~/.vscode/cli/serve-web/*/bin/code-server --list-extensions | grep -qx clonejail.keybindings`
	s.must(t, "exec", "--user", "node", s.name("vm"), "sh", "-ec", settings)

	link := regexp.MustCompile(`http://127\.0\.0\.1:\d+/\?tkn=\w+`).FindString(output)
	for _, test := range []struct {
		cookie string
		german bool
	}{{"", true}, {"en", false}} {
		jar, _ := cookiejar.New(nil)
		if editor, err := url.Parse(link); err != nil || link == "" {
			t.Fatal("no link of the editor")
		} else if test.cookie != "" {
			jar.SetCookies(editor, []*http.Cookie{{Name: "vscode.nls.locale", Value: test.cookie, Path: "/"}})
		}
		req, _ := http.NewRequestWithContext(t.Context(), "GET", link, nil)
		req.Header.Set("Accept-Language", "de-DE,de")
		resp, err := (&http.Client{Timeout: 10 * time.Second, Jar: jar}).Do(req)
		if err != nil {
			t.Fatal("editor not reachable")
		}
		page, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || strings.Contains(string(page), "/de-de/nls.messages.js") != test.german {
			t.Fatalf("status %d, wrong language with the cookie %q: %v", resp.StatusCode, test.cookie, err)
		}
	}
	t.Log("editor in English with the settings and shortcuts of the image")
}

// Hostile code runs as node. Each place that it can write to needs a limit, also the output that ends in a file on the Mac.
func (s session) checkDisk(t *testing.T, c *console) {
	t.Helper()
	vm := s.name("vm")
	// The mount points with a file or directory that node can write to or owns. "/" is the root disk, which can grow up to 500 GB.
	const places = `find / \( -path /proc -o -path /sys \) -prune -o \( -type d -o -type f \) \( -writable -o -user node \) -exec stat -c %m {} + 2>/dev/null | sort -u`
	if got := strings.Fields(s.must(t, "exec", "--user", "node", vm, "sh", "-c", places)); !slices.Equal(got, []string{"/dev/mqueue", "/dev/shm", "/home/node", "/tmp", "/work"}) {
		t.Errorf("writable places: %v", got)
	}
	// Small writes, so that a missing protection does not fill the disk of the Mac.
	const write = `for dir in / /home /opt/clonejail /run /run/clonejail /run/lock /usr/local/bin /var/tmp; do
    if head -c 65536 /dev/zero >"$dir/filler"; then echo "written to $dir"; rm "$dir/filler"; fi
done 2>/dev/null
if chmod u+w /usr/local/bin/code 2>/dev/null; then echo "changed the editor"; fi
mount -o remount,rw / 2>/dev/null && echo "root mounted again"
limit() {
    size="$(df -k --output=size "$1" | tail -n 1)"
    test "$size" -le "$(($2 * 1024))" || echo "$1 has $size KB, the limit is $2 MB"
}
limit /tmp 1024
limit /home/node 1024
limit /dev/shm 64
limit /work 20480
head -c 65536 /dev/zero >/tmp/filler && rm /tmp/filler && echo "control written"`
	if got := s.must(t, "exec", "--user", "node", vm, "sh", "-c", write); got != "control written\n" {
		t.Errorf("root disk: %s", got)
	}
	const options = `for place in /work /tmp /home/node /dev/shm; do
    grep -Eq "^[^ ]+ $place [^ ]+ [^ ]*nosuid,nodev" /proc/mounts || echo "$place without nosuid,nodev"
done
for dir in /work /tmp; do
    cp /usr/bin/id "$dir/setuid"
    chmod 4755 "$dir/setuid"
    test -u "$dir/setuid" && echo "$dir ready"
done`
	if got := s.must(t, "exec", "--user", "node", vm, "sh", "-c", options); got != "/work ready\n/tmp ready\n" {
		t.Errorf("mount options: %s", got)
	}
	// The programs belong to node. Another user who runs them must stay the same user.
	const setuid = `for dir in /work /tmp; do test "$("$dir/setuid" -un)" = bridge || echo "setuid works in $dir"; done; echo checked`
	if got := s.must(t, "exec", "--user", "bridge", "--workdir", "/", vm, "sh", "-c", setuid); got != "checked\n" {
		t.Errorf("setuid programs: %s", got)
	}
	s.must(t, "exec", "--user", "node", vm, "rm", "/work/setuid", "/tmp/setuid")
	// Apple container saves the output of the main process on the Mac without a limit.
	const output = `for stream in /proc/[0-9]*/fd/[12]; do (echo "written to a stream" >>"$stream") 2>/dev/null; done; true`
	s.must(t, "exec", "--user", "node", vm, "sh", "-c", output)
	c.expect(t, "written to a stream") // the control: the file with the log of the editor is shown in the terminal
	if got := s.must(t, "logs", vm); strings.Contains(got, "written to a stream") {
		t.Error("the VM can write to its log on the Mac")
	}
	// Denied access to a path proves nothing about it. This VM passed the probe, so the rest of the answers is known.
	const unclear = `status=0
node -e 'require("node:fs").lstatSync = () => { throw Object.assign(Error(), {code:"EACCES"}) }
require("/opt/clonejail/probe.js")' >/tmp/unclear || status=$?
test "$status" = 2
grep -qxF '??   no Docker socket' /tmp/unclear
grep -qxF '??   no writable root disk' /tmp/unclear
grep -qxF 'ok   no access to the log on the Mac' /tmp/unclear`
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", unclear)
	// Each option of each place counts alone. Only the text that the probe reads changes, the VM stays protected.
	const weaker = `for place in /work /tmp /home/node /dev/shm; do
    for option in nosuid nodev; do
        status=0
        place="$place" option="$option" node -e 'const fs = require("node:fs"), read = fs.readFileSync, { place, option } = process.env
fs.readFileSync = (file, ...rest) => {
  const text = read(file, ...rest)
  if (file !== "/proc/self/mountinfo") return text
  return text.split("\n").map((line) => (line.split(" ")[4] === place ? line.replace("," + option, "") : line)).join("\n")
}
require("/opt/clonejail/probe.js")' >/tmp/weaker || status=$?
        test "$status" = 1
        test "$(grep -v '^ok   ' /tmp/weaker)" = 'FAIL no setuid programs and devices in writable places'
    done
done`
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", weaker)
	if !t.Failed() {
		t.Log("root disk and log on the Mac closed for the code in the VM")
	}
}

// Code in the editor can write to the memory of each process of node, so one process without no_new_privs is enough to avoid it.
func (s session) checkPrivileges(t *testing.T) {
	t.Helper()
	// The first three lines are the control. The brackets keep pgrep from finding this shell, which has the flag too.
	const privileges = `pgrep -x code >/dev/null || echo "no editor"
pgrep -f 'server-main[.]js' >/dev/null || echo "no server"
pgrep -x tail >/dev/null || echo "no command for the log"
for pid in $(pgrep -u node); do
    flag="$(grep '^NoNewPrivs:' "/proc/$pid/status" 2>/dev/null)" || continue # it ended
    case "$flag" in *1) ;; *) echo "$(cat "/proc/$pid/comm") without no_new_privs" ;; esac
done
echo checked`
	if got := s.must(t, "exec", "--user", "node", s.name("vm"), "setpriv", "--no-new-privs", "sh", "-c", privileges); got != "checked\n" {
		t.Errorf("privileges of node: %s", got)
		return
	}
	t.Log("no new privileges for all processes of node")
}

// The kernel must refuse a new user namespace, and only because of its limit. Another error would prove nothing.
func (s session) checkNamespaces(t *testing.T) {
	t.Helper()
	const unshare = `status=0
LC_ALL=C unshare --user --map-root-user id -u 2>&1 || status=$?
echo "status $status"`
	if got := s.must(t, "exec", "--user", "node", s.name("vm"), "sh", "-c", unshare); got != "unshare: unshare failed: No space left on device\nstatus 1\n" {
		t.Errorf("node can become root in a user namespace: %s", got)
		return
	}
	t.Log("no user namespaces for the code in the VM")
}

// Every Mac has a default browser. This proves that the question to macOS works, the other tests replace the answer.
func TestAppleDefaultBrowser(t *testing.T) {
	b, app, ok := systemBrowser(t.Context())
	if app == "" || ok != (b.app == app) {
		t.Fatalf("browser %q, application %q, supported %v", b.name, app, ok)
	}
	t.Log("default browser of macOS:", app)
}

// It never runs clean, because that would delete the old images of the owner.
func TestAppleImage(t *testing.T) {
	s := appleSession(t)
	current := repository + imageTag()
	before, err := s.images(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	built := before[current].Configuration
	if _, ok := before[current].built(); !ok || built.Descriptor.Annotations[builtAs] != current {
		t.Fatalf("the list has no date or no name of the build: %+v", built)
	}
	packed := before[current].size()
	if all, err := s.imageSpace(t.Context()); err != nil || packed == 0 || all <= packed {
		t.Fatalf("the image has %d bytes, all images %d: %v", packed, all, err)
	}
	random := make([]byte, 6)
	rand.Read(random)
	tag := "clonejail:" + hex.EncodeToString(random)
	remove := func() error {
		return s.container(context.Background(), time.Minute, io.Discard, "image", "delete", "--force", tag)
	}
	t.Cleanup(func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	})
	s.must(t, "image", "tag", imageTag(), tag)
	tagged, err := s.images(t.Context())
	if err != nil || tagged[repository+tag].Configuration.Descriptor.Annotations[builtAs] != current {
		t.Fatalf("the second tag is missing or has another name of the build: %v", err)
	}
	old, err := s.oldImages(t.Context())
	if err != nil || slices.ContainsFunc(old, before[current].same) || slices.ContainsFunc(old, tagged[repository+tag].same) {
		t.Fatalf("old images %v: %v", old, err)
	}
	if removed, err := s.removeImage(tagged[repository+tag], false); removed || err == nil {
		t.Fatal("an image that is not old was accepted for deletion")
	}
	// The second time stands for another clean that was faster.
	for range 2 {
		if err := remove(); err != nil {
			t.Fatal(err)
		}
	}
	after, err := s.images(t.Context())
	if _, remains := after[repository+tag]; err != nil || remains || after[current].Configuration.Descriptor.Digest != built.Descriptor.Digest {
		t.Fatalf("wrong images after the deletion of %s: %v", tag, err)
	}
}

// Only the browser launcher and the list of images for clean are replaced. Each step is a process of its own in a terminal with real keys.
func TestAppleSession(t *testing.T) {
	if step := os.Getenv("CJ_APPLE_STEP"); step != "" {
		s := session{owner: os.Getenv("CJ_APPLE_OWNER"), url: "https://github.com/octocat/Hello-World", port: os.Getenv("CJ_APPLE_PORT"),
			state: os.Getenv("CJ_APPLE_STATE"), token: rand.Text(), browser: browsers[0], in: os.Stdin, out: newScreen(os.Stdout), messages: newScreen(os.Stderr)}
		stop, _ := watchSignals()
		err := map[string]func() error{
			"start": func() error { return s.start(stop) },
			"open":  func() error { return s.reopen(stop, s.title(), "") },
			"clean": func() error { return s.clean(stop, false) },
		}[step]()
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	s := appleSession(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "open"), []byte("#!/bin/sh\ntouch \"$CJ_OPENED\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	images, err := s.images(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The step "clean" answers y, and the old images of the owner must survive that.
	real, err := exec.LookPath("container")
	if err != nil {
		t.Fatal(err)
	}
	hidden := `#!/bin/bash
case "$*" in
"image list --format json") touch "$CJ_HIDDEN" && echo "$CJ_IMAGES" && exit ;;
"image list --quiet") "$CJ_CONTAINER" image list --quiet | grep -Fx "$CJ_TAG"; exit "${PIPESTATUS[0]}" ;;
"image delete"* | "image prune"* | "image rm"*) echo "refused: $*" >&2 && exit 1 ;;
esac
exec -a container "$CJ_CONTAINER" "$@"
`
	if err := os.WriteFile(filepath.Join(dir, "container"), []byte(hidden), 0700); err != nil {
		t.Fatal(err)
	}
	only, err := json.Marshal([]imageRow{images[repository+imageTag()]})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CJ_IMAGES", string(only))
	t.Setenv("CJ_CONTAINER", real)
	t.Setenv("CJ_TAG", imageTag())
	t.Setenv("CJ_HIDDEN", dir+"/hidden")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("CJ_OPENED", dir+"/opened")
	t.Setenv("CJ_APPLE_OWNER", s.owner)
	t.Setenv("CJ_APPLE_PORT", s.port)
	t.Setenv("CJ_APPLE_STATE", s.state)
	step := func(name string) *console {
		t.Helper()
		t.Setenv("CJ_APPLE_STEP", name)
		os.Remove(dir + "/opened")
		c := fixture{}.console(t, "-test.run=^TestAppleSession$")
		for name != "clean" {
			if _, err := os.Stat(dir + "/opened"); err == nil {
				break
			}
			select {
			case <-c.closed:
				t.Fatalf("%s ended before the editor opened\n%s", name, strings.Split(c.String(), "Editor http")[0])
			case <-time.After(100 * time.Millisecond):
			}
		}
		return c
	}
	finish := func(c *console, answer string) {
		t.Helper()
		c.expect(t, "[y/N] ")
		c.press(t, answer)
		if status := c.end(t); status != 0 {
			t.Fatalf("status %d", status)
		}
	}
	status := func(want string) {
		t.Helper()
		e, err := s.pick(t.Context(), s.title())
		if err != nil || e.status != want {
			t.Fatalf("state %s, want %s: %v %s", e.status, want, err, e.problem)
		}
	}
	vm := s.name("vm")
	offline := func() {
		t.Helper()
		const connect = `require('node:net').connect(443,'1.1.1.1').on('connect',()=>process.exit(1)).on('error',e=>process.exit(e.code==='ENETUNREACH'?0:2))`
		s.must(t, "exec", "--user", "node", vm, "node", "-e", connect)
	}

	c := step("start")
	if !strings.Contains(c.String(), "ok   no name resolution") {
		t.Fatal("no answer of the probe")
	}
	c.expect(t, "Ctrl+C deletes")
	s.checkEditor(t, c.String())
	s.must(t, "exec", "--user", "node", vm, "test", "-d", "/work/repo/.git")
	offline()
	s.checkDisk(t, c)
	s.checkNamespaces(t)
	// A usual command that must not cut off the editor.
	s.must(t, "exec", "--user", "node", vm, "sh", "-c", "find /tmp -mindepth 1 -delete; test -z \"$(ls -A /tmp)\"")
	s.checkEditor(t, c.String())
	s.checkPrivileges(t)
	// The reason why the editor does not start must be in the log.
	const broken = `mkdir -p /tmp/home/.bashrc
if HOME=/tmp/home CLONEJAIL_TOKEN=x /opt/clonejail/start.sh repo; then exit 1; fi
grep -q '^cp: .*\.bashrc' /tmp/home/.clonejail.log`
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", broken)
	// A stopped terminal must not stop the editor. The text is more than all pipes on the way can hold.
	c.press(t, "\x13")
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", "yes 'a line for a stopped terminal' | head -n 100000 >>"+editorLog+"; echo last line >>"+editorLog)
	time.Sleep(2 * time.Second)
	if strings.Contains(c.String(), "last line") {
		t.Fatal("the terminal was not stopped")
	}
	s.checkEditor(t, c.String())
	c.press(t, "\x11")
	c.expect(t, "last line")
	// The command that shows the log can fail alone. The editor still works, so the session must go on.
	command := "^container exec --user node " + vm + " .* tail "
	if err := exec.Command("/usr/bin/pkill", "-KILL", "-f", command).Run(); err != nil {
		t.Fatal("no command for the log:", err)
	}
	c.expect(t, "The log of the editor ended")
	s.checkEditor(t, c.String())
	s.must(t, "exec", "-d", "--user", "node", vm, "node", "-e", `require("node:http").createServer((_,r)=>r.end("ready")).listen(`+s.port+`,"127.0.0.1")`)
	client := http.Client{Timeout: 2 * time.Second}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(150 * time.Millisecond) {
		if r, err := client.Get("http://127.0.0.1:" + s.port + "/"); err == nil {
			body, err := io.ReadAll(io.LimitReader(r.Body, 10))
			r.Body.Close()
			if err == nil && string(body) == "ready" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("application not reachable")
		}
	}
	status(active)
	containers, err := s.resources(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if used, built := containers[vm].Configuration.Image, images[repository+imageTag()].Configuration; used.Reference != built.Name || used.Descriptor.Digest != built.Descriptor.Digest {
		t.Fatalf("the VM uses the image %+v, but the list has %+v", used, built)
	}
	// No sync here: the orderly stop has to save the last write.
	// The volume keeps the modes. Then nobody can enter the directories, but the session must open again.
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", "touch /home/node/temporary; echo mine >/work/repo/change; chmod 000 /work/repo; chmod 000 /work")
	c.press(t, "\x03")
	finish(c, "\n")
	if err := s.require(t.Context(), "vm"); !errors.Is(err, missing) {
		t.Fatalf("VM still present or unknown: %v", err)
	}
	status(saved)
	t.Logf("VM offline, app reachable on 127.0.0.1:%s, VM removed after Ctrl+C, code kept", s.port)

	reopened := func() *console {
		t.Helper()
		c := step("open")
		s.must(t, "exec", "--user", "node", vm, "sh", "-c", `test "$(cat /work/repo/change)" = mine && test ! -e /home/node/temporary`)
		offline()
		return c
	}
	c = reopened()
	c.cmd.Process.Kill()
	c.end(t)
	status(interrupted)
	finish(step("clean"), "y\n")
	status(saved)
	if _, err := os.Stat(dir + "/hidden"); err != nil {
		t.Fatal("clean did not ask for the images: ", err)
	}
	// The command that shows the log can survive kill -9, but not the removal of the VM.
	for deadline := time.Now().Add(10 * time.Second); exec.Command("/usr/bin/pgrep", "-f", command).Run() == nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the command for the log remains after clean")
		}
	}
	t.Log("change kept, home directory new, killed session cleaned")

	// bridge.js has to end the VM when the editor ends.
	c = reopened()
	s.must(t, "exec", "--user", "node", vm, "pkill", "-x", "code")
	if code := c.end(t); code == 0 || !strings.Contains(c.String(), "the editor ended on its own") {
		t.Fatalf("status %d, the end of the editor was not noticed", code)
	}
	status(saved)
	t.Log("the VM ends with the editor")

	// Apple container can finish a start after kill -9 and clean.
	s.must(t, append(append([]string{"run", "-d", "--progress", "none", "--name", vm, "--network", "none", "--cap-drop", "ALL", "-v", s.name("work") + ":/work"}, s.labels("vm")...), imageTag(), "sleep", "600")...)
	status(interrupted)
	finish(step("clean"), "y\n")
	status(saved)
	c = reopened()
	// A stopped terminal must not keep the VM.
	c.press(t, "\x13")
	s.must(t, "exec", "--user", "node", vm, "sh", "-ec", "yes 'a line for a stopped terminal' | head -n 100000 >>"+editorLog+"; echo last line >>"+editorLog)
	time.Sleep(2 * time.Second)
	if strings.Contains(c.String(), "last line") {
		t.Fatal("the terminal was not stopped")
	}
	c.cmd.Process.Signal(syscall.SIGTERM)
	for deadline := time.Now().Add(30 * time.Second); !errors.Is(s.require(t.Context(), "vm"), missing); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("VM not removed while the terminal is stopped")
		}
	}
	c.press(t, "\x11")
	if code := c.end(t); code != 0 {
		t.Fatalf("status %d", code)
	}
	status(saved)
	c = reopened()
	c.press(t, "\x03")
	finish(c, "y\n")
	for _, role := range []string{"vm", "fetch", "work"} {
		if err := s.require(t.Context(), role); !errors.Is(err, missing) {
			t.Fatalf("%s still present or unknown: %v", role, err)
		}
	}
	if _, err := os.Stat(s.file()); !os.IsNotExist(err) {
		t.Fatal("state file remains")
	}
	t.Log("late VM cleaned, code still there, everything deleted after the answer y")
}

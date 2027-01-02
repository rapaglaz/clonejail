package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	sample     = "https://example.com/o/x"
	shortLines = 300 // more than a terminal can hold, less than a pipe
)

func TestMain(m *testing.M) {
	if dir := os.Getenv("CJ_FAKE"); dir != "" {
		switch filepath.Base(os.Args[0]) {
		case "container", "open", "osascript":
			os.Exit(fake(dir, os.Args[1:]))
		}
		if os.Getenv("CJ_CHILD") != "" {
			watchInterval = 50 * time.Millisecond
			if os.Getenv("CJ_FAULT") == "slow-probe" {
				probeLimit = 3 * time.Second
			}
			if os.Getenv("CJ_FAULT") == "silent-editor" {
				editorLimit = 2 * time.Second
			}
			if slices.Contains([]string{"short-probe", "short-probe-fails"}, os.Getenv("CJ_FAULT")) {
				probeLimit = 5 * time.Second
			}
			if os.Getenv("CJ_FAULT") == "short-fetch" {
				downloadLimit = 5 * time.Second
			}
			if slices.Contains([]string{"idle-browser", "hang-browser"}, os.Getenv("CJ_FAULT")) {
				redirectLimit = 2 * time.Second
			}
			os.Exit(Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
		}
	}
	forwarding = func() (uint32, error) { return 1, nil }
	os.Exit(m.Run())
}

func read(path string) string { b, _ := os.ReadFile(path); return string(b) }

func write(path, text string) {
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		panic(err)
	}
}

// fakeImage is a file images/<name> of the fake. A container of the fake uses the current image, or the one in image-of-<container>.
// Built is the date of the build. Layer is the date of the last layer, which is older when all layers come from the cache.
type fakeImage struct{ Name, Digest, Built, Annotation, Layer string }

const fakeRepository = "docker.io/library/"

func fakeImages() []fakeImage {
	images := []fakeImage{{fakeRepository + "node:26-trixie-slim", "sha256:node", "", "", "2026-01-01T00:00:00Z"}}
	name, date := fakeRepository+imageTag(), "2026-01-10T00:00:00Z"
	switch fault := os.Getenv("CJ_FAULT"); {
	case read("current-deleted") != "", fault == "absent", fault == "images-current-unreadable": // the short list still has the last one
	case fault == "images-current-date":
		images = append(images, fakeImage{name, "sha256:current", "", name, date})
	case fault == "images-date":
		images = append(images, fakeImage{name, "sha256:current", "yesterday", name, date})
	default:
		images = append(images, fakeImage{name, "sha256:current", date, name, date})
	}
	files, _ := os.ReadDir("images")
	for _, file := range files {
		var one fakeImage
		if json.Unmarshal([]byte(read(filepath.Join("images", file.Name()))), &one) == nil {
			images = append(images, one)
		}
	}
	return images
}

// Resources of the fake are files: containers/<name> and volumes/<name> with the labels as JSON.
func fakePath(id string) string {
	if strings.HasSuffix(id, "-work") {
		return "volumes/" + id
	}
	return "containers/" + id
}

func fake(dir string, args []string) int {
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	hang := func() {
		write(fmt.Sprintf("pid-%d", os.Getpid()), "")
		time.Sleep(2 * time.Minute)
	}
	if filepath.Base(os.Args[0]) == "osascript" {
		write("asked", strings.Join(args, " "))
		// The race after Ctrl+C is too rare for a test, so its cause is checked.
		if syscall.Getpgrp() != os.Getpid() {
			write("unexpected", "osascript in the process group of the terminal")
		}
		if os.Getenv("CJ_DEFAULT_BROWSER") == "hang" {
			hang()
		}
		fmt.Println(os.Getenv("CJ_DEFAULT_BROWSER"))
		return 0
	}
	call := strings.Join(args, " ")
	f, err := os.OpenFile("calls", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(f, call)
	f.Close()
	fault := os.Getenv("CJ_FAULT")
	// Another clean --all deletes the current image while open takes the lock. The first list of volumes finds the session.
	if fault == "image-deleted-at-lock" && strings.Count(read("calls"), "volume list ") == 2 {
		write("current-deleted", "yes")
	}
	pause := func(stage string) {
		if fault == "hang-"+stage {
			write("waiting", stage)
			hang()
		}
	}
	// Writes more than all pipes on the way can hold, after the test has stopped the terminal.
	flood := func(stage string) {
		if fault != "flood-"+stage {
			return
		}
		write(fmt.Sprintf("pid-%d", os.Getpid()), "")
		write("waiting", stage)
		for read("stopped-terminal") == "" {
			time.Sleep(10 * time.Millisecond)
		}
		for range 10000 {
			fmt.Println("flood " + strings.Repeat("x", 100))
		}
		write("flooded", stage)
		hang()
	}
	// Writes less than one pipe can hold, so the command can end while the terminal is stopped.
	short := func(stage string) {
		if fault != "short-"+stage {
			return
		}
		write("waiting", stage)
		for read("stopped-terminal") == "" {
			time.Sleep(10 * time.Millisecond)
		}
		for range shortLines {
			fmt.Println("short " + strings.Repeat("x", 100))
		}
		write("ended", stage)
	}
	if script := map[string]string{
		"helper-silent": "exec /bin/sleep 60",
		"helper-slow":   "while echo x; do /bin/sleep 0.1; done",
		"helper-fast":   "exec /usr/bin/yes",
	}[fault]; script != "" {
		// Like a process in the background that inherits the output and stays longer than the command.
		helper := exec.Command("/bin/sh", "-c", script)
		helper.Stdout, helper.Stderr = os.Stdout, os.Stderr
		if err := helper.Start(); err != nil {
			panic(err)
		}
		write(fmt.Sprintf("pid-%d", helper.Process.Pid), "")
	}
	last := args[len(args)-1]
	if filepath.Base(os.Args[0]) == "open" {
		write("opened", last)
		// Like for osascript: the race after Ctrl+C is too rare for a test, so its cause is checked.
		if syscall.Getpgrp() != os.Getpid() {
			write("unexpected", "open in the process group of the terminal")
		}
		pause("open")
		pause("browser") // with a short redirectLimit
		if fault == "no-browser" {
			return 1
		}
		return 0
	}
	switch {
	case call == "system status --format json":
		pause("status")
		switch {
		case fault == "not-running":
			fmt.Println(`{"status":"not running"}`)
			return 1
		case fault == "no-json":
			fmt.Println("apiserver is not running and not registered with launchd")
			return 1
		case fault == "other-code":
			fmt.Println(`{"status":"unregistered"}`)
			return 2
		case slices.Contains([]string{"off", "start-fails", "start-useless", "hang-start"}, fault) && read("started") == "":
			fmt.Println(`{"status":"unregistered"}`)
			return 1
		}
		fmt.Println(`{"status":"running"}`)
	case call == "system start --enable-kernel-install":
		pause("start")
		if fault == "start-fails" {
			return 1
		}
		if fault != "start-useless" {
			write("started", "yes")
		}
	case call == "image list --quiet":
		pause("image")
		if fault == "image-error" {
			return 1
		}
		fmt.Println("clonejail:another")
		if fault != "absent" && read("current-deleted") == "" {
			fmt.Println(imageTag())
		}
		files, _ := os.ReadDir("images")
		for _, file := range files {
			var one fakeImage
			if json.Unmarshal([]byte(read(filepath.Join("images", file.Name()))), &one) == nil {
				fmt.Println(strings.TrimPrefix(one.Name, fakeRepository))
			}
		}
	case call == "system df --format json":
		pause("df")
		switch fault {
		case "df-fail":
			return 1
		case "df-empty":
			fmt.Println("{}")
		default:
			fmt.Println(`{"images":{"active":0,"reclaimable":28629106688,"sizeInBytes":28629106688,"total":15}}`)
		}
	case call == "image list --format json":
		pause("images")
		rows := []any{}
		for _, one := range fakeImages() {
			// Like Apple container, only the short list has an image that cannot be read.
			unreadable := fault == "images-old-unreadable" || fault == "images-unreadable-later" && strings.Contains(read("calls"), "image delete ")
			if unreadable && strings.HasSuffix(one.Name, oldTag) {
				continue
			}
			annotations := map[string]string{}
			if one.Annotation != "" {
				annotations["com.apple.containerization.image.name"] = one.Annotation
			}
			if one.Built != "" {
				annotations["org.opencontainers.image.created"] = one.Built
			}
			descriptor := map[string]any{"digest": one.Digest, "annotations": annotations}
			row := map[string]any{"id": one.Digest, "configuration": map[string]any{"name": one.Name, "creationDate": one.Layer, "descriptor": descriptor}}
			if fault != "images-no-size" {
				row["variants"] = []any{map[string]any{"size": 686857519}}
			}
			rows = append(rows, row)
		}
		if read("images-fail") != "" { // from now on, also for a program that already runs
			return 1
		}
		if fault == "images-null-later" && strings.Contains(read("calls"), "image delete ") {
			fmt.Println("null")
			return 0
		}
		switch fault {
		case "images-fail":
			return 1
		case "images-null":
			fmt.Println("null")
			return 0
		case "images-duplicate":
			rows = append(rows, rows[0])
		case "images-type": // the annotations could name a second tag
			rows = append(rows, map[string]any{"configuration": map[string]any{"name": "x", "descriptor": map[string]any{"digest": "x", "annotations": "none"}}})
		case "images-incomplete":
			rows = append(rows, map[string]any{"id": "x"})
		}
		json.NewEncoder(os.Stdout).Encode(rows)
	case strings.HasPrefix(call, "image delete --force ") && len(args) == 4:
		current := last == fakeRepository+imageTag()
		if current && read("all-images") == "" || !strings.HasPrefix(last, fakeRepository+"clonejail:") {
			write("unexpected", call)
			return 1
		}
		if fault == "image-message" {
			fmt.Fprintln(os.Stderr, "Reclaimed 1.6 GB in disk space")
		}
		if fault == "keep-image" || fault == "images-unreadable-later" {
			return 1
		}
		// Apple container looks for the annotation first, and only then for the name.
		names := []string{}
		for _, one := range fakeImages() {
			if one.Annotation == last {
				names = append(names, one.Name)
			}
		}
		if len(names) == 0 || slices.Contains(names, last) {
			names = []string{last}
		}
		if current && names[0] == last {
			write("current-deleted", "yes")
		}
		os.Remove("images/" + filepath.Base(names[0]))
		if fault == "image-vanishes" {
			return 1
		}
	case args[0] == "build":
		for _, file := range []string{"Dockerfile", "guard.sh", "fetch.sh", "limit.sh", "start.sh", "bridge.js", "probe.js"} {
			if read(filepath.Join(last, file)) == "" {
				return 3
			}
		}
		if fault == "build" || fault == "stopped-build-start" {
			return 1
		}
		pause("build-start")
		if fault == "hang-build" || fault == "stopped-build" {
			write("builder-runs", "yes")
		}
		if fault == "stopped-build" {
			return 1
		}
		pause("build")
	case args[0] == "builder":
		if fault == "builder-stays" {
			return 1
		}
	case args[0] == "run" || strings.HasPrefix(call, "volume create "):
		if args[0] == "run" && read("current-deleted") != "" {
			return 1
		}
		labels := map[string]string{}
		for i, arg := range args {
			if arg == "--label" {
				key, value, _ := strings.Cut(args[i+1], "=")
				labels[key] = value
			}
		}
		role, owner := labels["clonejail.role"], labels["clonejail.owner"]
		if owner == "" || role == "" {
			return 4
		}
		id := "clonejail-" + owner + "-" + role
		if role == "work" && id != last || role != "work" && !strings.Contains(call, "--name "+id+" ") {
			return 5
		}
		// The state must be saved before the step that depends on it.
		content := read(filepath.Join(os.Getenv("HOME"), ".local/state/clonejail/sessions", owner))
		if want := map[string]string{"work": "C", "fetch": "C", "vm": "R"}[role]; content != want {
			write("unexpected", fmt.Sprintf("%s with the state %q", role, content))
			return 9
		}
		write("owner", owner)
		if fault == "foreign-"+role {
			labels["clonejail.owner"] = "foreign"
		}
		if fault == "wrong-role-"+role {
			labels["clonejail.role"] = "other"
		}
		text, _ := json.Marshal(labels)
		write(fakePath(id), string(text))
		if role == "fetch" {
			fmt.Print("git\x1b[31m\x07\n")
			fmt.Fprintln(os.Stderr, "Editor http://127.0.0.1:1/ from stderr")
			if fault == "download" {
				return 1
			}
		}
		if role == "vm" {
			os.Remove("token") // of an earlier VM
			// Each process of the VM would see it there.
			if strings.Contains(call, "CLONEJAIL_TOKEN") {
				write("unexpected", "token in the environment of the whole VM")
			}
			for _, arg := range args {
				if socket, ok := strings.CutSuffix(arg, ":/run/clonejail/web.sock"); ok {
					write("published", socket)
				}
			}
		}
		pause(role)
		flood(role)
		short(role)
		if fault == "short-fetch-fails" && role == "fetch" {
			short("fetch-fails")
			fmt.Fprintln(os.Stderr, "fatal: the reason")
			return 1
		}
	case call == "volume list --format json" || call == "list --all --format json":
		if read("probed") != "" || read("list-fault") != "" {
			switch fault {
			case "list":
				return 1
			case "null":
				fmt.Println("null")
				return 0
			case "missing":
				fmt.Println(`[{"id":"x"}]`)
				return 0
			case "duplicate":
				fmt.Println(`[{"id":"x","configuration":{"labels":{}}},{"id":"x","configuration":{"labels":{}}}]`)
				return 0
			}
		}
		if fault == "list-warning" || read("stopped-terminal") != "" {
			fmt.Fprintln(os.Stderr, "a warning")
		}
		kind := "containers"
		if args[0] == "volume" {
			kind = "volumes"
		}
		foreign := map[string]any{"reference": "docker.io/library/other:1", "descriptor": map[string]any{"digest": "sha256:other"}}
		rows := []any{map[string]any{"id": "unrelated", "configuration": map[string]any{"labels": map[string]string{}, "image": foreign}}}
		state := map[string]string{"builder": "running", "builder-stopped": "stopped", "hang-build": "stopped", "hang-build-start": "stopped", "stopped-build": "stopped", "stopped-build-start": "stopped"}[fault]
		if read("builder-runs") != "" {
			state = "running"
		}
		if state != "" && kind == "containers" {
			rows = append(rows, map[string]any{"id": "buildkit", "configuration": map[string]any{"labels": map[string]string{}, "image": foreign}, "status": map[string]any{"state": state}})
		}
		files, _ := os.ReadDir(kind)
		for _, file := range files {
			var labels map[string]string
			if json.Unmarshal([]byte(read(filepath.Join(kind, file.Name()))), &labels) != nil {
				continue // another fake writes or deletes it now
			}
			row := map[string]any{"id": file.Name(), "configuration": map[string]any{"labels": labels}}
			if kind == "containers" {
				used := fakeRepository + imageTag() + " sha256:current"
				if other := read("image-of-" + file.Name()); other != "" {
					used = other
				}
				if name, digest, ok := strings.Cut(used, " "); ok {
					row["configuration"].(map[string]any)["image"] = map[string]any{"reference": name, "descriptor": map[string]any{"digest": digest}}
				}
				state := "running"
				if read("stopped") != "" {
					state = "stopped"
				}
				row["status"] = map[string]any{"state": state}
			}
			rows = append(rows, row)
		}
		json.NewEncoder(os.Stdout).Encode(rows)
	case args[0] == "exec" && strings.HasSuffix(call, " /opt/clonejail/start.sh repo"):
		write("token", os.Getenv("CLONEJAIL_TOKEN"))
		write("socket", read("published"))
	case args[0] == "exec" && strings.HasSuffix(call, " tail -n +1 -f "+editorLog):
		write("followed", call)
		fmt.Print("VM says " + os.Getenv("CJ_LOG") + "\n")
		fmt.Println("token " + read("token"))
		if fault == "logs" {
			return 1
		}
		flood("editor")
		hang() // also after the end of the VM, so that only the list can show it
	case args[0] == "exec":
		write("probed", "yes")
		pause("probe")
		flood("probe")
		short("probe")
		if fault == "short-probe-fails" {
			short("probe-fails")
			fmt.Println("FAIL no host directories")
			return 1
		}
		if read("token") != "" {
			write("unexpected", "editor before the end of the probe")
		}
		if fault == "slow-probe" {
			hang()
		}
		if fault == "empty" {
			return 0
		}
		fmt.Println("ok   no network interface")
		if slices.Contains([]string{"probe1", "list", "missing", "null", "duplicate", "keep-vm"}, fault) {
			fmt.Println("FAIL no host directories")
			return 1
		}
		if fault == "probe2" {
			fmt.Println("??   no name resolution")
			return 2
		}
	case call == "logs "+last:
		if read(fakePath(last)) == "" {
			write("unexpected", "log of a deleted VM")
		}
		if read("vm-log") == "" {
			fmt.Fprintln(os.Stderr, "no log")
			return 1
		}
		fmt.Print(read("vm-log"))
	case strings.HasPrefix(call, "stop -t 2 "):
	case args[0] == "delete" || strings.HasPrefix(call, "volume delete "):
		path := fakePath(last)
		role := last[strings.LastIndex(last, "-")+1:]
		if read(path) == "" {
			write("other", call)
			return 7
		}
		if role != "work" && !strings.Contains(read("calls"), "stop -t 2 "+last+"\n") {
			write("unexpected", "delete without stop")
		}
		if fault == "keep-"+role {
			return 0
		}
		if fault == "hang-"+role || fault == "hang-probe" && role == "vm" {
			write("removing", role)
			time.Sleep(250 * time.Millisecond)
		}
		if err := os.Remove(path); err != nil {
			return 6
		}
	default:
		write("unexpected", call)
		return 8
	}
	return 0
}

type fixture struct{ dir string }

func setup(t *testing.T, fault string) fixture {
	t.Helper()
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"open", "container", "osascript"} {
		if err := os.Symlink(exe, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"containers", "volumes", "images", "home"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CJ_FAKE", dir)
	t.Setenv("CJ_FAULT", fault)
	t.Setenv("PATH", dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("CJ_DEFAULT_BROWSER", "/Applications/Google Chrome.app")
	t.Setenv(browserVariable, "") // the owner can have one
	f := fixture{dir}
	t.Cleanup(func() {
		for _, key := range []string{"unexpected", "other"} {
			if got := f.get(key); got != "" {
				t.Errorf("%s command %q", key, got)
			}
		}
		// A killed session leaves its fake commands behind.
		pids, _ := filepath.Glob(dir + "/pid-*")
		for _, path := range pids {
			var pid int
			fmt.Sscanf(filepath.Base(path), "pid-%d", &pid)
			syscall.Kill(pid, syscall.SIGKILL)
		}
		if owner := f.get("owner"); owner != "" {
			os.RemoveAll("/tmp/cj-" + owner)
		}
	})
	return f
}
func (f fixture) get(key string) string { return read(f.dir + "/" + key) }
func (f fixture) forget(keys ...string) {
	for _, key := range keys {
		os.Remove(filepath.Join(f.dir, key))
	}
}

// left checks the resources of all sessions by role.
func (f fixture) left(t *testing.T, want ...string) {
	t.Helper()
	for _, role := range []string{"vm", "fetch", "work"} {
		found, _ := filepath.Glob(f.dir + "/*/clonejail-*-" + role)
		if (len(found) > 0) != slices.Contains(want, role) {
			t.Errorf("unexpected state of %s, expected %v to remain\n%s", role, want, f.get("calls"))
		}
	}
}
func (f fixture) wait(t *testing.T, file string) string {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		if s := f.get(file); s != "" {
			return s
		}
	}
	t.Fatalf("no %s\n%s", file, f.get("calls"))
	return ""
}

func TestArguments(t *testing.T) {
	f := setup(t, "not-running")
	for _, args := range [][]string{{"http://example.com/x"}, {"https://user:pass@example.com/x"}, {"https://example.com/x?token=abc"}, {"https://example.com/x#abc"}, {"https://github.com/o x/y/pull/42"}, {"https://github.com/o/y?x/pull/42"}, {sample, "--port"}, {sample, "--port", "65536"}, {sample, "--port", "0"}, {sample, "--port", "1023"}, {sample, "--port", "x"}, {sample, "--ssh"}, {sample, "--browser"}, {sample, "--browser", "safari"}, {sample, "--browser", "none", "--browser", "none"}, {sample, "--port", "3000", "--port", "3000"}, {sample, "--no-install", "--no-install"}, {sample, "--no-install", "yes"}} {
		if status, _, _ := run(args...); status != 2 {
			t.Errorf("accepted %q", args)
		}
	}
	if f.get("calls") != "" {
		t.Fatal("engine called for invalid arguments")
	}
	if status, _, msg := run(sample); status != 1 || !strings.Contains(msg, "container system start") || f.get("calls") != "system status --format json\n" {
		t.Fatal(status, msg, f.get("calls"))
	}
}

// The session keeps the link of the pull request, and the download gets the repository and the number.
func TestPullRequest(t *testing.T) {
	const repo = "https://github.com/o/x.js"
	for _, tab := range []string{"", "/", "/files", "/changes", "/commits", "/checks/"} {
		f := setup(t, "download")
		status, _, msg := run(repo + "/pull/42" + tab)
		calls := f.get("calls")
		if status != 1 || !strings.Contains(calls, "fetch.sh "+repo+" refs/pull/42/head pr-42\n") || !strings.Contains(calls, "clonejail.url="+repo+"/pull/42 ") || !strings.Contains(calls, "clonejail.name=x-js-pr-42-") {
			t.Errorf("%q: status %d, %s\n%s", tab, status, msg, calls)
		}
	}
	f := setup(t, "")
	f.status(t, f.seed(t, repo+"/pull/42", "R", "work"), saved)

	// Another revision than the one in the link would be misleading, so such a link is refused.
	f = setup(t, "not-running")
	for _, link := range []string{"/pull/42/commits/7044a8a", "/pull/42/files/7044a8a", "/pull/42/changes/a..b", "/pull/042", "/pull/0", "/pull/x", "/pull/42/x",
		"/pull/42#issuecomment-1", "/pull/42/files#diff-1", "/pull/42/files?w=1"} {
		if status, _, msg := run(repo + link); status != 2 || !strings.Contains(msg, "pull request") {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
	if calls := f.get("calls"); calls != "" {
		t.Error("engine called for an unsupported link", calls)
	}
}

// GitLab, Forgejo and Gitea run on many hosts, so the form of the link decides and not the name of the host.
func TestMergeRequest(t *testing.T) {
	for _, test := range []struct{ repo, path, ref, branch string }{
		{"https://gitlab.com/o/x.js", "/-/merge_requests/42", "refs/merge-requests/42/head", "mr-42"},
		{"https://gitlab.com/a/b/c/x.js", "/-/merge_requests/42", "refs/merge-requests/42/head", "mr-42"},
		{"https://git.example.com:8443/o/x.js", "/-/merge_requests/42", "refs/merge-requests/42/head", "mr-42"},
		{"https://codeberg.org/o/x.js", "/pulls/42", "refs/pull/42/head", "pr-42"},
		{"https://git.example.com:8443/o/x.js", "/pulls/42", "refs/pull/42/head", "pr-42"},
	} {
		tabs := []string{"", "/", "/commits", "/files"}
		if test.branch == "mr-42" {
			tabs = []string{"", "/", "/commits", "/diffs", "/pipelines/"}
		}
		for _, tab := range tabs {
			f := setup(t, "download")
			status, _, msg := run(test.repo + test.path + tab)
			calls := f.get("calls")
			if status != 1 || !strings.Contains(calls, "fetch.sh "+test.repo+" "+test.ref+" "+test.branch+"\n") ||
				!strings.Contains(calls, "clonejail.url="+test.repo+test.path+" ") || !strings.Contains(calls, "clonejail.name=x-js-"+test.branch+"-") {
				t.Errorf("%s: status %d, %s\n%s", test.repo+test.path+tab, status, msg, calls)
			}
		}
	}

	f := setup(t, "not-running")
	for link, want := range map[string]string{
		"https://gitlab.com/o/x/-/merge_requests":                        "whole merge request",
		"https://gitlab.com/o/x/-/merge_requests/042":                    "whole merge request",
		"https://gitlab.com/o/x/-/merge_requests/42/x":                   "whole merge request",
		"https://gitlab.com/o/x/-/merge_requests/42#note_1":              "whole merge request",
		"https://gitlab.com/a/b/x/-/merge_requests/42/diffs?commit_id=a": "whole merge request",
		"https://gitlab.com/o/-/merge_requests":                          "whole merge request",
		"https://gitlab.com/o/x/merge_requests/42":                       "whole merge request", // the form before GitLab 12
		"https://git.example.com/a/b/x/merge_requests/42/diffs":          "whole merge request",
		"https://bitbucket.org/o/x/pull-requests/42":                     "Pull requests of Bitbucket are not supported",
		"https://www.bitbucket.org/o/x/pull-requests/42/diff#a":          "Pull requests of Bitbucket are not supported",
		"https://codeberg.org/o/x/pulls/0":                               "whole pull request",
		"https://codeberg.org/o/x/pulls/42/commits/7044a8a":              "whole pull request",
		"https://codeberg.org/o/x/pulls/42/files/a..b":                   "whole pull request",
		"https://codeberg.org/o/x/pulls/42#issuecomment-1":               "whole pull request",
		"https://codeberg.org/o/x/pulls/42?w=1":                          "whole pull request",
		"https://codeberg.org/o/x/pulls/42?w=.git":                       "whole pull request",
		"https://user:pass@codeberg.org/o/x/pulls/42":                    "Unknown command",
		"https://user:pass@gitlab.com/o/x/-/merge_requests/42":           "Unknown command",
		// The end .git makes no repository of a page.
		"https://gitlab.com/o/x/-/merge_requests/42.git":         "whole merge request",
		"https://git.example.com/a/b/x/-/merge_requests/42.git/": "whole merge request",
		"https://github.com/o/x/pull/42.git":                     "whole pull request",
		// GitHub has its own form, and this is not it.
		"https://github.com/o/x/pulls/42":            "link of the repository",
		"https://github.com/o/x/-/merge_requests/42": "link of the repository",
	} {
		if status, _, msg := run(link); status != 2 || !strings.Contains(msg, want) {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
	// The address can also belong to a repository in a group, but not after /-/, which GitLab reserves.
	const hint = "If it is a repository, add .git to its link:\n  clonejail "
	for link, want := range map[string]string{
		"https://git.example.com/a/b/pulls/2048/tool":           hint + "https://git.example.com/a/b/pulls/2048/tool.git\n",
		"https://git.example.com/a/b/pulls/2048/tool/":          hint + "https://git.example.com/a/b/pulls/2048/tool.git\n",
		"https://gitlab.com/a/b/merge_requests/2048":            hint + "https://gitlab.com/a/b/merge_requests/2048.git\n",
		"https://git.example.com/a/b/pulls/2048/tool?w=1":       "",
		"https://git.example.com/a/b/-/merge_requests/2048/x":   "",
		"https://github.com/o/x/pull/42/commits/7044a8a":        "",
		"https://user:pass@git.example.com/a/b/pulls/2048/tool": "",
	} {
		if status, _, msg := run(link); status != 2 || !strings.Contains(msg, want) || want == "" && strings.Contains(msg, "add .git") {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
	if calls := f.get("calls"); calls != "" {
		t.Error("engine called for an unsupported link", calls)
	}
	// Repositories in groups of GitLab can have similar names. The end .git tells the others apart from a request.
	for _, link := range []string{
		"https://gitlab.com/a/b/pulls", "https://gitlab.com/a/b/pulls/x", "https://gitlab.com/a/b/pulls/2048-game",
		"https://gitlab.com/a/b/pulls/2048", "https://www.gitlab.com/a/b/pulls/2048", "https://GitLab.com/a/b/pulls/2048",
		"https://git.example.com/a/b/pulls/2048.git", "https://gitlab.com/a/b/merge_requests/2048.git", "https://gitlab.com/a/merge_requests", "https://bitbucket.org/o/pull-requests",
		"https://git.example.com/a/b/pulls/2048/tool.git", "https://git.example.com/a/b/pulls/2048/tool.git/", "https://gitlab.com/a/b/merge_requests/2048/tool.git",
	} {
		f := setup(t, "download")
		if status, _, msg := run(link); status != 1 || !strings.Contains(f.get("calls"), "fetch.sh "+link+"\n") {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
}

// Git cannot clone these pages, so a VM would start only to fail.
func TestGitHubPage(t *testing.T) {
	f := setup(t, "not-running")
	for link, want := range map[string]string{
		"https://github.com/o/x/tree/main":               "link of the repository",
		"https://github.com/o/x/blob/main/a.go#L3":       "link of the repository",
		"https://github.com/o/x/issues/5":                "link of the repository",
		"https://www.github.com/o/x/tree/main":           "link of the repository",
		"https://GitHub.com/o/x/issues":                  "link of the repository",
		"https://github.com/o":                           "link of the repository",
		"https://www.github.com/o/x/pull/42":             "link of the whole pull request",
		"https://www.github.com/o/x/pull/42/files?w=1#a": "link of the whole pull request",
	} {
		if status, _, msg := run(link); status != 2 || !strings.Contains(msg, want) {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
	if calls := f.get("calls"); calls != "" {
		t.Error("engine called for a page of GitHub", calls)
	}
	// Other servers can have repositories in groups.
	for _, link := range []string{"https://github.com/o/x", "https://github.com/o/x.git", "https://github.com/o/x/", "https://www.github.com/o/x", "https://gitlab.com/a/b/c/x", "https://github.example.com/a/b/x"} {
		f := setup(t, "download")
		if status, _, msg := run(link); status != 1 || !strings.Contains(f.get("calls"), "fetch.sh "+link+"\n") {
			t.Errorf("%s: status %d, %s", link, status, msg)
		}
	}
}

func TestNoInstall(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{sample}, "fetch.sh " + sample},
		{[]string{sample, "--no-install"}, "fetch.sh --no-install " + sample},
		{[]string{"--no-install", "--port", "3000", sample}, "fetch.sh --no-install " + sample},
		{[]string{"https://github.com/o/x/pull/42", "--no-install"}, "fetch.sh --no-install https://github.com/o/x refs/pull/42/head pr-42"},
	} {
		f := setup(t, "download")
		if status, _, msg := run(test.args...); status != 1 || !strings.Contains(f.get("calls"), "/"+test.want+"\n") {
			t.Errorf("%q: status %d, %s\n%s", test.args, status, msg, f.get("calls"))
		}
	}
}

func TestDownloadTimeout(t *testing.T) {
	old := downloadLimit
	downloadLimit = 2 * time.Second
	t.Cleanup(func() { downloadLimit = old })
	for _, args := range [][]string{{sample}, {sample, "--no-install"}} {
		f := setup(t, "hang-fetch")
		status, _, msg := run(args...)
		if status != 1 || !strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "--no-install") != (len(args) == 1) {
			t.Errorf("%q: status %d, %s", args, status, msg)
		}
		// Without this control the test would pass although nothing was there to delete.
		if f.get("waiting") != "fetch" {
			t.Errorf("%q: no download VM before the limit\n%s", args, f.get("calls"))
		}
		f.left(t)
		if f.states() != "" {
			t.Errorf("%q: state file remains", args)
		}
	}
}

// Enter accepts, so without a terminal the answer must be no. The input of the child is not even read.
func TestLicenseRefused(t *testing.T) {
	f := setup(t, "absent")
	cmd, _ := f.child(t, "4200")
	if err := cmd.Wait(); err == nil || f.get("owner") != "" || f.states() != "" || strings.Contains(f.get("calls"), "build") || !strings.Contains(f.get("calls"), "image list") {
		t.Fatal(err, f.get("calls"))
	}
}

func TestBuilder(t *testing.T) {
	for fault, want := range map[string]string{
		"builder": "", "builder-stopped": "builder stop\n",
		"build": "builder stop\nbuilder delete\n", "new": "builder stop\nbuilder delete\n", "builder-stays": "builder stop\nbuilder delete\n",
	} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			var out strings.Builder
			s := session{out: newScreen(&out)}
			err := s.build(t.Context())
			if strings.Contains(out.String(), "builder could not be stopped or removed") != (fault == "builder-stays") {
				t.Fatal(out.String())
			}
			// The build is the control: only what comes after it can be the cleanup.
			_, build, built := strings.Cut(f.get("calls"), "\nbuild ")
			_, cleanup, _ := strings.Cut(build, "\n")
			if (err != nil) != (fault == "build") || !built || cleanup != want {
				t.Fatalf("%v, cleanup %q\n%s", err, cleanup, f.get("calls"))
			}
		})
	}
}

// After a normal failure the cache of the user is worth more than a VM that perhaps still starts, so a message names that VM.
func TestFailedBuild(t *testing.T) {
	for _, fault := range []string{"stopped-build", "stopped-build-start"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			var out strings.Builder
			if err := (session{out: newScreen(&out)}).build(t.Context()); err == nil {
				t.Fatal("control: the build did not fail")
			}
			_, build, _ := strings.Cut(f.get("calls"), "\nbuild ")
			_, cleanup, _ := strings.Cut(build, "\n")
			if cleanup = strings.ReplaceAll(cleanup, "list --all --format json\n", ""); cleanup != "builder stop\n" {
				t.Fatalf("cleanup %q", cleanup)
			}
			if strings.Contains(out.String(), "container builder delete --force") != (fault == "stopped-build-start") {
				t.Fatalf("message %q", out.String())
			}
		})
	}
}

// Until the builder runs, "builder stop" reports success and leaves the VM that is starting. Only "builder delete" removes it.
func TestInterruptedBuild(t *testing.T) {
	for fault, want := range map[string]string{"hang-build": "builder stop\n", "hang-build-start": "builder stop\nbuilder delete\n"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ended := make(chan error, 1)
			var out strings.Builder
			go func() { ended <- session{out: newScreen(&out)}.build(ctx) }()
			f.wait(t, "waiting")
			cancel()
			if err := <-ended; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			_, build, _ := strings.Cut(f.get("calls"), "\nbuild ")
			_, cleanup, _ := strings.Cut(build, "\n")
			if cleanup = strings.ReplaceAll(cleanup, "list --all --format json\n", ""); cleanup != want {
				t.Fatalf("cleanup %q", cleanup)
			}
			if strings.Contains(out.String(), "removed with its cache") != strings.Contains(want, "delete") {
				t.Fatalf("message %q", out.String())
			}
		})
	}
}

func TestFailures(t *testing.T) {
	for _, fault := range []string{"download", "probe1", "probe2", "empty", "foreign-vm", "foreign-work", "wrong-role-work", "list", "missing", "null", "duplicate", "keep-vm", "keep-fetch"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t, fault)
			status, out, msg := run(sample)
			calls := f.get("calls")
			if status != 1 || strings.Contains(out, "?tkn=") || f.get("opened") != "" || strings.ContainsAny(out+msg, "\x1b\x07") {
				t.Fatal(status, out, msg, calls)
			}
			switch fault {
			case "download", "keep-fetch", "foreign-work", "wrong-role-work":
				if strings.Contains(calls, "--network none") {
					t.Fatal("started after incomplete download", calls)
				}
				if fault == "download" {
					f.left(t)
					if f.states() != "" {
						t.Fatal("state file remains", f.states())
					}
					return
				}
				if f.states() != "C" {
					t.Fatal("state of an incomplete download", f.states())
				}
				if fault == "keep-fetch" {
					f.left(t, "fetch", "work")
					return
				}
				if strings.Contains(calls, "run ") || strings.Contains(calls, "volume delete") {
					t.Fatal("used foreign volume")
				}
				f.left(t, "work")
			case "probe1", "probe2", "empty":
				if strings.Contains(calls, "start.sh") {
					t.Fatal("editor started without a passed probe", calls)
				}
				if !strings.Contains(msg, "isolation check failed") || !strings.Contains(out, "vm │ git[31m") {
					t.Fatal(msg, out)
				}
				f.left(t, "work")
				if f.states() != "R" {
					t.Fatal("downloaded code not saved", f.states())
				}
			default:
				if !strings.Contains(msg, "VM may still be running") || !strings.Contains(msg, "container delete --force clonejail-"+f.get("owner")+"-vm") || strings.Contains(calls, "volume delete") {
					t.Fatal(msg, calls)
				}
				if fault == "foreign-vm" && f.get("probed") != "" {
					t.Fatal("used foreign VM")
				}
				f.left(t, "vm", "work")
			}
		})
	}
}

// child runs a session without a terminal.
func (f fixture) child(t *testing.T, port string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	cmd := exec.CommandContext(ctx, exe, sample, "--port", port)
	cmd.Env = append(os.Environ(), "CJ_CHILD=1")
	cmd.Stdin = strings.NewReader("\n")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.ProcessState == nil {
			cmd.Wait()
		}
	})
	return cmd, &out
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

func TestInterrupt(t *testing.T) {
	for _, test := range []struct {
		role   string
		signal syscall.Signal
	}{{"fetch", syscall.SIGINT}, {"vm", syscall.SIGINT}, {"probe", syscall.SIGINT}, {"fetch", syscall.SIGQUIT}} {
		role := test.role
		t.Run(role+" "+test.signal.String(), func(t *testing.T) {
			f := setup(t, "hang-"+role)
			port := freePort(t)
			cmd, out := f.child(t, port)
			f.wait(t, "waiting")
			l, err := net.Listen("tcp4", "127.0.0.1:"+port)
			if err != nil {
				t.Fatal("app port opened before verification", err)
			}
			defer l.Close()
			cmd.Process.Signal(test.signal)
			f.wait(t, "removing")
			cmd.Process.Signal(test.signal)
			if err := cmd.Wait(); err == nil || strings.Contains(out.String(), "?tkn=") || f.get("opened") != "" {
				t.Fatal(err, out)
			}
			// Only code that was downloaded completely is worth keeping.
			if role == "fetch" {
				f.left(t)
			} else {
				f.left(t, "work")
			}
		})
	}
}

func TestProbeTimeout(t *testing.T) {
	f := setup(t, "slow-probe")
	cmd, out := f.child(t, freePort(t))
	if err := cmd.Wait(); err == nil || !strings.Contains(out.String(), "deadline exceeded") || strings.Contains(out.String(), "?tkn=") {
		t.Fatal(err, out)
	}
	f.left(t, "work")
}

// editor plays the servers in the VM. The sockets close with the test.
func (f fixture) editor(t *testing.T) (socket, token string) {
	t.Helper()
	socket = f.wait(t, "socket")
	token = f.get("token")
	if token == "" || len(socket) >= 104 {
		t.Fatal("missing token or long socket")
	}
	for _, path := range []string{socket, filepath.Join(filepath.Dir(socket), "app.sock")} {
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if path == socket && r.URL.Query().Get("tkn") != token {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, "ready")
		}))
	}
	return socket, token
}

func TestSession(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		t.Run(sig.String(), func(t *testing.T) {
			f := setup(t, "")
			port := freePort(t)
			cmd, out := f.child(t, port)
			socket, token := f.editor(t)
			link := f.wait(t, "opened")
			calls := f.get("calls")
			for _, part := range []string{"/run/clonejail/app.sock 127.0.0.1:" + port, "--incognito --new-window", "exec --user node clonejail-" + f.get("owner") + "-vm node /opt/clonejail/probe.js", "exec -d --user node -e CLONEJAIL_TOKEN clonejail-" + f.get("owner") + "-vm setpriv --no-new-privs /opt/clonejail/start.sh repo\n"} {
				if !strings.Contains(calls, part) {
					t.Fatal(part, calls)
				}
			}
			if got := f.wait(t, "followed"); !strings.Contains(got, "exec --user node clonejail-"+f.get("owner")+"-vm setpriv --no-new-privs sh -c ") {
				t.Errorf("log of the editor without no_new_privs: %s", got)
			}
			// Both VMs share options, so each needs a check of its own command.
			for role, parts := range map[string][]string{
				"fetch": {"--cap-drop ALL", "--read-only", "-work:/work:nosuid,nodev ", "--tmpfs /tmp:size=1g,nosuid,nodev", "--tmpfs /home/node:size=1g,nosuid,nodev", "--kernel-arg loglevel=0", "--kernel-arg sysctl.user.max_user_namespaces=0", "--entrypoint /opt/clonejail/guard.sh"},
				"vm": {"--cap-drop ALL", "--network none", "--user bridge", "--workdir / ", "-work:/work:nosuid,nodev ", "--tmpfs /tmp:size=1g,nosuid,nodev", "--tmpfs /home/node:size=1g,nosuid,nodev", "--kernel-arg loglevel=0", "--kernel-arg sysctl.user.max_user_namespaces=0",
					"web.sock /home/node/.run/editor.sock "},
			} {
				_, command, found := strings.Cut(calls, "run --progress none --name clonejail-"+f.get("owner")+"-"+role+" ")
				command, _, _ = strings.Cut(command, "\n")
				if !found {
					t.Fatal("no VM", role, calls)
				}
				for _, part := range parts {
					if !strings.Contains(command, part) {
						t.Errorf("%s without %q: %s", role, part, command)
					}
				}
			}
			if strings.Contains(calls, token) || strings.Contains(calls, "--ssh") || strings.Contains(link, "?tkn=") {
				t.Fatal("token or SSH in arguments")
			}
			client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			for _, url := range []string{link, "http://127.0.0.1:" + port + "/"} {
				r, err := client.Get(url)
				if err != nil {
					t.Fatal(err)
				}
				r.Body.Close()
				if url == link && (r.StatusCode != 302 || !strings.HasSuffix(r.Header.Get("Location"), "?tkn="+token)) || url != link && r.StatusCode != 200 {
					t.Fatal(url, r.Status)
				}
				if url == link && r.Header.Get("Set-Cookie") != "vscode.nls.locale=en; Path=/" {
					t.Fatal("editor not in English", r.Header)
				}
			}
			if r, err := client.Get(link); err == nil {
				r.Body.Close()
				if r.StatusCode == 302 {
					t.Fatal("link worked twice")
				}
			}
			cmd.Process.Signal(sig)
			if err := cmd.Wait(); err != nil || !strings.Contains(out.String(), "Editor http://127.0.0.1:") || strings.Contains(out.String(), "[y/N]") {
				t.Fatal(err, out)
			}
			f.left(t, "work")
			if f.states() != "R" {
				t.Fatal("code not saved", f.states())
			}
			if _, err := os.Stat(filepath.Dir(socket)); !os.IsNotExist(err) {
				t.Fatal("socket directory remains")
			}
		})
	}
}

func TestEditor(t *testing.T) {
	for _, test := range []struct {
		without, with int
		ok            bool
	}{{403, 200, true}, {403, 302, true}, {200, 200, false}, {403, 401, false}, {302, 200, false}} {
		t.Run(fmt.Sprintf("%d-%d", test.without, test.with), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("tkn") == "test" {
					w.WriteHeader(test.with)
					return
				}
				w.WriteHeader(test.without)
			}))
			defer server.Close()
			if err := reachable(t.Context(), server.URL, server.URL+"/?tkn=test"); (err == nil) != test.ok {
				t.Fatal(err)
			}
		})
	}
}

func TestTerminal(t *testing.T) {
	var out strings.Builder
	w := terminal{&out}
	for _, part := range []string{"Hello\tZoé\n", "\x1b[31m\x00\a\r\u009b\u202e", "\xf0", "\x9f\x98\x8a", "\xc2", "\x9b"} {
		if n, err := io.WriteString(w, part); err != nil || n != len(part) {
			t.Fatal(n, err)
		}
	}
	if got := out.String(); got != "Hello\tZoé\n[31m" {
		t.Fatalf("unsafe output %q", got)
	}
}

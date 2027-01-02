package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

// A session has one state file with exactly one byte. Its lock tells whether the session is in use.
const (
	creating byte = 'C' // the download did not finish, clean may delete the volume
	ready    byte = 'R' // the code is saved, only purge or the answer after Ctrl+C deletes it
)

const (
	active      = "active"
	saved       = "saved"
	interrupted = "interrupted"
	incomplete  = "incomplete"
	unknown     = "unknown"
)

var (
	errBusy = errors.New("the session is in use by another clonejail")
	errGone = errors.New("the session was deleted in the meantime")

	validOwner = regexp.MustCompile(`^[a-z2-7]{26}$`)
	ownName    = regexp.MustCompile(`^clonejail-([a-z2-7]{26})-(vm|fetch|work)$`)
	notInName  = regexp.MustCompile(`[^a-z0-9]+`)

	syncFile = (*os.File).Sync // tests replace it, because a real disk does not fail on request
)

func (s session) file() string    { return filepath.Join(s.state, s.owner) }
func (s session) sockets() string { return "/tmp/cj-" + s.owner }

// title is computed from the URL and the owner, so a label with another name is detected.
func (s session) title() string {
	from := source(s.url)
	if s.plain {
		from = origin{repo: s.url}
	}
	url := strings.TrimSuffix(from.repo, "/")
	name := strings.TrimSuffix(url[strings.LastIndex(url, "/")+1:], ".git")
	name = strings.Trim(notInName.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(name) > 40 {
		name = strings.TrimRight(name[:40], "-")
	}
	if name == "" {
		name = "repo"
	}
	if from.branch != "" {
		name += "-" + from.branch
	}
	return name + "-" + s.owner[:min(4, len(s.owner))]
}

func mark(f *os.File, state byte) error {
	_, err := f.WriteAt([]byte{state}, 0)
	return errors.Join(err, syncFile(f))
}

// readMark returns 0 for everything that is not exactly one known byte.
func readMark(f *os.File) byte {
	buf := make([]byte, 2)
	if n, _ := f.ReadAt(buf, 0); n == 1 && (buf[0] == creating || buf[0] == ready) {
		return buf[0]
	}
	return 0
}

// create makes the state file before the volume. The caller keeps it open because it holds the lock.
func (s session) create() (*os.File, error) {
	if err := os.MkdirAll(s.state, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.file(), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = s.flock(f, syscall.LOCK_EX)
	if err == nil {
		err = errors.Join(mark(f, creating), syncDir(s.state))
	}
	if err != nil {
		// No volume exists yet.
		err = errors.Join(fmt.Errorf("cannot save the state of the session, nothing downloaded: %w", err), os.Remove(s.file()))
		f.Close()
		return nil, err
	}
	return f, nil
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// lock never creates the file: a missing one must stay visible as an unknown state.
func (s session) lock(how int) (*os.File, error) {
	mode := os.O_RDWR
	if how == syscall.LOCK_SH {
		mode = os.O_RDONLY
	}
	f, err := os.OpenFile(s.file(), mode, 0)
	if err != nil {
		return nil, err
	}
	if err := s.flock(f, how); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (s session) flock(f *os.File, how int) error {
	// "list" holds a shared lock for a moment, which must not look like a running session.
	deadline := time.Now().Add(time.Second)
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if how == syscall.LOCK_SH || time.Now().After(deadline) {
			return errBusy
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The previous owner of the lock could have deleted the file after we opened it.
	mine, err := f.Stat()
	current, pathErr := os.Lstat(s.file())
	if errors.Is(pathErr, os.ErrNotExist) || err == nil && pathErr == nil && !os.SameFile(mine, current) {
		return errGone
	}
	return errors.Join(err, pathErr)
}

type inventory struct{ containers, volumes map[string]resource }

func (s session) inventory(ctx context.Context) (inventory, error) {
	containers, err := s.resources(ctx, false)
	if err != nil {
		return inventory{}, err
	}
	volumes, err := s.resources(ctx, true)
	return inventory{containers, volumes}, err
}

type entry struct {
	session
	name, status string
	mark         byte
	info         os.FileInfo // of the state file, when it was read
	roles        []string    // resources that exist
	problem      string      // why the state is unknown
}

// inspect decides from the content of the state file and a list. It does not know whether the session is in use.
func (s session) inspect(all inventory, mark byte) entry {
	e := entry{session: s, name: "clonejail-" + s.owner, status: unknown, mark: mark}
	e.url, e.port = "", ""
	if mark == 0 {
		e.problem = "the state file is missing, unreadable or damaged"
	}
	for _, role := range []string{"vm", "fetch", "work"} {
		from := all.containers
		if role == "work" {
			from = all.volumes
		}
		r, ok := from[s.name(role)]
		if !ok {
			continue
		}
		e.roles = append(e.roles, role)
		if !s.owns(r, role) {
			e.problem = "unexpected labels of " + r.ID
			continue
		}
		if role == "work" {
			labels := r.Configuration.Labels
			from := session{owner: s.owner, url: labels["clonejail.url"], port: labels["clonejail.port"]}
			// GitHub is no exception, because 0.5 knew its links already.
			from.plain = from.title() != labels["clonejail.name"] && !githubLink.MatchString(from.url)
			if !validURL.MatchString(from.url) || !validPort(from.port) || from.title() != labels["clonejail.name"] {
				e.problem = "invalid name, URL or port in the labels of " + r.ID
				continue
			}
			e.name, e.url, e.port, e.plain = from.title(), from.url, from.port, from.plain
		}
	}
	hasCode := slices.Contains(e.roles, "work")
	switch {
	case e.problem != "":
	case mark == creating || !hasCode:
		// Without a volume only the rest of a deletion is left.
		e.status = incomplete
	case len(e.roles) > 1:
		e.status = interrupted
	default:
		e.status = saved
	}
	return e
}

// entries is only for display and selection. Before a change, hold reads everything again under the lock.
func (s session) entries(ctx context.Context) ([]entry, error) {
	// The list comes before the files: a new session creates its file first, so it never looks like a foreign volume.
	all, err := s.inventory(ctx)
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(s.state)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	owners := map[string]bool{}
	for _, file := range files {
		if validOwner.MatchString(file.Name()) {
			owners[file.Name()] = true
		}
	}
	var entries []entry
	for _, found := range []map[string]resource{all.containers, all.volumes} {
		for id, r := range found {
			if match := ownName.FindStringSubmatch(id); match != nil {
				owners[match[1]] = true
			} else if r.Configuration.Labels["clonejail.owner"] != "" {
				entries = append(entries, entry{name: printable(id), status: unknown, problem: "the name does not match the labels"})
			}
		}
	}
	for owner := range owners {
		one := s
		one.owner = owner
		f, err := one.lock(syscall.LOCK_SH)
		var content byte
		var info os.FileInfo
		if err == nil {
			content = readMark(f)
			info, _ = f.Stat()
			f.Close()
		}
		e := one.inspect(all, content)
		e.info = info
		if errors.Is(err, errBusy) {
			e.status, e.problem = active, ""
		}
		entries = append(entries, e)
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.name, b.name) })
	return entries, nil
}

// hold takes the lock first and reads the state after it. The caller closes the file.
func (s session) hold(ctx context.Context) (*os.File, entry, error) {
	f, err := s.lock(syscall.LOCK_EX)
	if err != nil {
		return nil, entry{}, err
	}
	all, err := s.inventory(ctx)
	if err != nil {
		f.Close()
		return nil, entry{}, err
	}
	return f, s.inspect(all, readMark(f)), nil
}

func (s session) pick(ctx context.Context, name string) (entry, error) {
	entries, err := s.entries(ctx)
	if err != nil {
		return entry{}, err
	}
	var exact, partial []entry
	for _, e := range entries {
		if e.name == name {
			exact = append(exact, e)
		}
		if strings.HasPrefix(e.name, name) {
			partial = append(partial, e)
		}
	}
	if len(exact) == 0 {
		exact = partial
	}
	switch len(exact) {
	case 0:
		return entry{}, fmt.Errorf("no session %s\nShow all with: clonejail list", name)
	case 1:
		return exact[0], nil
	}
	var names []string
	for _, e := range exact {
		names = append(names, e.name)
	}
	return entry{}, fmt.Errorf("%s matches more than one session: %s", name, strings.Join(names, ", "))
}

func (e entry) refuse() error {
	switch e.status {
	case active:
		return fmt.Errorf("%s: %w", e.name, errBusy)
	case incomplete:
		return fmt.Errorf("%s is incomplete and cannot be opened\nRemove it with: clonejail clean", e.name)
	}
	return fmt.Errorf("the state of %s is unknown: %s\nNothing was changed. See: clonejail doctor", e.name, e.problem)
}

// checkForList starts the service only for a person. The completions call list too, and the Tab key must not start a service.
func (s session) checkForList(ctx context.Context) error {
	if s.out.tty {
		return s.ensureService(ctx)
	}
	return s.available(ctx)
}

func (s session) list(ctx context.Context) error {
	if err := s.checkForList(ctx); err != nil {
		return err
	}
	entries, err := s.entries(ctx)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(s.out, "No sessions.")
		return nil
	}
	var text strings.Builder
	table := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tSTATE\tPORT\tURL")
	for _, e := range entries {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", e.name, e.status, e.port, e.url)
	}
	table.Flush()
	fmt.Fprint(s.out, text.String())
	return nil
}

func (s session) reopen(stop stops, name, port string) error {
	if err := s.ensureService(stop.first); err != nil {
		return err
	}
	chosen, err := s.pick(stop.first, name)
	if err != nil {
		return err
	}
	if chosen.status != saved && chosen.status != interrupted {
		return chosen.refuse()
	}
	f, e, err := chosen.hold(stop.first)
	if err != nil {
		return fmt.Errorf("%s: %w", chosen.name, err)
	}
	defer f.Close()
	if e.status != saved && e.status != interrupted {
		return e.refuse()
	}
	// Only under the lock, because before it clean --all does not see the session and can delete the image.
	if found, err := s.hasImage(stop.first); err != nil {
		return err
	} else if !found {
		return errors.New("the image is missing and open downloads nothing\nBuild it with: clonejail update")
	}
	// The R that was read can exist only in memory after an earlier failed Sync. A new write makes it durable.
	if err := mark(f, ready); err != nil {
		return fmt.Errorf("cannot save the state of %s, not opened, the code is kept: %w", e.name, err)
	}
	if err := e.removeVMs(); err != nil {
		return err
	}
	if port != "" {
		e.port = port
	}
	return e.edit(stop)
}

// clean never deletes saved code. When the images are unclear, it still removes the leftovers of sessions.
// With all, it also removes the images that it keeps otherwise, for example the current one.
func (s session) clean(stop stops, all bool) error {
	if err := s.ensureService(stop.first); err != nil {
		return err
	}
	entries, err := s.entries(stop.first)
	if err != nil {
		return err
	}
	var selected []entry
	for _, e := range entries {
		if e.status == interrupted || e.status == incomplete {
			selected = append(selected, e)
		}
	}
	images, skipped, err := s.unusedImages(stop.first, all)
	if stop.first.Err() != nil {
		return context.Cause(stop.first)
	}
	unclear, kind := "old images", "old image"
	if all {
		unclear, kind = "the images", "image"
		for _, reason := range skipped {
			s.out.warn("Kept %s", reason)
		}
	}
	if err != nil {
		err = fmt.Errorf("%s were not checked, no image was deleted: %w", unclear, err)
	}
	if len(selected)+len(images) == 0 {
		if err == nil {
			s.out.done("Nothing to clean")
		}
		return err
	}
	if err != nil {
		s.out.warn("%v", err)
		err = errors.New("no image was deleted, the reason is above the question")
	}
	// The session itself can stay, so the question names only its leftovers.
	var what []string
	if len(images) > 0 {
		number := count(len(images), kind)
		if all {
			number += " of clonejail"
		}
		what = append(what, number)
	}
	if len(selected) > 0 {
		what = append(what, "the leftovers of "+count(len(selected), "session"))
	}
	return s.removeAll(stop, selected, images, all, false, "Remove "+strings.Join(what, " and ")+"? Saved code is kept. [y/N] ", err)
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// purge deletes saved code too, of one session or of all.
func (s session) purge(stop stops, name string) error {
	if err := s.ensureService(stop.first); err != nil {
		return err
	}
	if name != allSessions {
		e, err := s.pick(stop.first, name)
		if err != nil {
			return err
		}
		if e.status == active || e.status == unknown {
			return e.refuse()
		}
		return s.removeAll(stop, []entry{e}, nil, false, true, "Delete this session with its code? [y/N] ", nil)
	}
	entries, err := s.entries(stop.first)
	if err != nil {
		return err
	}
	var selected []entry
	for _, e := range entries {
		if e.status == active || e.status == unknown {
			s.out.warn("Skipped %s: %s", e.name, e.status)
			continue
		}
		selected = append(selected, e)
	}
	if len(selected) == 0 {
		s.out.done("Nothing to purge")
		return nil
	}
	return s.removeAll(stop, selected, nil, false, true, fmt.Sprintf("Delete all listed sessions (%d) with their code? [y/N] ", len(selected)), nil)
}

// removeAll deletes the code of the sessions only with code. With all, the images need not be old.
// It gets in failed a problem from before the question. It counts only after y, because the answer no is no error.
func (s session) removeAll(stop stops, selected []entry, images []imageRow, all, code bool, question string, failed error) error {
	var lists []string
	var rows [][]cell
	for _, e := range selected {
		state, removes := cell{yellow, e.status}, cell{red, "everything"}
		if e.status == saved {
			state.color = ""
		}
		if !code && e.status == interrupted {
			removes = cell{"", "VM, the code is kept"}
		}
		rows = append(rows, []cell{{cyan, e.name}, state, {"", e.url}, removes})
	}
	if len(rows) > 0 {
		lists = append(lists, s.out.table("Sessions", []string{"NAME", "STATE", "URL", "REMOVES"}, rows))
	}
	if len(images) > 0 {
		lists = append(lists, s.describe(stop.first, images))
	}
	if _, err := fmt.Fprintln(s.out, strings.Join(lists, "\n")); err != nil {
		return fmt.Errorf("the list cannot be shown, nothing removed: %w", err)
	}
	if !s.interactive() {
		return errors.New("the question before a removal needs a terminal, nothing removed")
	}
	if answer, _ := s.ask(stop.first, question); answer != "y" {
		fmt.Fprintln(s.out, "Nothing removed.")
		return context.Cause(stop.first) // nil after an answer
	}
	for _, e := range selected {
		if stop.first.Err() != nil {
			return errors.Join(failed, context.Cause(stop.first))
		}
		if err := e.tidy(code); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", e.name, err))
			continue
		}
		s.out.result("Removed %s", e.name)
	}
	for i, image := range images {
		if stop.first.Err() != nil {
			return errors.Join(failed, context.Cause(stop.first))
		}
		name := image.Configuration.Name
		removed, err := s.removeImage(image, all)
		if errors.Is(err, errUndecided) { // the others would wait for the same reason
			for _, next := range images[i+1:] {
				name += ", " + shortName(next.Configuration.Name)
			}
			return errors.Join(failed, fmt.Errorf("%s: %w", shortName(name), err))
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", shortName(name), err))
		} else if removed {
			s.out.result("Removed %s", shortName(name))
		}
	}
	return failed
}

// tidy deletes the code only on request or when the download never finished.
func (e entry) tidy(code bool) error {
	f, now, err := e.hold(context.Background())
	if err != nil {
		return err
	}
	defer f.Close()
	// The state alone is not enough: every open writes R again, so the time shows a session that was used and saved.
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if now.status != e.status || now.mark != e.mark || !os.SameFile(info, e.info) || !info.ModTime().Equal(e.info.ModTime()) {
		return errors.New("the session was used or changed in the meantime, nothing removed")
	}
	if code || now.mark == creating {
		return now.deleteAll()
	}
	if err := now.removeVMs(); err != nil {
		return err
	}
	if err := now.require(context.Background(), "work"); err != missing {
		return err
	}
	return os.Remove(now.file())
}

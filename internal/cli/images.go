package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Apple container puts this before the name of a local image.
const repository = "docker.io/library/"

// ownImage matches only names that imageTag can return, so an image that the owner tagged by hand stays.
var ownImage = regexp.MustCompile(`^docker\.io/library/clonejail:[0-9a-f]{12}$`)

// builtAs is the annotation with the name that an image got from its build. It stays the same for a second tag.
const builtAs = "com.apple.containerization.image.name"

// builtAt is the annotation with the date of the build. The field creationDate has the date of the last layer, and that one can be
// much older when all layers come from the cache.
const builtAt = "org.opencontainers.image.created"

type imageRow struct {
	Configuration struct {
		Name       string
		Descriptor struct {
			Digest      string
			Annotations map[string]string
		}
	}
	Variants []struct{ Size uint64 }

	kept string // why clean without --all keeps it, empty for an old image
}

// size is the size of the packed layers. On the disk an image needs more, because Apple container keeps an unpacked copy too.
func (r imageRow) size() (bytes uint64) {
	for _, v := range r.Variants {
		bytes += v.Size
	}
	return bytes
}

// built returns false when the date is missing or invalid.
func (r imageRow) built() (time.Time, bool) {
	date, err := time.Parse(time.RFC3339, r.Configuration.Descriptor.Annotations[builtAt])
	return date, err == nil
}

// same returns false after a new build under the same name. The digest alone is not enough, because it can stay the same when all layers
// come from the cache.
func (r imageRow) same(other imageRow) bool {
	a, b := r.Configuration, other.Configuration
	return a.Name == b.Name && a.Descriptor.Digest == b.Descriptor.Digest && a.Descriptor.Annotations[builtAt] == b.Descriptor.Annotations[builtAt]
}

// images returns all images by their full name. An error means unknown, never "nothing there".
func (s session) images(ctx context.Context) (map[string]imageRow, error) {
	var buf strings.Builder
	if err := s.container(ctx, short, &buf, "image", "list", "--format", "json"); err != nil {
		return nil, fmt.Errorf("cannot list images: %w", err)
	}
	var rows []imageRow
	if err := json.Unmarshal([]byte(buf.String()), &rows); err != nil {
		return nil, fmt.Errorf("invalid image list: %w", err)
	}
	found := map[string]imageRow{}
	for _, row := range rows {
		name := row.Configuration.Name
		if _, seen := found[name]; name == "" || seen || row.Configuration.Descriptor.Digest == "" {
			return nil, errors.New("incomplete image list")
		}
		found[name] = row
	}
	// The list with details can be null, it leaves out an image that cannot be read, and with another default registry the full name is different.
	// The short list comes second, so that an image which disappears in between is no error.
	tags, err := s.imageTags(ctx)
	if err != nil {
		return nil, err
	}
	for _, tag := range tags {
		if _, ok := found[repository+tag]; !ok && ownImage.MatchString(repository+tag) {
			return nil, fmt.Errorf("the list of images has no details of %s", tag)
		}
	}
	return found, nil
}

// imageSpace returns the space of all images on the disk. Apple container does not tell it for a single image.
func (s session) imageSpace(ctx context.Context) (uint64, error) {
	var buf strings.Builder
	if err := s.container(ctx, short, &buf, "system", "df", "--format", "json"); err != nil {
		return 0, err
	}
	var usage struct{ Images struct{ SizeInBytes *uint64 } }
	if err := json.Unmarshal([]byte(buf.String()), &usage); err != nil {
		return 0, err
	}
	if usage.Images.SizeInBytes == nil {
		return 0, errors.New("no size in the answer of Apple container")
	}
	return *usage.Images.SizeInBytes, nil
}

// readable uses decimal units, like Apple container and the Finder.
func readable(bytes uint64) string {
	if bytes < 1e9 {
		return fmt.Sprintf("%.0f MB", float64(bytes)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
}

// cells returns the first three columns of a table of images.
func (r imageRow) cells() (name, built, packed string) {
	name, built, packed = shortName(r.Configuration.Name), "unknown", "unknown"
	if date, ok := r.built(); ok {
		built = date.Local().Format("2006-01-02 15:04")
	}
	if size := r.size(); size > 0 {
		packed = readable(size)
	}
	return name, built, packed
}

// relation compares an image of clonejail with the current one. It is empty for an image that was built before it.
func relation(images map[string]imageRow, name string) string {
	current, exists := images[repository+imageTag()]
	limit, dated := current.built()
	date, ok := images[name].built()
	switch {
	case name == repository+imageTag():
		return "current image"
	case !exists:
		return "no current image"
	case !dated:
		return "no date of the current image"
	case !ok:
		return "no date"
	case !date.Before(limit):
		return "built later"
	}
	return ""
}

// byAge puts the oldest image first.
func byAge(a, b imageRow) int {
	first, _ := a.built()
	second, _ := b.built()
	return cmp.Or(first.Compare(second), strings.Compare(a.Configuration.Name, b.Configuration.Name))
}

// showImages changes nothing. It does not look at containers, so the note does not say what clean would remove.
func (s session) showImages(ctx context.Context) error {
	if err := s.checkForList(ctx); err != nil {
		return err
	}
	images, err := s.images(ctx)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		return err
	}
	var own []imageRow
	for name, row := range images {
		if ownImage.MatchString(name) {
			own = append(own, row)
		}
	}
	if len(own) == 0 {
		fmt.Fprintln(s.out, "No images of clonejail.")
		return nil
	}
	slices.SortFunc(own, byAge)
	var rows [][]cell
	for _, image := range own {
		name, built, packed := image.cells()
		note := cmp.Or(relation(images, image.Configuration.Name), "built earlier")
		rows = append(rows, []cell{{cyan, name}, {"", built}, {"", packed}, {"", note}})
	}
	space := s.spaceLine(ctx)
	// Without this check, Ctrl+C would look like a problem with the space and end with the status 0.
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	fmt.Fprint(s.out, s.out.table("Images", []string{"NAME", "BUILT", "PACKED", "NOTE"}, rows)+"\n"+space)
	if _, exists := images[repository+imageTag()]; !exists {
		fmt.Fprintln(s.out)
		s.out.warn("The current image is missing, build it with: clonejail update")
	}
	return nil
}

// spaceLine is the line below a table of images. They can share layers, so a sum of the packed sizes would promise too much space.
func (s session) spaceLine(ctx context.Context) string {
	space, err := s.imageSpace(ctx)
	if err != nil {
		return "  " + s.out.paint(yellow, fmt.Sprintf("Cannot check the space of the images: %v", err)) + "\n"
	}
	return fmt.Sprintf("  All images of Apple container use %s, unpacked copies included.\n", s.out.paint(bold+white, readable(space)))
}

// describe returns the lists of images above the question of clean. The date can warn about an image that another version still needs.
// The sizes only inform, so a missing one does not stop the removal.
func (s session) describe(ctx context.Context, images []imageRow) string {
	var old, others [][]cell
	needed := false
	for _, image := range images {
		name, built, packed := image.cells()
		if image.kept == "" {
			old = append(old, []cell{{cyan, name}, {"", built}, {"", packed}})
		} else {
			others = append(others, []cell{{yellow, name}, {yellow, built}, {yellow, packed}, {yellow, image.kept}})
			needed = needed || name == imageTag()
		}
	}
	var parts []string
	if len(old) > 0 {
		parts = append(parts, s.out.table("Old images", []string{"NAME", "BUILT", "PACKED"}, old))
	}
	if len(others) > 0 {
		parts = append(parts, s.out.table("Images that only --all removes", []string{"NAME", "BUILT", "PACKED", "NOTE"}, others))
	}
	parts = append(parts, s.spaceLine(ctx))
	if needed {
		parts = append(parts, s.out.paint(yellow, "!")+" Without the current image, open and new sessions need a new build and your consent to the license.\n")
	}
	return strings.Join(parts, "\n")
}

// candidates returns the images of clonejail that were built before the current one. One that was built later can belong to another version.
// After an update the image of another version can be outdated too, so the list above the question shows the dates.
// With all, it returns the other images of clonejail too. Skipped has the reason for each one that even then must stay.
func (s session) candidates(ctx context.Context, all bool) (found map[string]imageRow, skipped []string, err error) {
	images, err := s.images(ctx)
	if err != nil {
		return nil, nil, err
	}
	current, exists := images[repository+imageTag()]
	if !all {
		if !exists {
			return nil, nil, nil // there is nothing to compare with
		}
		if _, dated := current.built(); !dated {
			return nil, nil, fmt.Errorf("%s has no date of its build", imageTag())
		}
	}
	builds := map[string][]string{}
	for name, row := range images {
		build := row.Configuration.Descriptor.Annotations[builtAs]
		builds[build] = append(builds[build], name)
	}
	found = map[string]imageRow{}
	for name, row := range images {
		if !ownImage.MatchString(name) {
			continue
		}
		row.kept = relation(images, name)
		if row.kept != "" && !all {
			continue
		}
		// An image whose annotation has another name is a second tag that somebody added.
		// "image delete" looks for the annotation before the name, so for the first tag it could delete the second one.
		if build := row.Configuration.Descriptor.Annotations[builtAs]; build != "" && build != name {
			skipped = append(skipped, fmt.Sprintf("%s: it is a second tag of %s", shortName(name), printable(shortName(build))))
			continue
		}
		var tags []string
		for _, other := range builds[name] {
			if other != name {
				tags = append(tags, printable(shortName(other)))
			}
		}
		if len(tags) > 0 {
			slices.Sort(tags)
			skipped = append(skipped, fmt.Sprintf("%s: it has a second tag, %s", shortName(name), strings.Join(tags, ", ")))
			continue
		}
		found[name] = row
	}
	return found, skipped, nil
}

// oldImages returns the outdated images that nothing uses, the oldest first. An error means that no image can be deleted.
func (s session) oldImages(ctx context.Context) ([]imageRow, error) {
	old, _, err := s.unusedImages(ctx, false)
	return old, err
}

// unusedImages returns the candidates that no container uses and no active session can need, the old ones first. Skipped is for clean --all, which tells why an image stays.
func (s session) unusedImages(ctx context.Context, all bool) (unused []imageRow, skipped []string, err error) {
	images, skipped, err := s.candidates(ctx, all)
	if err != nil || len(images) == 0 {
		return nil, skipped, err // containers and sessions do not matter when there is nothing to delete
	}
	containers, err := s.resources(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	used := map[string]bool{}
	for id, r := range containers {
		image := r.Configuration.Image
		if image.Reference == "" || image.Descriptor.Digest == "" {
			return nil, nil, fmt.Errorf("the image of the container %s is unknown", printable(id))
		}
		used[image.Reference], used[image.Descriptor.Digest] = true, true
	}
	// After the list of containers, so that a VM which starts or ends in between is noticed.
	entries, err := s.entries(ctx)
	if err != nil {
		return nil, nil, err
	}
	busy := false
	for _, e := range entries {
		busy = busy || e.status == active
		_, runs := containers[e.session.name("vm")]
		_, downloads := containers[e.session.name("fetch")]
		if e.status == active && !runs && !downloads {
			again := "clonejail clean"
			if all {
				again += " " + allImages
			}
			return nil, nil, fmt.Errorf("%s is active without a VM, so its image is unknown. It starts, or it waits for an answer in its terminal\nThen run again: %s", e.name, again)
		}
	}
	for name, row := range images {
		if used[name] || used[row.Configuration.Descriptor.Digest] {
			skipped = append(skipped, shortName(name)+": a container uses it")
			continue
		}
		// The VM of an active session can be a leftover with an old image. Then open removes it and starts one with the current image.
		if busy && name == repository+imageTag() {
			skipped = append(skipped, shortName(name)+": an active session can need it")
			continue
		}
		unused = append(unused, row)
	}
	slices.Sort(skipped)
	slices.SortFunc(unused, func(a, b imageRow) int {
		if (a.kept == "") != (b.kept == "") {
			if a.kept == "" {
				return -1
			}
			return 1
		}
		return byAge(a, b)
	})
	return unused, skipped, nil
}

// errUndecided means that no image can be deleted now, and not only this one.
var errUndecided = errors.New("not deleted")

// removeImage returns false when the image was already gone. Like for a VM, a stopped terminal must not delay the confirmation.
func (s session) removeImage(image imageRow, all bool) (removed bool, err error) {
	err = s.quietly(func(quiet session) error {
		removed, err = quiet.removeImageNow(image, all)
		return err
	})
	return removed, err
}

// removeImageNow decides again from new lists, and only about the image that was shown above the question.
func (s session) removeImageNow(image imageRow, all bool) (bool, error) {
	name := image.Configuration.Name
	// Like the removal of a VM, it does not stop at Ctrl+C.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	free, _, err := s.unusedImages(ctx, all)
	if err != nil {
		return false, fmt.Errorf("%w: %w", errUndecided, err)
	}
	unused := slices.ContainsFunc(free, image.same)
	var reason error
	if unused {
		// force only ignores an image that another clean has just deleted.
		reason = s.container(ctx, time.Minute, io.Discard, "image", "delete", "--force", name)
	}
	// A new list confirms the removal, even when delete failed.
	left, err := s.images(ctx)
	if err != nil {
		return false, errors.Join(err, reason)
	}
	if _, remains := left[name]; !remains {
		if reason != nil {
			s.out.warn("%s is gone, but its deletion reported an error, so its space may not be free: %v", shortName(name), reason)
		}
		return unused, nil
	}
	if !unused {
		return false, errors.New("the image was used or changed in the meantime, not deleted")
	}
	return false, errors.Join(fmt.Errorf("the image still exists. Delete it with: container image delete %s", shortName(name)), reason)
}

func shortName(image string) string { return strings.TrimPrefix(image, repository) }

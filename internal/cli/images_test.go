package cli

import (
	"strings"
	"testing"
)

func TestImages(t *testing.T) {
	const newTag, undated, second = "clonejail:aaaaaaaaaaaa", "clonejail:bbbbbbbbbbbb", "clonejail:cccccccccccc"
	const space = "\n  All images of Apple container use 28.6 GB, unpacked copies included.\n"
	const missing = "\n! The current image is missing, build it with: clonejail update\n"
	only := "Images (1)\n  NAME                    BUILT             PACKED  NOTE\n  " + imageTag() + "  2026-01-10 09:00  687 MB  current image\n"
	for _, test := range []struct {
		name, fault string
		prepare     func(f fixture)
		want        string
	}{
		{"only the current one", "", func(fixture) {}, only + space},
		{"all kinds", "", func(f fixture) {
			f.image(oldTag, oldDate)
			f.image(newTag, newDate)
			f.putImage(fakeImage{fakeRepository + undated, "sha256:b", "", "", oldDate})
			f.putImage(fakeImage{fakeRepository + second, "sha256:" + oldTag, oldDate, fakeRepository + oldTag, oldDate})
			f.image("clonejail:mine", oldDate) // not from a build of clonejail
		}, "Images (5)\n  NAME                    BUILT             PACKED  NOTE\n" +
			"  " + undated + "  unknown           687 MB  no date\n" +
			"  " + oldTag + "  2026-01-02 09:00  687 MB  built earlier\n" +
			"  " + second + "  2026-01-02 09:00  687 MB  built earlier\n" +
			"  " + imageTag() + "  2026-01-10 09:00  687 MB  current image\n" +
			"  " + newTag + "  2026-01-11 09:00  687 MB  built later\n" + space},
		{"no space", "df-fail", func(fixture) {}, only + "\n  Cannot check the space of the images: exit status 1\n"},
		{"no current image", "absent", func(f fixture) { f.image(oldTag, oldDate) },
			"Images (1)\n  NAME                    BUILT             PACKED  NOTE\n  " + oldTag + "  2026-01-02 09:00  687 MB  no current image\n" + space + missing},
		{"none", "absent", func(fixture) {}, "No images of clonejail.\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := setup(t, test.fault)
			t.Setenv("TZ", "Asia/Tokyo")
			test.prepare(f)
			if status, out, msg := run("images"); status != 0 || out != test.want || msg != "" {
				t.Errorf("status %d, stderr %q\nwant %q\ngot  %q", status, msg, test.want, out)
			}
			for _, call := range strings.Split(strings.TrimSpace(f.get("calls")), "\n") {
				if !strings.HasPrefix(call, "system status") && !strings.HasPrefix(call, "system df") && !strings.HasPrefix(call, "image list") {
					t.Errorf("more than a list: %s", call)
				}
			}
		})
	}
}

func TestImagesUnknown(t *testing.T) {
	for _, fault := range []string{"images-fail", "images-null", "images-duplicate", "images-incomplete", "images-type", "images-current-unreadable"} {
		t.Run(fault, func(t *testing.T) {
			setup(t, fault)
			if status, out, msg := run("images"); status != 1 || out != "" || !strings.Contains(msg, "image") {
				t.Errorf("status %d, stdout %q, stderr %q", status, out, msg)
			}
		})
	}
}

// A script must not continue after Ctrl+C, and an interrupted check is no problem of Apple container.
func TestImagesInterrupted(t *testing.T) {
	for _, stage := range []string{"images", "df"} {
		t.Run(stage, func(t *testing.T) {
			f := setup(t, "hang-"+stage)
			c := f.console(t, "images")
			f.wait(t, "waiting")
			c.press(t, "\x03")
			status, out := c.end(t), c.String()
			if status != 1 || !strings.Contains(out, "stopped by signal: interrupt") || strings.Contains(out, "Images (") || strings.Contains(out, "Cannot check") {
				t.Errorf("status %d, %s", status, out)
			}
		})
	}
}

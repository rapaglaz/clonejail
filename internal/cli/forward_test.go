package cli

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// failingListener fails once, like a Mac that has no free file descriptor for a moment.
type failingListener struct {
	net.Listener
	failed bool
}

func (l *failingListener) Accept() (net.Conn, error) {
	if !l.failed {
		l.failed = true
		return nil, &net.OpError{Op: "accept", Net: "tcp4", Err: os.NewSyscallError("accept", syscall.EMFILE)}
	}
	return l.Listener.Accept()
}

func TestForwardAfterError(t *testing.T) {
	// The path of a socket has a short limit, and the one of t.TempDir can be longer.
	dir, err := os.MkdirTemp("/tmp", "cj-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "s")
	vm, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer vm.Close()
	go func() {
		for c, err := vm.Accept(); err == nil; c, err = vm.Accept() {
			io.WriteString(c, "ready")
			c.Close()
		}
	}()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ended := make(chan struct{})
	go func() { defer close(ended); forward(&failingListener{Listener: l}, path) }()
	c, err := net.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if got, err := io.ReadAll(c); string(got) != "ready" {
		t.Fatalf("no connection after one failed accept: %q, %v", got, err)
	}
	l.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("continues after the end of the session")
	}
}

// The sockets of the VM have no listener here, so the editor never answers.
func TestSilentEditor(t *testing.T) {
	f := setup(t, "silent-editor")
	cmd, out := f.child(t, freePort(t))
	if err := cmd.Wait(); err == nil || f.get("token") == "" || f.get("opened") != "" {
		t.Fatal(err, out)
	}
	if text := out.String(); !strings.Contains(text, "✗ the editor did not answer within 2 seconds\n") || strings.Contains(text, "deadline exceeded") {
		t.Fatal(text)
	}
	f.left(t, "work")
	if f.states() != "R" {
		t.Fatal("code not saved", f.states())
	}
}

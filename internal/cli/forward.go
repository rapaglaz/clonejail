package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func forward(l net.Listener, path string) {
	for c, err := l.Accept(); err == nil; c, err = l.Accept() {
		go func(c net.Conn) {
			defer c.Close()
			u, err := net.Dial("unix", path)
			if err != nil {
				return
			}
			defer u.Close()
			go func() { io.Copy(u, c); u.(*net.UnixConn).CloseWrite() }()
			io.Copy(c, u)
		}(c)
	}
}

// Tests shorten them.
var (
	watchInterval = 3 * time.Second
	redirectLimit = 30 * time.Second // for a browser that never asks
	editorAnswer  = 5 * time.Second
)

var errVMStopped = errors.New("the VM stopped on its own")

func stopped(vm resource, err error) bool {
	return err == missing || err == nil && vm.Status.State == "stopped"
}

// askEditor returns nil when the editor answers. bridge.js closes the connection without an answer when nobody listens behind it.
func (s session) askEditor(ctx context.Context) error {
	client := http.Client{Timeout: editorAnswer, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", s.sockets()+"/web.sock")
	}}}
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://editor/", nil)
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

// whyEnded finds the reason when the command of the editor ended with failure. The status alone proves nothing: it is 137
// for a killed editor, a killed VM and a killed command on the Mac. It returns nil when the editor may still work, because the
// end of the session deletes the VM with unsaved changes.
func (s session) whyEnded(ctx context.Context, failure error) error {
	quiet := s
	quiet.out = newScreen(io.Discard)
	proven := true
	// One lost connection proves nothing, and the list can show the end of a VM a moment after its processes are gone.
	for range 10 {
		silence := s.askEditor(ctx)
		if silence == nil {
			return nil
		}
		vm, err := quiet.find(ctx, "vm")
		if stopped(vm, err) {
			return errVMStopped
		}
		if err != nil || !errors.Is(silence, io.EOF) && !errors.Is(silence, syscall.ECONNRESET) {
			proven = false
		}
		if ctx.Err() != nil || os.IsTimeout(silence) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !proven {
		return nil
	}
	if failure == nil {
		return errors.New("the editor stopped on its own")
	}
	return fmt.Errorf("the editor stopped on its own: %w", failure)
}

// watch returns when a list proves that the VM ended. The end of the command of the editor is noticed earlier, but this
// command can also fail alone, and then only the list is left.
func (s session) watch(ctx context.Context) error {
	quiet := s
	quiet.out = newScreen(io.Discard)
	warned := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(watchInterval):
		}
		vm, err := quiet.find(ctx, "vm")
		if stopped(vm, err) {
			return errVMStopped
		}
		if err != nil && ctx.Err() == nil && !warned {
			warned = true
			s.out.warn("Cannot check the VM, the session continues: %v", err)
		}
	}
}

// listen takes another free port when somebody on the Mac uses this one. Listening alone does not show it: macOS
// allows 127.0.0.1:4200 next to a program on *:4200, whose address would then lead into the VM.
func listen(port string) (net.Listener, error) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), time.Second); err == nil {
			c.Close()
			return net.Listen("tcp4", "127.0.0.1:0")
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if errors.Is(err, syscall.EADDRINUSE) {
		return net.Listen("tcp4", "127.0.0.1:0")
	}
	return l, err
}

func (s session) serve(ctx context.Context) error {
	var web, app string
	for _, p := range []struct{ name, port string }{{"app", s.port}, {"web", "0"}} {
		l, err := listen(p.port)
		if err != nil {
			return err
		}
		defer l.Close()
		go forward(l, s.sockets()+"/"+p.name+".sock")
		web = "http://" + l.Addr().String() + "/"
		if p.name == "app" {
			app = web
		}
	}
	link := web + "?tkn=" + s.token
	if err := reachable(ctx, web, link); err != nil {
		return err
	}
	if app != "http://127.0.0.1:"+s.port+"/" {
		s.out.warn("Port %s is in use on the Mac, so the application gets another address there. In the VM it still uses %s.", s.port, s.port)
	}
	// One write, so that the log of the VM cannot come between the lines.
	fmt.Fprintf(s.out, "\n%s\n%s\n%s\n\n", s.out.paint(bold+cyan, "Editor "+link), s.out.paint(bold+cyan, "App "+app),
		s.out.paint(bold, "Ctrl+C deletes the VM and asks about the code. Save open files first."))
	if s.browser.name == "" {
		b, system, ok := systemBrowser(ctx)
		if ctx.Err() != nil {
			return nil // the session ends, so no browser was chosen
		}
		if !ok && system != "" {
			s.out.warn("%s is not supported, so clonejail uses %s. Choose another one with --browser or %s.", system, b.app, browserVariable)
		} else if !ok {
			s.out.warn("The default browser of macOS is unknown, so clonejail uses %s.", b.app)
		}
		s.browser = b
	}
	if s.browser.app == "" {
		return s.watch(ctx)
	}
	// A single redirect keeps the token out of the process list.
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	path := "/" + rand.Text()
	mux := http.NewServeMux()
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: mux}
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		if l.Close() != nil {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// Without this cookie the editor takes the language of the browser. Cookies ignore the port.
		http.SetCookie(w, &http.Cookie{Name: "vscode.nls.locale", Value: "en", Path: "/"})
		http.Redirect(w, r, link, http.StatusFound)
	})
	go server.Serve(l)
	defer server.Close()
	defer time.AfterFunc(redirectLimit, func() { server.Close() }).Stop()
	// Without a limit, an "open" that hangs would keep the session from noticing the end of the VM.
	limit, cancel := context.WithTimeout(ctx, redirectLimit)
	defer cancel()
	opener := exec.CommandContext(limit, "open", s.browser.args("http://"+l.Addr().String()+path)...)
	// Ctrl+C must reach only clonejail. Otherwise "open" can fail before the session knows that it ends.
	opener.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := opener.Run(); err != nil && ctx.Err() == nil {
		s.out.warn("Cannot open %s. Use the link in a private window.", s.browser.app)
	}
	return s.watch(ctx)
}

func reachable(ctx context.Context, web, link string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, url := range []string{web, link} {
		for ctx.Err() == nil {
			req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				code := resp.StatusCode
				if url == web && code != 403 || url == link && code != 200 && code != 302 {
					return fmt.Errorf("unexpected editor status %d", code)
				}
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	return ctx.Err()
}

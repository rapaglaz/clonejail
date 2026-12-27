package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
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
)

// watch returns when a list proves that the VM ended. The log cannot tell: "logs --follow" of Apple container 1.8.0
// keeps running after the end of the VM.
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
		if err == missing || err == nil && vm.Status.State == "stopped" {
			return errors.New("the VM stopped on its own")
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
	block := "\n" + s.out.paint(bold+cyan, "Editor "+link) + "\n" + s.out.paint(bold+cyan, "App "+app) + "\n"
	if s.interactive() {
		hint := "Enter shows the links and opens the editor again."
		if s.browser.name == "none" {
			hint = "Enter shows the links again."
		}
		block += s.out.paint(bold, hint) + "\n"
	}
	block += s.out.paint(bold, "Ctrl+C deletes the VM and asks about the code. Save open files first.") + "\n\n"
	// One write, so that the log of the VM cannot come between the lines.
	fmt.Fprint(s.out, block)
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
	if err := s.openBrowser(ctx, link); err != nil {
		return err
	}
	defer s.onEnter(ctx, func(ctx context.Context) {
		fmt.Fprint(s.out, block)
		if err := s.openBrowser(ctx, link); err != nil {
			s.out.warn("Cannot open the editor again: %v. Use the link in a private window.", err)
		}
	})()
	return s.watch(ctx)
}

// openBrowser makes a new redirect for each call. It keeps the token out of the process list, and it works only once, because
// its own address is visible there.
func (s session) openBrowser(ctx context.Context, link string) error {
	if s.browser.app == "" {
		return nil
	}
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
	// The redirect must still answer after the return.
	limit, cancel := context.WithTimeout(ctx, redirectLimit)
	context.AfterFunc(limit, func() { cancel(); server.Close() })
	// Without a limit, an "open" that hangs would keep the session from noticing the end of the VM.
	opener := exec.CommandContext(limit, "open", s.browser.args("http://"+l.Addr().String()+path)...)
	// Ctrl+C must reach only clonejail. Otherwise "open" can fail before the session knows that it ends.
	opener.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := opener.Run(); err != nil && ctx.Err() == nil {
		s.out.warn("Cannot open %s. Use the link in a private window.", s.browser.app)
	}
	return nil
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

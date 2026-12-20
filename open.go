package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const reportFile = "report.html"

// servedFiles is an allowlist so the cached PR data is not exposed.
var servedFiles = map[string]string{
	"/":             reportFile,
	"/report.html":  reportFile,
	"/report.md":    "report.md",
	"/summary.json": "summary.json",
}

var errNoDisplay = errors.New("no graphical session found")

/*
openBrowser hands the target to the desktop's default handler. On Linux it
refuses without a display: xdg-open would otherwise fall back to a terminal
browser and take over the shell.
*/
func openBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errNoDisplay
		}
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start browser: %w", err)
	}
	go cmd.Wait()
	return nil
}

// show opens the target unless disabled. A failure is reported, not returned:
// the files are already written and the run succeeded.
func show(target string, open bool) {
	if !open {
		return
	}
	logf("opening the report in your browser")
	if err := openBrowser(target); err != nil {
		fmt.Fprintf(os.Stderr, "could not open a browser (%v); open %s yourself\n", err, target)
	}
}

func newHandler(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := servedFiles[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, name))
	})
}

// serve blocks until the process is interrupted.
func serve(addr, dir string, open bool) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	url := fmt.Sprintf("http://localhost:%d/", ln.Addr().(*net.TCPAddr).Port)
	fmt.Fprintf(os.Stderr, "serving the report on %s (listening on %s); press Ctrl-C to stop\n", url, ln.Addr())
	show(url, open)
	if err := http.Serve(ln, newHandler(dir)); err != nil {
		return fmt.Errorf("failed to serve: %w", err)
	}
	return nil
}

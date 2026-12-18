package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// openWindow shows the status page in a window: an app-mode window
// (no browser chrome) when a Chromium-family browser is available,
// otherwise the system default handler. A returned error means the
// user must open the URL manually — the caller logs it.
func openWindow(url string) error {
	switch runtime.GOOS {
	case "windows":
		candidates := []string{"msedge.exe", "chrome.exe"}
		for _, dir := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if base := os.Getenv(dir); base != "" {
				candidates = append(candidates,
					base+`\Microsoft\Edge\Application\msedge.exe`,
					base+`\Google\Chrome\Application\chrome.exe`)
			}
		}
		for _, c := range candidates {
			if p, err := exec.LookPath(c); err == nil {
				cmd := exec.Command(p, "--app="+url)
				hideWindow(cmd)
				return start(cmd)
			}
		}
		return start(exec.Command("rundll32", "url.dll,FileProtocolHandler", url))
	case "darwin":
		return start(exec.Command("open", url))
	default:
		// Wayland or X11: prefer an app-mode window from any
		// Chromium-family browser, then the xdg default handler
		// (Firefox etc. open a tab), then give up loudly.
		for _, b := range []string{"chromium", "chromium-browser",
			"google-chrome", "google-chrome-stable", "brave-browser",
			"microsoft-edge", "microsoft-edge-stable", "vivaldi", "opera"} {
			if p, err := exec.LookPath(b); err == nil {
				return start(exec.Command(p, "--app="+url))
			}
		}
		if p, err := exec.LookPath("xdg-open"); err == nil {
			return startWait(exec.Command(p, url))
		}
		return fmt.Errorf("no browser launcher found")
	}
}

func start(cmd *exec.Cmd) error {
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Path, err)
	}
	return nil
}

// startWait launches a dispatcher like xdg-open and watches its exit
// for a moment: handlers that fail ("no method available for
// x-scheme-handler/http") exit non-zero quickly, while ones that
// block until the browser closes are treated as success.
func startWait(cmd *exec.Cmd) error {
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Path, err)
	}
	errs := make(chan error, 1)
	go func() { errs <- cmd.Wait() }()
	select {
	case err := <-errs:
		if err != nil {
			return fmt.Errorf("%s: %w", cmd.Path, err)
		}
	case <-time.After(4 * time.Second):
		// still running: the handler is waiting on the browser,
		// which means dispatch worked
	}
	return nil
}

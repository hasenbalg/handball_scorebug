package main

import (
	"os"
	"os/exec"
	"runtime"
)

// openWindow shows the status page: a clean app-mode window when an
// Edge/Chrome binary is found, the default browser otherwise. Errors
// are ignored — the URL is also printed to stdout.
func openWindow(url string) {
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
				_ = cmd.Start()
				return
			}
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

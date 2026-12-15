package links

import (
	"net/url"
	"os/exec"
	"runtime"
)

// startCommand starts a program and doesn't wait for it, reaping it when
// it ends.
func startCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// opener is the program that opens a URL in the browser.
func opener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// openURL opens a web link in the browser. Only http and https links are
// opened, so a link can't run a program or open a local file.
func (p *plugin) openURL(link string) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		p.log.Printf("not opening %q: only http and https links open", link)
		return
	}
	if err := p.start(opener(), link); err != nil {
		p.log.Printf("opening %s: %v", link, err)
	}
}

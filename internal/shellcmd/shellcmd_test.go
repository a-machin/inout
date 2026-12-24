package shellcmd

import "testing"

func TestKillsByNameFindsTheProgram(t *testing.T) {
	for _, command := range []string{
		"pkill -f x",
		`pkill -f "bin/decisions serve" -n`,
		"killall Dock",
		"/usr/bin/pkill x",
		"cd /tmp && pkill x",
		"cd /tmp; killall x; echo done",
		"echo a | xargs pkill",
		"echo a | xargs -n 1 pkill -f",
		"sleep 1 & pkill x",
		"make\npkill x",
		"sudo pkill x",
		"sudo -u bob pkill x",
		"env A=1 pkill x",
		"A=1 B='2 3' pkill x",
		"nohup nice -n 5 pkill x",
		"timeout -k 2 5 pkill x",
		"command pkill x",
		"exec pkill x",
		"if true; then pkill x; fi",
		"for p in a b; do pkill $p; done",
		"while ! pkill x; do sleep 1; done",
		"{ pkill x; }",
		"(pkill x)",
		"stop() { pkill x; }; stop",
		"echo $(pkill x)",
		`echo "stopped: $(pkill x)"`,
		"echo `pkill x`",
		"diff <(pkill x) /dev/null",
		"bash -c 'pkill x'",
		`sh -lc "cd /tmp && pkill x"`,
		"bash -o pipefail -c 'pkill x'",
		`eval "pkill x"`,
		"trap 'pkill x' EXIT",
		`find . -name x -exec pkill {} \;`,
		"'pkill' x",
		`\pkill x`,
		"2>/dev/null pkill x",
		"make 2>&1 | tee log; pkill x",
		"make &>log; pkill x",
		"make \\\n && pkill x",
		"cat <<EOF\nhello\nEOF\npkill x",
		"cat <<-'EOF' > f\n\thello\n\tEOF\npkill x",
		"bash <<'EOF'\npkill x\nEOF",
		"echo it\\'s; pkill x",
		"x=${y#a}; pkill x",
	} {
		if KillsByName(command) == "" {
			t.Errorf("let through: %s", command)
		}
	}
	if got := KillsByName("sudo /usr/bin/killall x"); got != "killall" {
		t.Errorf("it's called %q", got)
	}
}

func TestKillsByNameLeavesTheWordAlone(t *testing.T) {
	for _, command := range []string{
		"",
		"kill 123",
		`git commit -m "pkill fix"`,
		"git commit -m 'stop; pkill x'",
		"git commit -m \"$(cat <<'EOF'\nNo more pkill\n\npkill -f x ended them all\nEOF\n)\"",
		"grep -rn pkill .",
		"grep -rn 'a|pkill' . | head",
		"rg killall",
		"sudo grep pkill /var/log/system.log",
		"ls | xargs grep pkill",
		"echo pkill x",
		"echo a \\; pkill",
		"man pkill",
		"which pkill",
		"command -v pkill",
		"cat pkill.go",
		"./pkill.sh",
		"go test -run 'pkill|killall' ./internal/shellcmd",
		"git switch -c no-pkill",
		"make # then pkill x",
		"cat > notes.md <<'EOF'\npkill x\nEOF",
		"cat > a <<A > b <<B\npkill x\nA\npkill y\nB\necho ok",
		"python3 - <<'EOF'\npkill = 1\nEOF",
		"echo hi > pkill",
		"PKILL=pkill make",
		"ssh box pkill x",
		"docker exec box pkill x",
		"bash pkill-test.sh pkill",
		"find . -name pkill",
		"pgrep -fl x",
		`echo "say \"; pkill x"`,
		`awk '/pkill/ { print $1 }' log`,
	} {
		if got := KillsByName(command); got != "" {
			t.Errorf("%s taken as running %s", command, got)
		}
	}
}

// A command that ends in the middle of anything is read to its end.
func TestKillsByNameReadsHalfACommand(t *testing.T) {
	whole := "a=1 sudo -u b x \"$(y `z` ${k})\" 'q' $'e\\'' <<E >(w) \\\npkill\nE\nfind -exec pkill bash -c 'pkill' &>f"
	for i := range whole {
		KillsByName(whole[:i])
		KillsByName(whole[i:])
	}
	deep := ""
	for range 2000 {
		deep += "$("
	}
	KillsByName(deep + "pkill")
}

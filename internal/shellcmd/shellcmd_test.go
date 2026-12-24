package shellcmd

import (
	"strings"
	"testing"
	"time"
)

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
		"echo `echo ) ; pkill x`",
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
		"case $x in a) pkill x;; esac",
		"case $x in\n  (a|b) echo;;\n  c)\n    pkill x ;;\nesac",
		"case $x in a) echo;; esac; pkill x",
		"case $x in a) case $y in b) echo;; esac;; c) pkill x; esac",
		"case $x in a) cat <<E ;;\nhi\nE\n b) pkill x;; esac",
		"y=$(case $x in a) echo;; esac) && pkill x",
		"names=(a b); pkill x",
		"[[ $a ]]&&pkill x",
		"echo $([[ $a ]]) $(pkill x)",
		"names=(a $(pkill x))",
		"if [[ $a =~ (b|c) ]]; then pkill x; fi",
		"[[ $a == b ]] && pkill x",
		"stop() { pkill x; }",
		"stop() {\n  pkill x\n}\nstop",
		"function stop { pkill x; }",
		"time -p pkill x",
		"timeout --signal KILL 5 pkill x",
		"sudo --user bob pkill x",
		"(( x = 1 << 3 ))\npkill x",
		"for ((i=0; i<3; i++)); do pkill x; done",
		"((n++)); pkill x",
		"( (pkill x) )",
		"bash -s a <<EOF\npkill x\nEOF",
		"find . -exec echo {} \\; -exec pkill x \\;",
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
		"names=(pkill killall); echo ${names[@]}",
		"local names=(\n  pkill\n  killall\n)",
		"names+=(pkill)",
		"case $x in\n  pkill) echo no;;\nesac",
		"case $x in pkill|killall) echo no;; esac",
		"case $x in a) echo;; (pkill) echo;; pkill | killall) echo; esac",
		"if case $x in pkill) true;; esac; then echo; fi",
		"[[ $c =~ (pkill|killall) ]] && echo no",
		"[[ $c == @(pkill|killall) ]]",
		"if [[ $a && ( $c == pkill || $c == killall ) ]]; then echo; fi",
		"ls *(pkill|x)*",
		"pkill() { echo no; }",
		`x="$(case $y in a) echo "1; pkill x";; esac)"`,
		"find . -name a -exec grep pkill {} +",
		"pkill --help",
	} {
		if got := KillsByName(command); got != "" {
			t.Errorf("%s taken as running %s", command, got)
		}
	}
}

// kill on whatever a pattern finds is pkill in two steps.
func TestKillsByNameFindsKillOnWhatAPatternFinds(t *testing.T) {
	for _, command := range []string{
		"kill $(pgrep -f x)",
		`kill -9 "$(pgrep x)"`,
		"kill -TERM `pgrep x`",
		"kill 12 $(pidof x)",
		"cd /tmp && sudo /bin/kill $(sudo pgrep -f x | head -1)",
		"kill $(ps aux | grep x | grep -v grep | awk '{print $2}')",
		"kill $(ps aux | awk '/x/ { print $2 }')",
		`kill $(ps -axo pid,command | awk '$2 ~ "x" { print $1 }')`,
		"kill $(ps aux | sed -n '/x/p' | cut -c1-5)",
		"kill $(pgrep x 2>/dev/null || true)",
		"kill $(pgrep -P 1)",
		"kill $(pgrep -P 12 x)",
		"{ pgrep x; } | xargs kill",
		"(pgrep x) | xargs kill",
		`kill $(ps aux | awk '$11 == "node" { print $2 }')`,
		"kill $(ps -u 501 | grep x | cut -c1-5)",
		"kill $(ps -u $USER | grep x | cut -c1-5)",
		"ps -o pid= -p $(pgrep x) | xargs kill",
		"pgrep -f x | xargs kill",
		"pgrep -f x | head -3 | xargs -n 1 kill -9",
		"pgrep x |\n  xargs -I{} kill {}",
		"pgrep x |& xargs sudo kill",
		"pidof x | xargs -r kill",
		"ps aux | grep x | awk '{print $2}' | xargs kill",
		"echo hi; ps aux | rg x | cut -f2 | xargs kill || true",
		"bash -c 'pgrep x | xargs kill'",
		"if true; then kill $(pgrep x); fi",
	} {
		if got := KillsByName(command); !strings.HasPrefix(got, "kill ") {
			t.Errorf("%q for %s", got, command)
		}
	}
	for _, command := range []string{
		"kill 123 456",
		"kill -9 $!",
		`kill "$PID"`,
		"kill $(cat server.pid)",
		"kill $(< server.pid)",
		"kill `cat server.pid`",
		"cat server.pid | xargs kill",
		"kill $(jobs -p)",
		"kill %1",
		"kill -0 $(pgrep x)",
		"kill -s 0 $(pgrep x)",
		"kill $(pgrep -P $PID)",
		"pgrep -P 12 | xargs kill",
		"kill $(pgrep -F server.pid)",
		"kill -- -$(ps -o pgid= $PID | grep -o '[0-9]*')",
		"kill $(ps -o ppid= -p 12 | sed 's/ //g')",
		"ps -p 12 -o pid=,command= | grep x | awk '{print $1}' | xargs kill",
		"pgrep x || cat a.pid | xargs kill",
		"pgrep x | kill 12",
		"kill $(ps -o ppid= -p 12)",
		"kill $(ps -axo pid,ppid | awk '$2 == 12 { print $1 }')",
		"kill $(lsof -ti :3000)",
		"pgrep -fl x",
		"echo $(pgrep x)",
		"pids=$(pgrep x); echo $pids",
		"P=$(pgrep x) kill 12",
		"kill 12; pgrep x",
		"pgrep x; kill 12",
		"pgrep x && kill 12",
		"pgrep x || kill 12",
		"kill 12 && ps aux | grep x",
		"pgrep x | xargs ps -o pid,command -p",
		"pgrep x | xargs echo kill",
		"pgrep x | wc -l; cat server.pid | xargs kill",
		"ps aux | grep kill",
		"grep -rn 'kill $(pgrep' .",
		"git commit -m 'no more kill $(pgrep x) or pgrep x | xargs kill'",
		"cat > a.md <<'EOF'\nkill $(pgrep x)\npgrep x | xargs kill\nEOF",
	} {
		if got := KillsByName(command); got != "" {
			t.Errorf("%s taken as %s", command, got)
		}
	}
}

// A command that ends in the middle of anything is read to its end.
func TestKillsByNameReadsHalfACommand(t *testing.T) {
	whole := "case x in a|b) c=(d);; esac; [[ e ]]; a=1 sudo -u b x \"$(y `z` ${k})\" 'q' $'e\\'' <<E >(w) \\\npkill\nE\nfind -exec pkill bash -c 'pkill' &>f"
	for i := range whole {
		KillsByName(whole[:i])
		KillsByName(whole[i:])
	}
	deep := ""
	for range 2000 {
		deep += "$("
	}
	KillsByName(deep + "pkill")
	start := time.Now()
	for _, again := range []string{"find -exec ", "case x in a) ", "[[ ", "a=(", "((", "\"$(", "<<a ", "`", "bash -c ", "a() { ", "pgrep x | xargs kill -0 | ", "kill $(ps | ", "{ ", "! "} {
		KillsByName(strings.Repeat(again, 20000) + "echo pkill")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("long commands took %v", took)
	}
}

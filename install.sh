#!/bin/sh
# Installs InOut, or moves it to the newest release:
#   curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
# It downloads the newest release's program for this computer, checks it, puts it
# at ~/.local/bin/inout and runs inout setup. It never uses sudo, and can be run
# again. INOUT_RELEASES is another address to get releases from, for trying this.
set -eu

# Everything is in here and called on the last line, so a download of this script
# that's cut off runs nothing.
main() {
	releases=${INOUT_RELEASES:-https://github.com/a-machin/inout/releases}
	bin=$HOME/.local/bin
	work=

	command -v curl >/dev/null 2>&1 || die "curl isn't installed."
	command -v gzip >/dev/null 2>&1 || die "gzip isn't installed."
	os=$(uname -s)
	arch=$(uname -m)
	case "$os" in
		Darwin) os=darwin ;;
		Linux) os=linux ;;
		*) die "InOut runs on a Mac or Linux, and this is $os." ;;
	esac
	case "$arch" in
		arm64 | aarch64) arch=arm64 ;;
		x86_64 | amd64) arch=amd64 ;;
		*) die "There's no build of InOut for $arch." ;;
	esac
	# A terminal running under Rosetta says the Mac is an Intel one.
	if [ "$os $arch" = "darwin amd64" ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
		arch=arm64
	fi

	[ "$(printf '' | sum)" = e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 ] ||
		die "Neither sha256sum nor shasum is here, so a download can't be checked. Nothing was changed."

	# Beside where it goes, as some computers run nothing from /tmp.
	mkdir -p "$bin"
	work=$(mktemp -d "$bin/.inout.new.XXXXXX")
	trap 'rm -rf "$work"' EXIT
	trap 'exit 1' HUP INT TERM
	get "$releases/latest/download/checksums.txt" "$work/checksums.txt" ||
		die "Couldn't find InOut's newest release at $releases. Nothing was changed."
	# The newest release's tag is in the names of its files.
	line=$(grep -E "^[0-9a-f]{64} [ *]inout-v[0-9]+\.[0-9]+\.[0-9]+-$os-$arch\.gz\$" "$work/checksums.txt" || true)
	[ "$(printf '%s\n' "$line" | grep -c .)" = 1 ] || die "The newest release has no build for $os on $arch. Nothing was changed."
	want=${line%% *}
	file=${line#*inout-}
	file=inout-$file
	tag=${file#inout-}
	tag=${tag%"-$os-$arch.gz"}

	echo "This installs InOut $tag for $os on $arch:"
	echo "  - downloads it from $releases and checks it"
	echo "  - puts it at $bin/inout"
	echo "  - runs inout setup, which connects it to Claude Code and prints each change"
	if [ -L "$bin/inout" ]; then
		die "$bin/inout is a link to $(readlink "$bin/inout"), so it isn't replaced. Take the link away first. Nothing was changed."
	fi
	if [ -e "$bin/inout" ]; then
		now=$("$bin/inout" version 2>/dev/null </dev/null || true)
		echo "You have ${now:-another inout} there now. It's kept as $bin/inout.old."
		if ! printf '%s\n' "$now" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
			ask "That isn't a release. Put $tag in its place?" || die "Nothing was changed."
		fi
	fi

	get "$releases/download/$tag/$file" "$work/$file" || die "The download didn't finish. Nothing was changed: run this again."
	[ "$(sum <"$work/$file")" = "$want" ] ||
		die "What came isn't what the release says it is: its checksum is wrong. Nothing was changed."
	gzip -dc "$work/$file" >"$work/inout" || die "The download can't be unpacked. Nothing was changed."
	chmod 755 "$work/inout"
	said=$("$work/inout" version </dev/null) || die "The download doesn't run on this computer. Nothing was changed."
	[ "$said" = "$tag" ] || die "The download says it's $said, not $tag. Nothing was changed."

	# Renamed over the old one: a program that's running can't be written over.
	if [ -e "$bin/inout" ]; then
		rm -f "$bin/inout.old"
		ln "$bin/inout" "$bin/inout.old" 2>/dev/null || cp -p "$bin/inout" "$bin/inout.old"
	fi
	mv -f "$work/inout" "$bin/inout"
	echo "Installed $tag at $bin/inout"

	# An InOut that's running moves to it. Tabs keep running.
	"$bin/inout" restart </dev/null || echo "Close InOut and open it again to move to $tag."

	ok=0
	if terminal; then
		"$bin/inout" setup </dev/tty || ok=1
	else
		"$bin/inout" setup </dev/null || ok=1
	fi
	if [ "$ok" != 0 ]; then
		echo "InOut is installed, but setup isn't finished: see above. Until then, open it with: $bin/inout"
		exit 1
	fi
	echo "Done. Open it with: inout (or $bin/inout, if your shell can't find that yet)"
}

die() {
	echo "$*" >&2
	exit 1
}

# get is a download of $1 to $2. An address that starts https never becomes http.
get() {
	case "$1" in
		https://*) curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 -o "$2" "$1" ;;
		*) curl -fsSL --connect-timeout 20 -o "$2" "$1" ;;
	esac
}

# sum is the SHA-256 of its input.
sum() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 | cut -d ' ' -f 1
	fi
}

# terminal is whether there's somebody to ask: this script is itself on stdin.
terminal() { (: </dev/tty) 2>/dev/null; }

ask() {
	terminal || die "$1 There's no terminal to ask on, so nothing was changed."
	printf '%s [y/N] ' "$1" >/dev/tty
	answer=
	read -r answer </dev/tty || true
	case "$answer" in
		y | Y | yes) return 0 ;;
	esac
	return 1
}

main "$@"

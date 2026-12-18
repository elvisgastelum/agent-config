#!/bin/sh
# Main-line tag forms against signed local releases (CI: .github/workflows/install.yml).
#
# usage: tagforms.sh <staged-dir> <releaseserver-binary> <cosign-dir>
#
# <staged-dir> comes from the TestStageSignedReleases step: trusted_root.json and one
# dist directory per release (0.30.1, 0.31.0-dev.1, 0.31.0-exp.1, 0.30.0 signed for the main
# line; 0.31.0-dev.2 signed for refs/heads/gueyp). <cosign-dir> holds the test cosign. Each
# install runs with --require-signature, a fresh HOME and a fresh bin dir.
set -eu

[ $# -eq 3 ] || { echo "usage: $0 <staged-dir> <releaseserver-binary> <cosign-dir>" >&2; exit 2; }
staged=$1
server=$2
cosign_dir=$3
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
pids=""

cleanup() {
	for pid in $pids; do
		kill "$pid" 2>/dev/null || true
	done
	rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

fail() {
	echo "tagforms FAIL: $*" >&2
	exit 1
}

# start_server NAME DIR... serves each DIR as one release (newest first) and sets
# URL to its base URL.
start_server() {
	name=$1
	shift
	args=""
	for d in "$@"; do
		args="$args -dir $d"
	done
	# shellcheck disable=SC2086 # the paths come from a mktemp dir and the arguments
	"$server" $args -url-file "$work/$name.url" >"$work/$name.log" 2>&1 &
	pids="$pids $!"
	i=0
	while [ ! -s "$work/$name.url" ]; do
		i=$((i + 1))
		if [ "$i" -gt 60 ]; then
			echo "release server $name did not write its URL within 60s" >&2
			cat "$work/$name.log" >&2
			exit 1
		fi
		sleep 1
	done
	URL=$(cat "$work/$name.url")
}

start_server main "$staged/0.31.0-exp.1" "$staged/0.31.0-dev.1" "$staged/0.30.1" "$staged/0.30.0"
main_url=$URL
start_server gueyp "$staged/0.31.0-dev.2"
gueyp_url=$URL

n=0
# run_install URL ARGS... runs install.sh with a fresh HOME and bin dir; it sets
# BIN, CODE and ERR (the stderr file).
run_install() {
	url=$1
	shift
	n=$((n + 1))
	BIN="$work/bin-$n"
	ERR="$work/err-$n"
	mkdir -p "$work/home-$n"
	CODE=0
	HOME="$work/home-$n" AGENT_CONFIG_BIN_DIR="$BIN" PATH="$cosign_dir:$PATH" \
		AGI_TEST_COSIGN_TRUSTED_ROOT="$staged/trusted_root.json" AGI_RELEASE_BASE_URL="$url" \
		sh "$root/install.sh" "$@" --require-signature >"$work/out-$n" 2>"$ERR" || CODE=$?
}

# check_install LABEL WANT URL ARGS...
check_install() {
	label=$1
	want=$2
	shift 2
	run_install "$@"
	[ "$CODE" -eq 0 ] || { cat "$ERR" >&2; fail "$label: install.sh exited $CODE, want 0"; }
	grep -q '"version": "'"$want"'",' "$BIN/agi.receipt.json" || { cat "$BIN/agi.receipt.json" >&2; fail "$label: receipt version is not $want"; }
	grep -q '"signature": "cosign"' "$BIN/agi.receipt.json" || fail "$label: receipt signature is not cosign"
	grep -q 'verifying the signature of checksums.txt with cosign' "$ERR" || { cat "$ERR" >&2; fail "$label: stderr lacks the cosign verification line"; }
	"$BIN/agi" --version >/dev/null || fail "$label: agi --version failed"
	echo "ok: $label -> $want"
}

check_install "no channel" 0.30.1 "$main_url"
check_install "--channel development" 0.31.0-dev.1 "$main_url" --channel development
check_install "--pre" 0.31.0-dev.1 "$main_url" --pre
check_install "--channel experimental" 0.31.0-exp.1 "$main_url" --channel experimental
check_install "--version 0.30.0 (earlier main tag pinned)" 0.30.0 "$main_url" --version 0.30.0

# A bundle signed for refs/heads/gueyp is not a main-line identity.
run_install "$gueyp_url" --channel development
[ "$CODE" -ne 0 ] || fail "gueyp-signed release: install.sh succeeded, want a refusal"
grep -q 'signature verification of checksums.txt failed' "$ERR" || { cat "$ERR" >&2; fail "gueyp-signed release: stderr lacks the verification failure"; }
[ ! -e "$BIN/agi" ] || fail "gueyp-signed release: agi was installed"
[ ! -e "$BIN/agi.receipt.json" ] || fail "gueyp-signed release: a receipt was written"
echo "ok: gueyp-signed release refused"

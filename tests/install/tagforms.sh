#!/bin/sh
# Tag forms of the release line install.sh ships against signed local releases (CI:
# .github/workflows/install.yml). The line is read from install.sh's AGI_LINE.
#
# usage: tagforms.sh <staged-dir> <releaseserver-binary> <cosign-dir>
#
# <staged-dir> comes from the TestStageSignedReleases step: trusted_root.json and one
# dist directory per release. Main line: 0.30.1, 0.31.0-dev.1, 0.31.0-exp.1, 0.30.0 signed
# for the main line; 0.31.0-dev.2 signed for refs/heads/gueyp and stable 0.30.2
# signed for refs/heads/next. Gueyp line: 0.30.1-gueyp.1,
# 0.31.0-gueyp.dev.1, 0.31.0-gueyp.exp.1, 0.30.0-gueyp.exp.1, 0.30.0-gueyp.1 signed for
# refs/heads/gueyp; 0.31.0-gueyp.dev.2 signed for refs/heads/main. <cosign-dir> holds the
# test cosign. Each install runs with --require-signature, a fresh HOME and a fresh bin
# dir. On the gueyp line the rollback pin of 0.30.0-gueyp.exp.1 is followed by
# `agi self-update --channel experimental --dry-run`, which must find 0.31.0-gueyp.exp.1.
set -eu

[ $# -eq 3 ] || { echo "usage: $0 <staged-dir> <releaseserver-binary> <cosign-dir>" >&2; exit 2; }
staged=$1
server=$2
cosign_dir=$3
root=$(cd "$(dirname "$0")/../.." && pwd)
line=$(sed -n 's/^AGI_LINE="\([a-z]*\)"$/\1/p' "$root/install.sh")
case "$line" in
main | gueyp) ;;
*) echo "tagforms FAIL: install.sh has no known AGI_LINE (got '$line')" >&2; exit 1 ;;
esac
# identity_of VERSION prints the signers install.sh names for a version.
identity_of() {
	case "$line:$1" in
	gueyp:*) echo "release.yml@refs/heads/gueyp" ;;
	main:*-dev.* | main:*-exp.*) echo "release.yml@refs/heads/main or next" ;;
	*) echo "release.yml@refs/heads/main" ;;
	esac
}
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

if [ "$line" = main ]; then
	start_server main "$staged/0.31.0-exp.1" "$staged/0.31.0-dev.1" "$staged/0.30.1" "$staged/0.30.0"
	other=$staged/0.31.0-dev.2
else
	start_server main "$staged/0.31.0-gueyp.exp.1" "$staged/0.31.0-gueyp.dev.1" "$staged/0.30.1-gueyp.1" "$staged/0.30.0-gueyp.exp.1" "$staged/0.30.0-gueyp.1"
	other=$staged/0.31.0-gueyp.dev.2
fi
main_url=$URL
start_server other "$other"
other_url=$URL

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
	identity=$(identity_of "$want")
	run_install "$@"
	[ "$CODE" -eq 0 ] || { cat "$ERR" >&2; fail "$label: install.sh exited $CODE, want 0"; }
	grep -q '"version": "'"$want"'",' "$BIN/agi.receipt.json" || { cat "$BIN/agi.receipt.json" >&2; fail "$label: receipt version is not $want"; }
	grep -q '"signature": "cosign"' "$BIN/agi.receipt.json" || fail "$label: receipt signature is not cosign"
	grep -qF "verifying the signature of checksums.txt with cosign (identity $identity)" "$ERR" || { cat "$ERR" >&2; fail "$label: stderr lacks the cosign verification line naming $identity"; }
	"$BIN/agi" --version >/dev/null || fail "$label: agi --version failed"
	echo "ok: $label -> $want"
}

if [ "$line" = main ]; then
	check_install "no channel" 0.30.1 "$main_url"
	check_install "--channel development" 0.31.0-dev.1 "$main_url" --channel development
	check_install "--pre" 0.31.0-dev.1 "$main_url" --pre
	check_install "--channel experimental" 0.31.0-exp.1 "$main_url" --channel experimental
	check_install "--version 0.30.0 (earlier main tag pinned)" 0.30.0 "$main_url" --version 0.30.0
	refused="gueyp-signed release"
else
	check_install "no channel" 0.30.1-gueyp.1 "$main_url"
	check_install "--channel development" 0.31.0-gueyp.dev.1 "$main_url" --channel development
	check_install "--pre" 0.31.0-gueyp.dev.1 "$main_url" --pre
	check_install "--channel experimental" 0.31.0-gueyp.exp.1 "$main_url" --channel experimental
	check_install "--version 0.30.0-gueyp.1 (earlier gueyp tag pinned)" 0.30.0-gueyp.1 "$main_url" --version 0.30.0-gueyp.1
	# Rollback (docs/release.md): pin the earlier experimental tag, then
	# self-update on the experimental channel finds the newer one.
	check_install "--version 0.30.0-gueyp.exp.1 (rollback pin)" 0.30.0-gueyp.exp.1 "$main_url" --version 0.30.0-gueyp.exp.1
	HOME="$work/home-$n" AGI_RELEASE_BASE_URL="$main_url" \
		"$BIN/agi" self-update --channel experimental --dry-run --json >"$work/check-$n" 2>"$ERR" || { cat "$ERR" >&2; fail "rollback: agi self-update --dry-run failed"; }
	grep -q '"version": "0.31.0-gueyp.exp.1"' "$work/check-$n" || { cat "$work/check-$n" >&2; fail "rollback: self-update did not find 0.31.0-gueyp.exp.1"; }
	grep -q '"available": true' "$work/check-$n" || { cat "$work/check-$n" >&2; fail "rollback: self-update reports no update available"; }
	echo "ok: rollback pin 0.30.0-gueyp.exp.1 -> self-update --channel experimental finds 0.31.0-gueyp.exp.1"
	refused="main-signed release"
fi

# check_refused LABEL URL ARGS... expects a signature refusal that leaves nothing installed.
check_refused() {
	label=$1
	shift
	run_install "$@"
	[ "$CODE" -ne 0 ] || fail "$label: install.sh succeeded, want a refusal"
	grep -q 'signature verification of checksums.txt failed' "$ERR" || { cat "$ERR" >&2; fail "$label: stderr lacks the verification failure"; }
	[ ! -e "$BIN/agi" ] || fail "$label: agi was installed"
	[ ! -e "$BIN/agi.receipt.json" ] || fail "$label: a receipt was written"
	echo "ok: $label refused"
}

# A bundle signed for the other line's branch is not an identity of this line.
check_refused "$refused" "$other_url" --channel development
if [ "$line" = main ]; then
	# next signs only -dev.N and -exp.N, never a stable release.
	start_server next-stable "$staged/0.30.2"
	check_refused "next-signed stable release" "$URL"
fi

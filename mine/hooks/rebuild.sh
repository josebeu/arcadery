#!/bin/sh
set -u

raw_git_dir=$(git rev-parse --git-dir 2>/dev/null) || exit 0
raw_common_dir=$(git rev-parse --git-common-dir 2>/dev/null) || exit 0
git_dir=$(cd "$raw_git_dir" 2>/dev/null && pwd -P) || exit 0
common_dir=$(cd "$raw_common_dir" 2>/dev/null && pwd -P) || exit 0
[ "$git_dir" = "$common_dir" ] || exit 0

[ "$(git rev-parse --is-bare-repository 2>/dev/null)" = "false" ] || exit 0

branch=$(git symbolic-ref --quiet --short HEAD 2>/dev/null || true)
if [ -z "$branch" ] && [ "${1:-}" = "checkout" ] && [ -n "${2:-}" ] && [ -n "${3:-}" ] && git merge-base --is-ancestor "${2:-}" "${3:-}" 2>/dev/null; then
	for f in "$git_dir/rebase-merge/head-name" "$git_dir/rebase-apply/head-name"; do
		if [ -f "$f" ]; then
			head_name=$(cat "$f" 2>/dev/null || true)
			branch=${head_name#refs/heads/}
			break
		fi
	done
fi
[ "$branch" = "main" ] || exit 0

top=$(dirname "$common_dir")

for v in $(git rev-parse --local-env-vars 2>/dev/null); do
	unset "$v"
done
cd "$top" || exit 0

# The notes every change reads first: they grow with each version, so say when it is time to cut them.
notes_max=8000
if [ -f AGENTS.local.md ]; then
	notes_size=$(wc -c < AGENTS.local.md | tr -d ' ')
	if [ "$notes_size" -gt "$notes_max" ]; then
		echo "arcadery hook: warning: AGENTS.local.md is $notes_size bytes, over $notes_max. Cut it: what the manual or code says goes, detail moves to mine/notes" >&2
	fi
fi

changed_go() {
	grep -Eq '^mine/([^/]+\.go|go\.mod|go\.sum)$'
}

needs_build=0
case "${1:-}" in
	commit)
		if git rev-parse --verify -q HEAD^ >/dev/null 2>&1; then
			if git diff --name-only HEAD^ HEAD 2>/dev/null | changed_go; then
				needs_build=1
			fi
		else
			if git diff-tree --root --no-commit-id --name-only -r HEAD 2>/dev/null | changed_go; then
				needs_build=1
			fi
		fi
		;;
	merge)
		if git rev-parse --verify -q ORIG_HEAD >/dev/null 2>&1; then
			if git diff --name-only ORIG_HEAD HEAD 2>/dev/null | changed_go; then
				needs_build=1
			fi
		else
			needs_build=1
		fi
		;;
	rewrite)
		if [ "${2:-}" = "amend" ]; then
			old_sha=""
			if read -r old_sha _ 2>/dev/null && [ -n "$old_sha" ]; then
				if git diff --name-only "$old_sha" HEAD 2>/dev/null | changed_go; then
					needs_build=1
				fi
			else
				needs_build=1
			fi
		elif git rev-parse --verify -q ORIG_HEAD >/dev/null 2>&1; then
			if git diff --name-only ORIG_HEAD HEAD 2>/dev/null | changed_go; then
				needs_build=1
			fi
		else
			old_sha=""
			if read -r old_sha _ 2>/dev/null && [ -n "$old_sha" ]; then
				if git diff --name-only "$old_sha" HEAD 2>/dev/null | changed_go; then
					needs_build=1
				fi
			else
				needs_build=1
			fi
		fi
		;;
	checkout)
		old_ref="${2:-}"
		new_ref="${3:-}"
		if [ -n "$old_ref" ] && [ -n "$new_ref" ] && [ "$old_ref" != "0000000000000000000000000000000000000000" ]; then
			if git diff --name-only "$old_ref" "$new_ref" 2>/dev/null | changed_go; then
				needs_build=1
			fi
		else
			needs_build=1
		fi
		;;
	*)
		needs_build=1
		;;
esac

[ "$needs_build" = "1" ] || exit 0

go_bin=""
if command -v go >/dev/null 2>&1; then
	go_bin=$(command -v go)
elif [ -x /opt/homebrew/bin/go ]; then
	go_bin=/opt/homebrew/bin/go
elif [ -x /usr/local/go/bin/go ]; then
	go_bin=/usr/local/go/bin/go
fi

if [ -z "$go_bin" ]; then
	echo "arcadery hook: go not found (checked PATH, /opt/homebrew/bin, /usr/local/go/bin); keeping existing mine/bin/arcadery" >&2
	exit 0
fi

is_windows=0
case "$(uname -s 2>/dev/null || true)" in
	MINGW*|MSYS*|CYGWIN*) is_windows=1 ;;
esac
if [ "${OS:-}" = "Windows_NT" ]; then
	is_windows=1
fi

mkdir -p "$top/mine/bin"
build_ver=$(git describe --tags --exact-match 2>/dev/null || git describe --tags --always 2>/dev/null || echo dev)
if [ "$is_windows" = "1" ]; then
	if ! "$go_bin" build -C "$top/mine" -trimpath -ldflags="-s -w -X main.buildVersion=$build_ver" -o bin/new.exe .; then
		rm -f "$top/mine/bin/new.exe"
		echo "arcadery hook: go build failed; keeping existing mine/bin/arcadery.exe" >&2
		exit 0
	fi
	rm -f "$top/mine/bin/arcadery.old.exe" 2>/dev/null || true
	if [ -f "$top/mine/bin/arcadery.exe" ]; then
		mv -f "$top/mine/bin/arcadery.exe" "$top/mine/bin/arcadery.old.exe" 2>/dev/null || true
	fi
	if ! mv -f "$top/mine/bin/new.exe" "$top/mine/bin/arcadery.exe"; then
		rm -f "$top/mine/bin/new.exe"
		echo "arcadery hook: failed to move mine/bin/new.exe to mine/bin/arcadery.exe" >&2
		exit 0
	fi
	exit 0
fi

if ! "$go_bin" build -C "$top/mine" -trimpath -ldflags="-s -w -X main.buildVersion=$build_ver" -o bin/new .; then
	rm -f "$top/mine/bin/new"
	echo "arcadery hook: go build failed; keeping existing mine/bin/arcadery" >&2
	exit 0
fi
if ! mv -f "$top/mine/bin/new" "$top/mine/bin/arcadery"; then
	rm -f "$top/mine/bin/new"
	echo "arcadery hook: failed to move mine/bin/new to mine/bin/arcadery" >&2
	exit 0
fi
ln -sf arcadery "$top/mine/bin/jackery"

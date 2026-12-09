#!/bin/sh
# Install the CLI and its matching Codex and Claude Code skill from GitHub Releases.
set -eu

fail() {
    echo "kimai: $*" >&2
    exit 1
}

download() {
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 2 -o "$2" "$1"
}

# Rename within the destination directory so a running CLI can be upgraded.
put() {
    pending=$(mktemp "$2.XXXXXX")
    cat "$1" > "$pending"
    chmod "$3" "$pending"
    mv -f "$pending" "$2"
    pending=
}

main() {
    case $(uname -s) in
        Linux) os=linux ;;
        Darwin) os=darwin ;;
        *) fail "Use install.ps1 on Windows. This script supports Linux and macOS." ;;
    esac
    case $(uname -m) in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) fail "Unsupported CPU architecture: $(uname -m)" ;;
    esac

    bin=${HOME:?Set HOME before installing}/.local/bin
    codex=$HOME/.agents/skills/kimai
    claude=$HOME/.claude/skills/kimai
    releases=https://github.com/playmoweb/kimai-cli/releases
    work=$(mktemp -d "${TMPDIR:-/tmp}/kimai.XXXXXXXX")
    pending=
    trap 'rm -rf "$work"; if [ -n "$pending" ]; then rm -f "$pending"; fi' EXIT
    trap 'exit 1' HUP INT TERM

    # Resolve the version once so a new release cannot change the archive mid-install.
    download "$releases/latest/download/checksums.txt" "$work/checksums.txt"
    entry=$(awk -v target="${os}_${arch}" '
        NF == 2 && $2 ~ ("^kimai_[0-9]+[.][0-9]+[.][0-9]+_" target "[.]tar[.]gz$") {
            count++
            print $1, $2
        }
        END { if (count != 1) exit 1 }
    ' "$work/checksums.txt") || fail "Expected one release archive for $os/$arch."
    expected=${entry%% *}
    archive=${entry#* }
    version=${archive#kimai_}
    version=${version%%_*}
    download "$releases/download/v$version/$archive" "$work/archive.tar.gz"
    if command -v sha256sum >/dev/null 2>&1; then
        digest=$(sha256sum < "$work/archive.tar.gz")
    elif command -v shasum >/dev/null 2>&1; then
        digest=$(shasum -a 256 < "$work/archive.tar.gz")
    else
        fail "Install sha256sum or shasum to verify the release."
    fi
    [ "${digest%% *}" = "$expected" ] || fail "SHA-256 mismatch for $archive."

    tar -xOzf "$work/archive.tar.gz" kimai > "$work/kimai"
    tar -xOzf "$work/archive.tar.gz" skills/kimai/SKILL.md > "$work/SKILL.md"
    [ -s "$work/kimai" ] && [ -s "$work/SKILL.md" ] || fail "Incomplete release archive."
    mkdir -p "$bin" "$codex" "$claude"
    for file in "$bin/kimai" "$codex/SKILL.md" "$claude/SKILL.md"; do
        if [ -L "$file" ] || { [ -e "$file" ] && [ ! -f "$file" ]; }; then
            fail "Refusing to replace $file. Move it first."
        fi
    done
    put "$work/kimai" "$bin/kimai" 755
    put "$work/SKILL.md" "$codex/SKILL.md" 644
    put "$work/SKILL.md" "$claude/SKILL.md" 644

    echo "Installed Kimai CLI v$version in $bin and the skill for Codex and Claude Code."
    if [ "$(command -v kimai || true)" != "$bin/kimai" ]; then
        echo 'To use this installation, add this line to your shell profile and run it now:'
        printf '%s\n' "export PATH=\"\$HOME/.local/bin:\$PATH\""
    fi
    echo "Start a new agent session to use the skill."
}

main

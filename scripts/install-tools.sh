#!/usr/bin/env bash
# Install pinned, checksum-verified release binaries into <dir>.
# usage: scripts/install-tools.sh <dir> [golangci-lint|lychee|gitleaks ...]  (default: all)
set -euo pipefail

GOLANGCI_LINT_VERSION=2.14.0
LYCHEE_VERSION=0.24.2
GITLEAKS_VERSION=8.30.1

dest=${1:?usage: scripts/install-tools.sh <dir> [tool ...]}
shift
[ "$#" -gt 0 ] || set -- golangci-lint lychee gitleaks

case "$(uname -s)/$(uname -m)" in
  Linux/x86_64)
    go_platform=linux-amd64 golangci_sha=ab90aeb7b066f92a33415b638a50fe5344bbb75a0d32ad30cc248d88f81032ab
    lychee_target=x86_64-unknown-linux-gnu lychee_sha=1f4e0ef7f6554a6ed33dd7ac144fb2e1bbed98598e7af973042fc5cd43951c9a
    gitleaks_target=linux_x64 gitleaks_sha=551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb ;;
  Linux/aarch64 | Linux/arm64)
    go_platform=linux-arm64 golangci_sha=ee7ec5f3453d15ddf106fae5a4d6c71737712348a979d1fe9cd52ec7ea299bae
    lychee_target=aarch64-unknown-linux-gnu lychee_sha=91a7bd65685da41b90ccb9bc867a3d649a7818042dae04ff405e55a25bddee4c
    gitleaks_target=linux_arm64 gitleaks_sha=e4a487ee7ccd7d3a7f7ec08657610aa3606637dab924210b3aee62570fb4b080 ;;
  Darwin/arm64)
    go_platform=darwin-arm64 golangci_sha=5ef5f36a7147e91dc58ef9ef4d11bb7bad5ead0c76eb6c01327a73c641d1dcc3
    lychee_target=aarch64-apple-darwin lychee_sha=c9d3740ea2d891854d37116c9fba840f37b6e7c89d330e7db84ac333631c4977
    gitleaks_target=darwin_arm64 gitleaks_sha=b40ab0ae55c505963e365f271a8d3846efbc170aa17f2607f13df610a9aeb6a5 ;;
  Darwin/x86_64)
    go_platform=darwin-amd64 golangci_sha=a5667c1c3536be1740133213e1e822bfb8f0d98ea12903174d6d5f635e4ed68d
    lychee_target=x86_64-apple-darwin lychee_sha=887503a9cff667d322b8d0892b40bf49976eb9507af8483220a3706cdad55978
    gitleaks_target=darwin_x64 gitleaks_sha=dfe101a4db2255fc85120ac7f3d25e4342c3c20cf749f2c20a18081af1952709 ;;
  *)
    echo "error: unsupported platform $(uname -s)/$(uname -m)" >&2
    exit 1 ;;
esac

mkdir -p "$dest"
work=$(mktemp -d "$dest/.install.XXXXXX")
trap 'rm -rf "$work"' EXIT

fetch() { # url sha256
  local file="$work/${1##*/}" actual
  curl -fsSL --retry 3 --max-time 300 -o "$file" "$1"
  if command -v sha256sum >/dev/null; then
    actual=$(sha256sum "$file")
  else
    actual=$(shasum -a 256 "$file")
  fi
  if [ "${actual%% *}" != "$2" ]; then
    echo "error: checksum mismatch for $1" >&2
    exit 1
  fi
  tar -xzf "$file" -C "$work"
}

for tool in "$@"; do
  case "$tool" in
    golangci-lint)
      name="golangci-lint-${GOLANGCI_LINT_VERSION}-${go_platform}"
      fetch "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/${name}.tar.gz" "$golangci_sha"
      install -m 0755 "$work/$name/golangci-lint" "$dest/golangci-lint" ;;
    lychee)
      fetch "https://github.com/lycheeverse/lychee/releases/download/lychee-v${LYCHEE_VERSION}/lychee-${lychee_target}.tar.gz" "$lychee_sha"
      install -m 0755 "$work/lychee-${lychee_target}/lychee" "$dest/lychee" ;;
    gitleaks)
      fetch "https://github.com/gitleaks/gitleaks/releases/download/v${GITLEAKS_VERSION}/gitleaks_${GITLEAKS_VERSION}_${gitleaks_target}.tar.gz" "$gitleaks_sha"
      install -m 0755 "$work/gitleaks" "$dest/gitleaks" ;;
    *)
      echo "error: unknown tool $tool" >&2
      exit 1 ;;
  esac
done

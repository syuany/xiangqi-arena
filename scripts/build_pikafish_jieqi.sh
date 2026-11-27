#!/usr/bin/env bash
#
# Clones and builds Pikafish (jieqi_old branch) as a standalone UCI Jieqi AI
# engine binary (PikaJieQi, USE_NNUEEVAL=0, zero external NNUE file required).
# Conforms to Google Shell Style Guide (docs/styleguide/shellguide.md).

set -euo pipefail

readonly ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
readonly DEFAULT_REPO_URL="https://github.com/official-pikafish/Pikafish.git"
readonly DEFAULT_BRANCH="jieqi_old"
readonly DEFAULT_COMMIT="23b9466c"
readonly DEFAULT_TARGET_DIR="${ROOT_DIR}/third_party/pikafish-jieqi"

err() {
  echo "[pikafish] ERROR: $*" >&2
}

info() {
  echo "[pikafish] $*"
}

detect_arch() {
  local machine flags
  if [[ -n "${ARCH:-}" ]]; then
    echo "${ARCH}"
    return
  fi

  machine="$(uname -m)"
  case "${machine}" in
    x86_64|amd64)
      if [[ -r /proc/cpuinfo ]]; then
        flags="$(grep -m1 '^flags' /proc/cpuinfo || true)"
        if grep -qw 'bmi2' <<<"${flags}" && grep -qw 'avx2' <<<"${flags}"; then
          echo "x86-64-bmi2"
          return
        fi
        if grep -qw 'avx2' <<<"${flags}"; then
          echo "x86-64-avx2"
          return
        fi
        if grep -qw 'popcnt' <<<"${flags}"; then
          echo "x86-64-modern"
          return
        fi
      fi
      echo "x86-64-modern"
      ;;
    aarch64|arm64)
      echo "armv8"
      ;;
    *)
      echo "general-64"
      ;;
  esac
}

detect_jobs() {
  if command -v nproc >/dev/null 2>&1; then
    nproc
  elif command -v sysctl >/dev/null 2>&1; then
    sysctl -n hw.ncpu
  else
    echo "4"
  fi
}

main() {
  local target_dir repo_url branch commit arch jobs src_dir bin_name
  target_dir="${1:-${PIKAFISH_DIR:-${DEFAULT_TARGET_DIR}}}"
  repo_url="${PIKAFISH_REPO:-${DEFAULT_REPO_URL}}"
  branch="${PIKAFISH_BRANCH:-${DEFAULT_BRANCH}}"
  commit="${PIKAFISH_COMMIT:-${DEFAULT_COMMIT}}"
  arch="$(detect_arch)"
  jobs="$(detect_jobs)"

  if ! command -v git >/dev/null 2>&1; then
    err "git is required to clone Pikafish."
    exit 1
  fi
  if ! command -v make >/dev/null 2>&1; then
    err "make is required to build Pikafish."
    exit 1
  fi

  mkdir -p "$(dirname "${target_dir}")"
  if [[ ! -d "${target_dir}/.git" ]]; then
    info "Cloning ${repo_url} (branch=${branch}) -> ${target_dir}"
    git clone --branch "${branch}" "${repo_url}" "${target_dir}"
  else
    info "Updating existing Pikafish checkout in ${target_dir}"
    git -C "${target_dir}" fetch origin "${branch}"
  fi

  if [[ -n "${commit}" ]]; then
    info "Checking out pinned commit ${commit}"
    git -C "${target_dir}" checkout --quiet "${commit}"
  else
    git -C "${target_dir}" checkout --quiet "${branch}"
  fi

  src_dir="${target_dir}/src"
  if [[ ! -f "${src_dir}/Makefile" ]]; then
    err "Makefile not found under ${src_dir}"
    exit 1
  fi

  info "Building PikaJieQi (ARCH=${arch}, jobs=${jobs})..."
  make -C "${src_dir}" build ARCH="${arch}" -j"${jobs}"

  bin_name="PikaJieQi"
  if [[ -f "${src_dir}/PikaJieQi.exe" ]]; then
    bin_name="PikaJieQi.exe"
  fi
  if [[ ! -x "${src_dir}/${bin_name}" ]]; then
    err "Build completed but ${src_dir}/${bin_name} was not found."
    exit 1
  fi

  info "Built successfully: ${src_dir}/${bin_name}"
  info "Export PIKAFISH_BIN=${src_dir}/${bin_name} to enable Pikafish AI in gateway."
}

main "$@"

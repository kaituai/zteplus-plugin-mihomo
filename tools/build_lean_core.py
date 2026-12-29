#!/usr/bin/env python3
"""Build a low-memory, uncompressed (non-UPX) mihomo ARM64 ELF for ZTE routers.

Why a custom build?
- Official mihomo releases compile with `-tags with_gvisor` plus Tailscale, ZeroTier,
  EasyTier and NaiveProxy, producing a 60.2 MiB ELF. On 512 MiB routers (e.g. ZTE Nebula
  MAX / SR1010), `/var` tmpfs is only 55 MiB so the 60.2 MiB ELF cannot even fit, and
  tmpfs `shmem` pages inside a plugin cgroup are unreclaimable on swapless kernels.
- This build uses official mihomo source at the pinned tag with official build tags:
  `with_low_memory no_tailscale no_zerotier no_easytier no_naive` (no gVisor TUN stack,
  no virtual mesh VPNs, keeps redir-port, DNS/Fake-IP, Sniffer, MRS and all mainstream
  proxy protocols VLESS/VMess/SS/SSR/Trojan/Hy1/Hy2/TUIC/AnyTLS/Mieru/Snell/SSH/WG/etc.).
- Result: ~35.1 MiB uncompressed ELF (code pages stay file-backed & reclaimable), ~8.9 MiB xz.
"""
from __future__ import annotations

import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_VERSION = os.environ.get("MIHOMO_VERSION", "v1.19.36").strip() or "v1.19.36"
LEAN_TAGS = "with_low_memory no_tailscale no_zerotier no_easytier no_naive"


def build_lean_core(version: str = DEFAULT_VERSION, force: bool = False) -> Path:
    cache_dir = ROOT / ".cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    out_elf = cache_dir / f"mihomo-lean-arm64-{version}"
    if not force and out_elf.exists() and out_elf.stat().st_size > 20_000_000:
        data = out_elf.read_bytes()[:20]
        if data[:4] == b"\x7fELF" and data[18] == 183:
            print(f"[lean-core] using cached {out_elf} ({out_elf.stat().st_size:,} bytes)")
            return out_elf

    src_cache = cache_dir / f"mihomo-src-{version}"
    if not (src_cache / "go.mod").exists():
        if src_cache.exists():
            shutil.rmtree(src_cache, ignore_errors=True)
        print(f"[lean-core] cloning MetaCubeX/mihomo {version} ...")
        subprocess.check_call([
            "git", "clone", "--depth", "1", "--branch", version,
            "https://github.com/MetaCubeX/mihomo.git", str(src_cache),
        ])

    tmp_out = src_cache / f"mihomo-lean-{version}-arm64"
    if tmp_out.exists():
        tmp_out.unlink()
    ldflags = f"-X github.com/metacubex/mihomo/constant.Version={version}-lean -w -s -buildid="
    env = dict(
        os.environ,
        CGO_ENABLED="0",
        GOOS="linux",
        GOARCH="arm64",
        GOTELEMETRY="off",
        GOPROXY=os.environ.get("GOPROXY") or "https://goproxy.cn,https://proxy.golang.org,direct",
    )
    print(f"[lean-core] building linux/arm64 tags='{LEAN_TAGS}' ...")
    subprocess.check_call(
        ["go", "build", "-trimpath", f"-tags={LEAN_TAGS}", f"-ldflags={ldflags}", "-o", str(tmp_out), "."],
        cwd=str(src_cache),
        env=env,
    )
    data = tmp_out.read_bytes()
    if data[:4] != b"\x7fELF" or len(data) < 20_000_000 or data[18] != 183:
        raise RuntimeError(f"built core is not a valid ARM64 ELF (size={len(data)})")
    shutil.copyfile(tmp_out, out_elf)
    print(f"[lean-core] OK -> {out_elf} ({len(data)/1048576:.2f} MiB, uncompressed non-UPX ELF)")
    return out_elf


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--version", default=DEFAULT_VERSION)
    p.add_argument("--force", action="store_true")
    args = p.parse_args()
    build_lean_core(args.version.strip(), args.force)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

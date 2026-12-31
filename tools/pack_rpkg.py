#!/usr/bin/env python3
"""Build mihomo .rpkg (RPKG v1) offline on Windows/Linux/macOS with Python stdlib only.

- Cross-compiles companion for linux/arm64 (CGO_ENABLED=0, static ELF).
- Downloads official MetaCubeX/mihomo ARM64 release if not cached (verifies ELF header).
- Compresses both ELF binaries with LZMA2 dict=2MiB + CRC32 (safe for 24-32MiB cgroup unpack).
- Packs deterministic tar archive with manifest files[] SHA-256 digests and optional Ed25519 signature.
- Verifies the output with official tools/verify_rpkg.py.
"""
from __future__ import annotations

import argparse
import gzip
import hashlib
import io
import json
import lzma
import os
from pathlib import Path
import subprocess
import sys
import shutil
import tempfile
import tarfile
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "tools"))
import ed25519_pure  # noqa: E402
from build_lean_core import build_lean_core  # noqa: E402

MIHOMO_VERSION = os.environ.get("MIHOMO_VERSION", "v1.19.36").strip() or "v1.19.36"
MIHOMO_ASSET = f"mihomo-linux-arm64-{MIHOMO_VERSION}.gz"
MIHOMO_URL = f"https://github.com/MetaCubeX/mihomo/releases/download/{MIHOMO_VERSION}/{MIHOMO_ASSET}"


def xz_compress(data: bytes) -> bytes:
    filters = [{"id": lzma.FILTER_LZMA2, "preset": 9 | lzma.PRESET_EXTREME, "dict_size": 2 * 1024 * 1024}]
    return lzma.compress(data, format=lzma.FORMAT_XZ, check=lzma.CHECK_CRC32, filters=filters)


def sha256_hex(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


UPX_VERSION = "4.2.4"


def ensure_upx_bin() -> str:
    """Return path to a working UPX binary (env UPX_BIN, PATH, or cached download)."""
    env_upx = os.environ.get("UPX_BIN", "").strip()
    if env_upx and Path(env_upx).exists():
        return env_upx
    import shutil
    which = shutil.which("upx")
    if which:
        return which

    cache_dir = ROOT / ".cache" / "tools"
    cache_dir.mkdir(parents=True, exist_ok=True)
    import platform
    system = platform.system().lower()
    if system == "windows":
        exe = cache_dir / "upx.exe"
        if exe.exists():
            return str(exe)
        url = f"https://github.com/upx/upx/releases/download/v{UPX_VERSION}/upx-{UPX_VERSION}-win64.zip"
        print(f"[pack] downloading UPX {UPX_VERSION} for Windows ...")
        req = urllib.request.Request(url, headers={"User-Agent": "mihomo-pack"})
        data = urllib.request.urlopen(req, timeout=60).read()
        with zipfile.ZipFile(io.BytesIO(data)) as zf:
            for name in zf.namelist():
                if name.endswith("upx.exe"):
                    exe.write_bytes(zf.read(name))
                    return str(exe)
        raise RuntimeError("upx.exe not found inside downloaded zip")

    exe = cache_dir / "upx"
    if exe.exists():
        return str(exe)
    url = f"https://github.com/upx/upx/releases/download/v{UPX_VERSION}/upx-{UPX_VERSION}-amd64_linux.tar.xz"
    print(f"[pack] downloading UPX {UPX_VERSION} for Linux ...")
    req = urllib.request.Request(url, headers={"User-Agent": "mihomo-pack"})
    data = urllib.request.urlopen(req, timeout=60).read()
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:xz") as tf:
        for m in tf.getmembers():
            if m.name.endswith("/upx") or m.name == "upx":
                f = tf.extractfile(m)
                if f:
                    exe.write_bytes(f.read())
                    exe.chmod(0o755)
                    return str(exe)
    raise RuntimeError("upx binary not found inside downloaded tarball")


def ensure_upx_mihomo_elf(raw_elf: bytes | None = None) -> bytes:
    cache_dir = ROOT / ".cache"
    cache_dir.mkdir(exist_ok=True)
    upx_cache = cache_dir / f"mihomo-linux-arm64-upx-{MIHOMO_VERSION}"
    if upx_cache.exists():
        b = upx_cache.read_bytes()
        if b[:4] == b"\x7fELF" and b"UPX!" in b[:256] and len(b) < 30_000_000:
            return b

    if raw_elf is None:
        raw_elf = ensure_mihomo_elf()
    upx_bin = ensure_upx_bin()
    tmp = cache_dir / f"mihomo-upx-work-{os.getpid()}"
    tmp.write_bytes(raw_elf)
    try:
        subprocess.check_call([upx_bin, "--best", "--lzma", "--force", str(tmp)], timeout=300)
        packed = tmp.read_bytes()
        if packed[:4] != b"\x7fELF" or int.from_bytes(packed[18:20], "little") != 183:
            raise RuntimeError("UPX output is not AArch64 ELF")
        if not (10_000_000 < len(packed) < 30_000_000):
            raise RuntimeError(f"unexpected UPX binary size: {len(packed)}")
        upx_cache.write_bytes(packed)
        return packed
    finally:
        tmp.unlink(missing_ok=True)


def ensure_mihomo_elf() -> bytes:
    cache_dir = ROOT / ".cache"
    cache_dir.mkdir(exist_ok=True)
    elf_path = cache_dir / f"mihomo-linux-arm64-{MIHOMO_VERSION}"
    if elf_path.exists() and elf_path.stat().st_size > 10_000_000:
        data = elf_path.read_bytes()
        if data[:4] == b"\x7fELF":
            return data

    gz_cache = cache_dir / MIHOMO_ASSET
    raw = None
    if gz_cache.exists():
        try:
            candidate = gzip.decompress(gz_cache.read_bytes())
            if candidate[:4] == b"\x7fELF":
                raw = candidate
        except Exception:
            print("[pack] ignoring incomplete/corrupt gz cache, re-downloading...")
            gz_cache.unlink(missing_ok=True)
    if raw is None:
        urls = [
            f"https://gh-proxy.com/{MIHOMO_URL}",
            MIHOMO_URL,
            f"https://ghproxy.net/{MIHOMO_URL}",
        ]
        last_err = None
        for u in urls:
            print(f"[pack] downloading official mihomo {MIHOMO_VERSION} ARM64 from {u.split('/')[2]} ...")
            try:
                req = urllib.request.Request(u, headers={"User-Agent": "mihomo-pack"})
                with urllib.request.urlopen(req, timeout=60) as resp:
                    data = resp.read()
                candidate = gzip.decompress(data)
                if candidate[:4] != b"\x7fELF":
                    raise RuntimeError("payload is not ELF")
                gz_cache.write_bytes(data)
                raw = candidate
                last_err = None
                break
            except Exception as e:
                last_err = e
                print(f"[pack] download attempt failed: {e}")
        if last_err is not None:
            raise last_err
    if raw is None:
        raise RuntimeError("failed to obtain valid mihomo ELF")
    if int.from_bytes(raw[18:20], "little") != 183:
        raise RuntimeError("downloaded mihomo ELF is not AArch64")
    elf_path.write_bytes(raw)
    return raw


def ensure_xz_tools() -> None:
    sample = b"zteplus-mihomo" * 1024
    comp = xz_compress(sample)
    if lzma.decompress(comp) != sample:
        raise RuntimeError("xz compression sanity failed")


def load_or_create_seed(key_path: Path | None) -> bytes | None:
    if key_path is None:
        return None
    raw = key_path.read_text(encoding="utf-8").strip()
    prefix = "rpkg-v1-seed "
    if raw.startswith(prefix):
        raw = raw[len(prefix):]
    seed = bytes.fromhex(raw.strip())
    if len(seed) != 32:
        raise RuntimeError("signing seed must be 32 bytes hex (64 hex chars)")
    return seed


def build(out_path: Path, key_path: Path | None = None, pub_out: Path | None = None, skip_mihomo: bool = False, raw_core: bool = False, upx_gz_out: Path | None = None) -> dict:
    manifest = json.loads((ROOT / "manifest.json").read_text(encoding="utf-8"))
    manifest["files"] = {}
    if skip_mihomo:
        # Slim package marker so companion knows offline bundle is absent (it auto-bootstraps into tmpfs).
        manifest["description"] = manifest["description"] + "（精简版：首次启动自动下载官方 mihomo 内核）"

    stage: dict[str, bytes] = {}
    for rel in [
        "manifest.json",
        "ui-schema.json",
        "README.md",
        "THIRD_PARTY_NOTICES.md",
        "assets/icon.svg",
        "bin/run.sh",
        "scripts/down.sh",
        "scripts/net_up.sh",
        "scripts/net_down.sh",
        "scripts/status.sh",
    ]:
        src = ROOT / rel
        if src.exists():
            data = src.read_bytes()
            if rel.endswith(".sh"):
                data = data.replace(b"\r\n", b"\n")
            stage[rel] = data

    build_id = f"{manifest.get('version', 'dev')}-r{manifest.get('revision', 0)}"
    print(f"[pack] cross-compiling companion (linux/arm64, CGO_ENABLED=0, buildID={build_id})...")
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="arm64", GOTELEMETRY="off")
    (ROOT / "build").mkdir(exist_ok=True)
    subprocess.check_call(
        [
            "go", "build", "-trimpath", "-buildvcs=false",
            f"-ldflags=-s -w -X main.buildID={build_id}", "-o", str(ROOT / "build" / "companion-arm64"), "./cmd/mihomo",
        ],
        cwd=str(ROOT), env=env,
    )
    companion_elf = (ROOT / "build" / "companion-arm64").read_bytes()

    stage["bin/companion.xz"] = xz_compress(companion_elf)
    print(f"[pack] companion raw={len(companion_elf):,} B -> xz={len(stage['bin/companion.xz']):,} B")

    # Bundle UPX-packed lean ELF (xz wrapper): the ELF unpacked into tmpfs is ~8.3 MiB instead of 35.1 MiB
    # (saves ~26 MiB tmpfs so host .exec-cache for other plugins and firmware OTA have ample headroom, Issue #9).
    lean_elf = build_lean_core(MIHOMO_VERSION).read_bytes()
    upx_cache = ROOT / ".cache" / f"mihomo-lean-arm64-upx-{MIHOMO_VERSION}"
    if upx_cache.exists() and upx_cache.stat().st_size > 4_000_000:
        upx_elf = upx_cache.read_bytes()
    else:
        upx_bin = ensure_upx_bin()
        fd, tmp_name = tempfile.mkstemp(suffix=".elf", dir=str(ROOT / ".cache"))
        os.close(fd)
        tmp_upx = Path(tmp_name)
        tmp_upx.write_bytes(lean_elf)
        os.chmod(str(tmp_upx), 0o755)
        try:
            subprocess.check_call([upx_bin, "--best", "--lzma", "--force", str(tmp_upx)], timeout=300)
            upx_elf = tmp_upx.read_bytes()
            if upx_elf[:4] != b"\x7fELF" or not (4_000_000 < len(upx_elf) < 20_000_000):
                raise RuntimeError(f"unexpected UPX lean ELF size: {len(upx_elf)}")
            shutil.copyfile(tmp_upx, upx_cache)
        finally:
            tmp_upx.unlink(missing_ok=True)
    if upx_gz_out is not None:
        upx_gz_out.parent.mkdir(parents=True, exist_ok=True)
        _buf = io.BytesIO()
        with gzip.GzipFile(filename="", mode="wb", fileobj=_buf, compresslevel=9, mtime=0) as _gz:
            _gz.write(upx_elf)
        upx_gz_out.write_bytes(_buf.getvalue())
        print(f"[pack] slim bootstrap UPX lean core .gz -> {upx_gz_out} ({upx_gz_out.stat().st_size:,} bytes)")
    if not skip_mihomo:
        stage["bin/mihomo.xz"] = xz_compress(upx_elf)
        stage["bin/mihomo.version"] = (MIHOMO_VERSION + "-lean-upx\n").encode("utf-8")
        print(f"[pack] UPX lean mihomo upx={len(upx_elf):,} B -> xz={len(stage['bin/mihomo.xz']):,} B ({MIHOMO_VERSION} lean-upx)")

    digests = {k: sha256_hex(v) for k, v in stage.items() if k != "manifest.json"}
    manifest["files"] = digests
    manifest_bytes = (json.dumps(manifest, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    stage["manifest.json"] = manifest_bytes

    seed = load_or_create_seed(key_path)
    pub_path = None
    if seed is not None:
        pub = ed25519_pure.public_key(seed)
        manifest["publisher"] = hashlib.sha256(pub).hexdigest()
        manifest_bytes = (json.dumps(manifest, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
        stage["manifest.json"] = manifest_bytes
        sig = ed25519_pure.sign(seed, b"rpkg-v1\n" + manifest_bytes)
        stage["signature.sig"] = sig
        pub_path = pub_out if pub_out is not None else key_path.with_suffix(".pub")
        pub_path.write_text("rpkg-v1-public " + pub.hex() + "\n", encoding="ascii")

    out_path.parent.mkdir(parents=True, exist_ok=True)
    tar_buf = io.BytesIO()
    with tarfile.open(fileobj=tar_buf, mode="w", format=tarfile.USTAR_FORMAT) as tf:
        for name in sorted(stage.keys()):
            content = stage[name]
            info = tarfile.TarInfo(name=name)
            info.size = len(content)
            info.mtime = 0
            info.uid = 0
            info.gid = 0
            info.mode = 0o755 if (name.startswith("bin/") or name.startswith("scripts/") or name.endswith(".sh")) else 0o644
            tf.addfile(info, io.BytesIO(content))
    out_path.write_bytes(tar_buf.getvalue())

    verify_cmd = [sys.executable, "-I", str(ROOT / "tools" / "verify_rpkg.py"), "--in", str(out_path)]
    if pub_path is not None:
        verify_cmd += ["--pub", str(pub_path)]
    subprocess.check_call(verify_cmd)

    print(f"[pack] OK -> {out_path} ({out_path.stat().st_size:,} bytes)")
    return {"out": str(out_path), "size": out_path.stat().st_size}


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out", type=Path, default=ROOT / "dist" / "mihomo-arm64.rpkg")
    p.add_argument("--key", type=Path, help="optional Ed25519 private seed file (0600)")
    p.add_argument("--pub-out", type=Path, help="optional path to write publisher .pub file")
    p.add_argument("--slim", "--skip-mihomo", dest="skip_mihomo", action="store_true", help="build slim variant (~2.5 MiB) without bundled mihomo binary (downloads core on first start)")
    p.add_argument("--raw-core", action="store_true", default=True, help="bundle uncompressed official core (default, lowest runtime RAM)")
    p.add_argument("--upx-core", action="store_true", help=argparse.SUPPRESS)  # kept as ignored legacy flag; UPX is never bundled
    p.add_argument("--upx-gz-out", type=Path, help="also write UPX-compressed core .gz used by slim bootstrap download")
    args = p.parse_args()
    ensure_xz_tools()
    build(
        args.out.resolve(),
        args.key.resolve() if args.key else None,
        args.pub_out.resolve() if args.pub_out else None,
        args.skip_mihomo,
        not args.upx_core,
        args.upx_gz_out.resolve() if args.upx_gz_out else None,
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

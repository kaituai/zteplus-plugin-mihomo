# Third-Party Notices

This plugin package redistributes mihomo built from upstream source code:

## mihomo (Clash.Meta)

- Project: https://github.com/MetaCubeX/mihomo
- Source tag: `v1.19.36`
- Build configuration: built from unmodified upstream source at tag `v1.19.36` using `CGO_ENABLED=0 GOOS=linux GOARCH=arm64`
  and mihomo's official build tags `with_low_memory no_tailscale no_zerotier no_easytier no_naive`
  (no gVisor TUN stack and no mesh-VPN plugins; uncompressed ELF so code pages remain file-backed and reclaimable).
  The reproducible build script is included in this repository at `tools/build_lean_core.py`.
- License: GNU General Public License v3.0 (GPL-3.0)
- Copyright: The mihomo contributors

`mihomo` is invoked by this plugin's companion supervisor as a separate child process,
reading a standard mihomo YAML configuration generated from user settings.
The full text of GPL-3.0 is included in the repository root `LICENSE` file and is also
available from https://www.gnu.org/licenses/gpl-3.0.html and the upstream repository above.

## ulikunitz/xz

- Project: https://github.com/ulikunitz/xz
- Version: `v0.5.17`
- License: BSD 3-Clause License
- Usage: pure-Go XZ stream decompression inside the companion binary (`bin/run.sh` fallback / core recovery).


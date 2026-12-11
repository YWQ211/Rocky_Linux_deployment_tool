# Changes

## 1.1.1 — 2026-12-11

- Retry failed Release downloads once using HTTP/1.1 for networks where curl's HTTP/2 transfer fails.
- Print the executable's actual path in network recovery commands so standalone Release binaries work from another directory.

## 1.1.0 — 2026-12-11

- Add interactive IPv4 configuration: static address, netmask, gateway, DNS and DHCP.
- Add `network show`, `configure`, `confirm` and `rollback`, with root checks and previews.
- Scope network support to CentOS 7/8 and Rocky 8/9/10 without changing package deployment gates.
- Save without activation by default; explicit activation uses an independent systemd recovery timer and the actually applied NetworkManager configuration.
- Add Chinese, English and Japanese network guides and prompts.

## 1.0.1 — 2026-11-02

- Recognize Rocky 8 system Python when standard entrypoints resolve to `/usr/libexec/platform-python3.6`; continue rejecting custom runtimes.
- Verify effective pip sources with both pip 9 and newer versions. Integration runs now fail on unexpected exit codes or failed cases.
- Build versioned artifacts under `dist/1.0.1`, preserving earlier releases.

## 1.0.0 — 2026-11-01

- Inspect development environments before installation. Existing environments stay unchanged unless updating is explicitly selected. `--yes` alone does not authorize upgrades.
- Create isolated Python environments with `--venv`.
- Configure and restore user-scoped pip, npm, Maven and Go sources, preserving unrelated settings and credentials.
- Validate, export and apply strict JSON deployment profiles.
- Export and import offline RPM repositories with streaming validation, platform checks, SHA256 and trusted signatures.
- Keep Chinese, English and Japanese interfaces and documentation.

## 0.1.0 — 2026-10-30

- System checks, Rocky repository mirrors, local RPM repositories and development presets.
- Interactive menu, command mode, previews, backups and logs.

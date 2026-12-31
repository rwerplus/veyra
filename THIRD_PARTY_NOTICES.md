# Velora third-party notices

Velora uses the following components as pinned in `go.mod` / `go.sum`:

- sing-box **v1.14.11**, Copyright (C) 2022 by nekohasekai, GPL-3.0-or-later. [Source and license](https://github.com/SagerNet/sing-box/tree/v1.14.11). Velora is independent and is not endorsed by sing-box.
- Viva **v0.7.1**, [source and license](https://github.com/vivaui/viva/tree/v0.7.1).
- The remaining Go modules are pinned in the module manifest and checksum file. Their original notices and license files apply.

Corresponding Velora source, dependency versions, build procedure and test workflow for a binary release are available in the source archive for its exact GitHub tag at https://github.com/rwerplus/veyra/releases. The source archive includes `go.mod`, `go.sum`, `scripts/package-desktop.sh` and `.github/workflows/desktop-release.yml`. Pinned third-party sources can be retrieved using their public module paths and versions, and remain governed by their respective licenses.

React desktop builds embed the production React interface in Wails/WebView. The exact installed frontend dependency list, the original shadcn/ui license and individual third-party license texts are shipped in the bundled consolidated notice file. Legacy non-React builds use Viva. For each package, the exact corresponding repository commit is identified in LICENSES.txt.

## Desktop rule data and icons

- [Loyalsoldier/clash-rules](https://github.com/Loyalsoldier/clash-rules) is distributed under [GPL-3.0](https://github.com/Loyalsoldier/clash-rules/blob/master/LICENSE). Velora embeds the unmodified YAML release payloads in `internal/core/rulesets/snapshot.zip` and compiles them into local sing-box binaries on first use. The local manifest records both SHA-256 digests. The packing tool is `scripts/pack-rules.go` and the compilation code is in `internal/core/rulesets`. The bundled GPL text is included in the consolidated licenses.
- [flag-icons](https://github.com/lipis/flag-icons) supplies local region flags under the MIT license.

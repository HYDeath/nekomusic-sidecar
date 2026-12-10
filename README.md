# nekomusic-sidecar

Local-only music backend for NekoVideoPlugin. It wraps `music-lib` for
Netease / QQ / Kugou and never writes `cookies.json`. Licensed AGPL-3.0
(see LICENSE and NOTICE).

The Paper plugin extracts the matching binary, binds it to `127.0.0.1:0`,
and sends `X-Neko-Token` plus a per-request `X-Music-Cookie`.

```text
GET  /health
GET  /search?q=&type=song|playlist&source=
GET  /url?source=&id=
GET  /song?source=&id=
GET  /lyric?source=&id=
GET  /playlist/detail?source=&id=
GET  /playlist/recommend?source=
GET  /playlist/user?source=&page=&limit=
POST /qr/:source
GET  /qr/:source?key=
```

Build:

```powershell
./build.ps1
```

## Source

This repository is the published source of the sidecar binaries that ship
inside NekoVideoPlugin (`natives/music/nekomusic-*`), as required by the
AGPL-3.0. `build.ps1` writes into the plugin's resource folder when it sits in
the NekoVideoReborn tree; standalone, build with
`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" .`

# Example Crash Reporter Server

Open-source Go reference for accepting [Blazium Engine](https://github.com/blazium-games/blazium) crash reports. Stores dumps on the local filesystem, stackwalks them with a bundled Breakpad helper, and can post a Discord webhook. Not a hosted product.

Companion sidecar: [example_crash_reporter_project](https://github.com/blazium-games/example_crash_reporter_project). Module test project: [crash_reporter_module_tests](https://github.com/blazium-games/crash_reporter_module_tests).

## Build tools

Requires CMake and MSVC (Windows) or a C++17 compiler (Linux).

```text
cmake -S . -B build -A x64
cmake --build build --config Release
```

Outputs (Windows):

- `build/Release/minidump_reader.exe` — prints a human-readable stack from a `.dmp`
- `build/Release/dump_syms.exe` — extracts Breakpad `.sym` from a PDB/EXE (needs the Visual Studio DIA SDK)

```text
minidump_reader [--symbols testdata/symbols] [--out stackwalk.txt] crash.dmp
```

## Run

```text
go run . -addr 127.0.0.1:8090 -data ./crash_store
go run . -addr 127.0.0.1:8090 -data ./crash_store -api-key public-client-key -stackwalk-bin build/Release/minidump_reader.exe
```

Copy `.env.example` to `.env` and set `DISCORD_WEBHOOK_URL` if you want Discord posts. `CRASH_STACKWALK_BIN` and `CRASH_SYMBOLS_DIR` override empty flags. The webhook URL is a secret; do not commit it.

Docker:

```text
docker compose up --build
```

## HTTP contract

| Method | Path | Role |
|--------|------|------|
| GET | `/health` | Liveness |
| POST | `/v1/reports` | Multipart: `dump` (`.dmp`), `metadata` (JSON), optional `log` |
| GET | `/v1/reports` | List `{id, timestamp, app_id}` |
| GET | `/v1/reports/{id}` | Metadata plus download links, `analysis`, `discord` |
| GET | `/v1/reports/{id}/stack` | Breakpad stackwalk text |
| POST | `/v1/reports/{id}/analyze` | Re-run stackwalk and Discord |

Optional header: `X-API-Key`. Max body 64 MiB. Non-`.dmp` dump parts are rejected. Stackwalk or Discord failures do not fail ingest (`201`).

### Metadata JSON

```json
{
  "id": "report-id",
  "engine_version": "...",
  "engine_hash": "...",
  "app_id": "mygame",
  "app_name": "My Game",
  "app_version": "1.2.3",
  "build_channel": "release",
  "os": "Windows",
  "arch": "x86_64",
  "timestamp": "2026-01-01T00:00:00Z"
}
```

### curl

```text
curl -F dump=@crash.dmp -F metadata=@crash.json http://127.0.0.1:8090/v1/reports
```

## Blazium symbols

Generate a Breakpad symbol tree from your own `crash_reporter=yes` template (`debug_symbols=yes`):

```text
powershell -File scripts/dump_blazium_symbols.ps1 -Binary path\to\blazium.windows.template_release.x86_64.exe
```

Or set `BLAZIUM_TEMPLATE`. Layout:

```text
testdata/symbols/<module_name>/<DEBUG_ID>/<module_name>.sym
```

Do not commit the engine `.exe`, `.pdb`, or generated `.sym` files. Third-party Breakpad sources are BSD-3-Clause (`thirdparty/breakpad/LICENSE`).

## Discord

Create a webhook under Server Settings → Integrations → Webhooks. The server posts an embed (crash reason, extracted `ERROR` / `SCRIPT ERROR` lines, crashing-thread excerpt) and attaches `stackwalk.txt` (and `log.txt` when small). Pass `-discord-attach-dump` to also attach the minidump when it is under `-discord-max-attach-mb` (default 8).

Example flag shape only: `-discord-webhook https://discord.com/api/webhooks/ID/TOKEN`

## Tests

```text
go test ./...
```

Go tests mock stackwalk and Discord; they do not require CMake.

## License

MIT — see [LICENSE](LICENSE). Vendored Breakpad is BSD-3-Clause.

# Breakpad symbols

This directory is the default `CRASH_SYMBOLS_DIR` / `-symbols` tree.

Generate symbols from **your** `crash_reporter=yes` template (`debug_symbols=yes`):

```text
powershell -File scripts/dump_blazium_symbols.ps1 -Binary path\to\template.exe
```

Or set `BLAZIUM_TEMPLATE`. Do not commit generated `.sym` files or engine `.pdb` / `.exe` binaries.

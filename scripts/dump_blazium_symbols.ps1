param(
    [string]$DumpSyms = "",
    [string]$Binary = "",
    [string]$OutRoot = ""
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
if (-not $DumpSyms) {
    $DumpSyms = Join-Path $root "build\Release\dump_syms.exe"
}
if (-not $Binary) {
    $Binary = $env:BLAZIUM_TEMPLATE
}
if (-not $Binary) {
    throw "Pass -Binary or set BLAZIUM_TEMPLATE to a crash_reporter=yes template executable"
}
if (-not $OutRoot) {
    $OutRoot = Join-Path $root "testdata\symbols"
}
if (-not (Test-Path $DumpSyms)) {
    throw "dump_syms not found: $DumpSyms (build with cmake --build build --config Release --target dump_syms)"
}
if (-not (Test-Path $Binary)) {
    throw "engine binary not found: $Binary"
}

$tmp = Join-Path $env:TEMP ("blazium_" + [guid]::NewGuid().ToString() + ".sym")
$p = Start-Process -FilePath $DumpSyms -ArgumentList @($Binary) -NoNewWindow -Wait -PassThru -RedirectStandardOutput $tmp -RedirectStandardError (Join-Path $env:TEMP "dump_syms.err.txt")
if ($p.ExitCode -ne 0) {
    throw "dump_syms failed with exit $($p.ExitCode)"
}
$first = Get-Content $tmp -TotalCount 1
# MODULE os arch debug_id module_name
$parts = $first -split "\s+", 5
if ($parts.Count -lt 5 -or $parts[0] -ne "MODULE") {
    throw "unexpected MODULE line: $first"
}
$debugId = $parts[3]
$module = $parts[4]
$destDir = Join-Path $OutRoot (Join-Path $module $debugId)
New-Item -ItemType Directory -Force -Path $destDir | Out-Null
$dest = Join-Path $destDir ($module + ".sym")
Move-Item -Force $tmp $dest
# SimpleSymbolSupplier also looks for {code_file}.sym without the .pdb suffix.
if ($module.ToLower().EndsWith(".pdb")) {
    $alias = Join-Path $destDir ($module.Substring(0, $module.Length - 4) + ".sym")
    Copy-Item -Force $dest $alias
}
Write-Host "Wrote $dest"
Write-Host $first

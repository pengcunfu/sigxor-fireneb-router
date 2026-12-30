# Package the portable (green) build from dist\ into
# publish\release\<app>-<ver>-win-x64.zip plus a .sha256 file.
# Prerequisite: `make build` (dist\SigxorRouter.exe with config, docs, NOTICE).
# Usage: .\scripts\publish.ps1 [-OutputDir publish\release]
#
# Keep this script ASCII-only for Windows PowerShell 5.1.

param(
    [string]$OutputDir = ''
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$appId = 'SigxorRouter'
$runtime = 'win-x64'
$dist = Join-Path $root 'dist'

$exe = Join-Path $dist "$appId.exe"
if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    Write-Error "Missing $exe. Run 'make build' first."
    exit 1
}

$semver = (Get-Content (Join-Path $root 'VERSION') -Raw).Trim().TrimStart('v')
if ($semver -notmatch '^\d+\.\d+\.\d+$') {
    Write-Error "VERSION '$semver' is not semver"
    exit 1
}

if (-not $OutputDir) {
    $OutputDir = Join-Path $root 'publish\release'
} elseif (-not [System.IO.Path]::IsPathRooted($OutputDir)) {
    $OutputDir = Join-Path $root $OutputDir
}
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$zipName = "$appId-$semver-$runtime.zip"
$zipPath = Join-Path $OutputDir $zipName
if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }

# Compress-Archive writes entry names in the system ANSI codepage; use ZipArchive
# so entry names stay UTF-8 regardless of the system locale.
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zipStream = [System.IO.File]::Create($zipPath)
$zip = New-Object System.IO.Compression.ZipArchive($zipStream, [System.IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($file in Get-ChildItem -LiteralPath $dist -File) {
        $entry = $zip.CreateEntry($file.Name, [System.IO.Compression.CompressionLevel]::Optimal)
        $entryStream = $entry.Open()
        try {
            $fileStream = [System.IO.File]::OpenRead($file.FullName)
            try { $fileStream.CopyTo($entryStream) } finally { $fileStream.Dispose() }
        } finally { $entryStream.Dispose() }
    }
} finally {
    $zip.Dispose()
    $zipStream.Dispose()
}

$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zipPath).Hash.ToLowerInvariant()
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText("$zipPath.sha256", "$hash  $zipName`n", $utf8NoBom)

Write-Host "[ok] portable zip -> $zipPath"
exit 0

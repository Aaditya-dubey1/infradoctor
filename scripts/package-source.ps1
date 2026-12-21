# Build a portable source ZIP (forward-slash entry names, as the ZIP format
# requires). Local-only evidence, binaries, reports and coverage are excluded.
# Once the source is in Git, prefer: git archive --format=zip -o dist/infradoctor-source.zip HEAD
param([string]$Out = 'dist/infradoctor-source.zip')
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$exclude = '^(\.git|\.review|bin|dist|reports)/|^(report\.(html|json)|infradoctor(\.exe)?)$|(^|/)coverage[^/]*\.out$|\.test(\.exe)?$'
$files = Get-ChildItem -Path $root -Recurse -File -Force |
    ForEach-Object { [pscustomobject]@{ Full = $_.FullName; Rel = $_.FullName.Substring($root.Length + 1).Replace('\', '/') } } |
    Where-Object { $_.Rel -notmatch $exclude } |
    Sort-Object Rel
$target = Join-Path $root $Out
New-Item -ItemType Directory -Force -Path (Split-Path $target) | Out-Null
if (Test-Path $target) { [System.IO.File]::Delete($target) }
$zip = [System.IO.Compression.ZipFile]::Open($target, [System.IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($f in $files) {
        [void][System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $f.Full, $f.Rel, [System.IO.Compression.CompressionLevel]::Optimal)
    }
} finally { $zip.Dispose() }
$hash = (Get-FileHash -Algorithm SHA256 $target).Hash.ToLowerInvariant()
Write-Output "Wrote $Out with $($files.Count) files. SHA-256: $hash"

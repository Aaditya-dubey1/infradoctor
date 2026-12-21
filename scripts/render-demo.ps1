# Regenerate only the public synthetic examples using the real Go renderer.
$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
    New-Item -ItemType Directory -Force -Path bin | Out-Null
    & go build -trimpath -o bin/infradoctor.exe ./cmd/infradoctor
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
    foreach ($format in @('html', 'json')) {
        $startInfo = New-Object System.Diagnostics.ProcessStartInfo
        $startInfo.FileName = Join-Path (Get-Location).Path 'bin/infradoctor.exe'
        $startInfo.Arguments = "--demo --format $format"
        $startInfo.UseShellExecute = $false
        $startInfo.CreateNoWindow = $true
        $startInfo.RedirectStandardOutput = $true
        $startInfo.StandardOutputEncoding = New-Object System.Text.UTF8Encoding($false)
        $process = [System.Diagnostics.Process]::Start($startInfo)
        $content = $process.StandardOutput.ReadToEnd()
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) { throw "Demo render failed: $format" }
        $process.Dispose()
        [System.IO.File]::WriteAllText((Join-Path (Get-Location).Path "examples/demo-report.$format"), $content, (New-Object System.Text.UTF8Encoding($false)))
    }
    Write-Output 'Regenerated synthetic HTML/JSON examples using Go. No live checks executed.'
} finally { Pop-Location }

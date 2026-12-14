param([Parameter(Mandatory = $true)][string]$Executable)

$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath $Executable).Path
$directory = Join-Path ([IO.Path]::GetTempPath()) ("nn-atomic-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $directory | Out-Null
try {
    Push-Location -LiteralPath $directory
    try {
        & $exe
        if ($LASTEXITCODE -ne 0) { throw "Atomic file integration executable exited $LASTEXITCODE" }

        $unicodeName = 'caf' + [char]0x00e9 + '.bin'
        $files = @(Get-ChildItem -Force)
        $names = $files.Name
        if ($files.Count -ne 2 -or $names -cnotcontains 'value.bin' -or $names -cnotcontains $unicodeName) {
            throw "Unexpected entries after atomic writes: $($names -join ', ')"
        }
        $bytes = [IO.File]::ReadAllBytes((Join-Path $directory $unicodeName))
        if (($bytes -join ',') -ne '1,0,255') { throw "Incorrect bytes in Unicode-path file" }
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}

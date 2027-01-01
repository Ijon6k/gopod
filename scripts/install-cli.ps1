$ErrorActionPreference = "Stop"

$Repo = if ($env:GOPOD_REPO) { $env:GOPOD_REPO } else { "Ijon6k/gopod" }
$Version = if ($env:GOPOD_VERSION) { $env:GOPOD_VERSION } else { "latest" }
$InstallDir = if ($env:GOPOD_INSTALL_DIR) { $env:GOPOD_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }

if (-not (Test-Path $InstallDir)) {
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
}

$Asset = "gopod-windows-amd64.exe"
if ($Version -eq "latest") {
    $Url = "https://github.com/$Repo/releases/latest/download/$Asset"
} else {
    $Url = "https://github.com/$Repo/releases/download/$Version/$Asset"
}

$Dest = Join-Path $InstallDir "gopod.exe"
$SumUrl = $Url -replace [regex]::Escape($Asset), "SHA256SUMS.txt"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("gopod-" + [guid]::NewGuid().ToString("N") + ".exe")
Write-Host "Downloading $Url..."
try {
    Invoke-WebRequest -Uri $Url -OutFile $Tmp -UseBasicParsing

    Write-Host "Verifying SHA-256 checksum..."
    $Sums = $null
    try {
        $Sums = (Invoke-WebRequest -Uri $SumUrl -UseBasicParsing).Content
    } catch {
        Write-Warning "SHA256SUMS.txt is not available for this release; skipping checksum verification."
    }
    if ($Sums) {
        $Expected = $null
        foreach ($Line in ($Sums -split "`n")) {
            $Parts = ($Line.Trim() -split "\s+")
            if ($Parts.Count -ge 2 -and $Parts[1].TrimStart("*") -eq $Asset) {
                $Expected = $Parts[0].ToLowerInvariant()
                break
            }
        }
        if (-not $Expected) {
            throw "SHA256SUMS.txt does not contain an entry for $Asset"
        }
        $Actual = (Get-FileHash -Path $Tmp -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($Actual -ne $Expected) {
            throw "Checksum mismatch for $Asset (expected $Expected, got $Actual)"
        }
    }
    Move-Item -Path $Tmp -Destination $Dest -Force
} catch {
    Remove-Item -Path $Tmp -Force -ErrorAction SilentlyContinue
    throw
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($UserPath -notlike "*$InstallDir*") {
    [Environment]::SetEnvironmentVariable("Path", "$UserPath;$InstallDir", "User")
    Write-Host "Added $InstallDir to your user PATH. Restart your terminal to use 'gopod'."
}

Write-Host "Installed gopod CLI to $Dest"

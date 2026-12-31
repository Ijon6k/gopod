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
Write-Host "Downloading $Url..."
Invoke-WebRequest -Uri $Url -OutFile $Dest -UseBasicParsing

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($UserPath -notlike "*$InstallDir*") {
    [Environment]::SetEnvironmentVariable("Path", "$UserPath;$InstallDir", "User")
    Write-Host "Added $InstallDir to your user PATH. Restart your terminal to use 'gopod'."
}

Write-Host "Installed gopod CLI to $Dest"

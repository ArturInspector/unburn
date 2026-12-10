$ErrorActionPreference = "Stop"
$Repo = "ArturInspector/unburn"
$InstallDir = Join-Path $env:LOCALAPPDATA "Unburn"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

$ZipUrl = "https://github.com/$Repo/releases/latest/download/Unburn-Windows-x64.zip"
$ZipPath = Join-Path $env:TEMP "Unburn-Windows-x64.zip"

Write-Host "Installing UNBURN for Windows..." -ForegroundColor DarkYellow
try {
    Invoke-WebRequest -Uri $ZipUrl -OutFile $ZipPath -UseBasicParsing
    Expand-Archive -Path $ZipPath -DestinationPath $InstallDir -Force
    Remove-Item $ZipPath -Force
} catch {
    Write-Host "No prebuilt zip found — building from source..."
    $Tmp = Join-Path $env:TEMP "unburn-src"
    if (Test-Path $Tmp) { Remove-Item -Recurse -Force $Tmp }
    git clone --depth 1 "https://github.com/$Repo.git" $Tmp
    Push-Location $Tmp
    go build -ldflags="-s -w" -o (Join-Path $InstallDir "unburn.exe") ./cmd/unburn
    if (Get-Command dotnet -ErrorAction SilentlyContinue) {
        dotnet publish desktop/windows/UnburnTray.csproj -c Release -r win-x64 --no-self-contained -o $InstallDir
    }
    Pop-Location
}

& (Join-Path $InstallDir "unburn.exe") install
& (Join-Path $InstallDir "unburn.exe") audit
Write-Host "Dashboard: http://127.0.0.1:4242"

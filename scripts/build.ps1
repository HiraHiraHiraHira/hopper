param(
    [switch]$SkipDesktop,
    [switch]$SkipTests,
    [switch]$AddToUserPath
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot

try {
    if (-not $SkipTests) {
        Write-Host "[1/4] Running Go unit tests..." -ForegroundColor Cyan
        go test ./...
        if ($LASTEXITCODE -ne 0) { throw "go test failed" }
    }

    Write-Host "[2/4] Building hopper.exe (CLI + MCP stdio)..." -ForegroundColor Cyan
    go build -o (Join-Path $RepoRoot "hopper.exe") ./cmd/hopper
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }

    if (-not $SkipDesktop) {
        Write-Host "[3/4] Typechecking & building Hopper.exe desktop app..." -ForegroundColor Cyan
        bunx tsc --noEmit
        if ($LASTEXITCODE -ne 0) { throw "tsc failed" }
        mygo build -skip-installer
        if ($LASTEXITCODE -ne 0) { throw "mygo build failed" }
    }

    if ($AddToUserPath) {
        Write-Host "[4/4] Ensuring $RepoRoot is in User PATH..." -ForegroundColor Cyan
        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        $entries = @()
        if ($userPath) { $entries = $userPath -split ";" | Where-Object { $_ -ne "" } }
        if ($entries -notcontains $RepoRoot) {
            $newPath = ($entries + $RepoRoot) -join ";"
            [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
            Write-Host "Added $RepoRoot to User PATH." -ForegroundColor Green
        } else {
            Write-Host "$RepoRoot is already in User PATH." -ForegroundColor DarkGray
        }
    }

    Write-Host "Build completed cleanly." -ForegroundColor Green
} finally {
    Pop-Location
}

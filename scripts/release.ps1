param(
    [Parameter(Mandatory = $true)]
    [string]$Version,
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
$ver = $Version.TrimStart("v")
$tag = "v$ver"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot

try {
    $dirty = git status --porcelain
    if ($dirty) {
        throw "Working tree is not clean. Commit or stash changes before running release.ps1."
    }

    Write-Host "[1/5] Bumping version to $ver..." -ForegroundColor Cyan
    (Get-Content "mygo.config.ts" -Raw) -replace 'version:\s*"[^"]+"', "version: `"$ver`"" | Set-Content "mygo.config.ts" -NoNewline
    (Get-Content "package.json" -Raw) -replace '"version":\s*"[^"]+"', "`"version`": `"$ver`"" | Set-Content "package.json" -NoNewline
    (Get-Content "cmd\hopper\main.go" -Raw) -replace 'version\s*=\s*"[^"]+"', "version = `"$ver`"" | Set-Content "cmd\hopper\main.go" -NoNewline
    (Get-Content "internal\mcp\server.go" -Raw) -replace 'ServerVersion\s*=\s*"[^"]+"', "ServerVersion = `"$ver`"" | Set-Content "internal\mcp\server.go" -NoNewline
    (Get-Content "internal\config\config.go" -Raw) -replace 'Version:\s*"[^"]+"', "Version:         `"$ver`"" | Set-Content "internal\config\config.go" -NoNewline
    (Get-Content "src\App.tsx" -Raw) -replace 'brand-version num">v[^<]+<', "brand-version num`">v$ver<" | Set-Content "src\App.tsx" -NoNewline

    Write-Host "[2/5] Running local build & full test suite..." -ForegroundColor Cyan
    & (Join-Path $PSScriptRoot "build.ps1")
    if ($LASTEXITCODE -ne 0) { throw "Local build failed" }

    if ($DryRun) {
        Write-Host "[DryRun] Skipping git commit, tag, and push." -ForegroundColor Yellow
        return
    }

    Write-Host "[3/5] Creating release commit & tag $tag..." -ForegroundColor Cyan
    git add mygo.config.ts package.json cmd/hopper/main.go internal/mcp/server.go internal/config/config.go src/App.tsx
    git commit -m "chore(release): $tag"
    git tag -a $tag -m "Release $tag"

    Write-Host "[4/5] Pushing main and $tag to origin (using SSH 443 fallback if needed)..." -ForegroundColor Cyan
    git push origin main
    if ($LASTEXITCODE -ne 0) {
        git -c core.sshCommand="ssh -o HostName=ssh.github.com -p 443" push origin main
        if ($LASTEXITCODE -ne 0) { throw "git push main failed" }
    }
    git push origin $tag
    if ($LASTEXITCODE -ne 0) {
        git -c core.sshCommand="ssh -o HostName=ssh.github.com -p 443" push origin $tag
        if ($LASTEXITCODE -ne 0) { throw "git push tag failed" }
    }

    Write-Host "[5/5] Triggered GitHub Actions Release workflow for $tag!" -ForegroundColor Green
} finally {
    Pop-Location
}

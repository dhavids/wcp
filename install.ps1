# Installs wcp (and the wcpc/wcpp/wcpv aliases) from a GitHub release —
# Windows. Usage: irm <raw-url>/install.ps1 | iex
param(
    [string]$Version = "latest",
    [switch]$Beta,
    [string]$InstallDir = "$env:LOCALAPPDATA\wcp\bin"
)

$ErrorActionPreference = "Stop"
$Repo = "dhavids/wcp"
$Aliases = @("wcpc", "wcpp", "wcpv")

# Some Windows 10 builds default to TLS 1.0, which GitHub rejects silently.
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Write-Info($msg) {
    Write-Host "[info] $msg"
}

function Resolve-Tag {
    if ($Beta) {
        # The newest published release, betas included: GitHub's list
        # is not in date or version order
        $list = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases?per_page=100"
        $newest = @($list) | Where-Object { $_.published_at } |
            Sort-Object { [datetime]$_.published_at } -Descending | Select-Object -First 1
        if (-not $newest) {
            throw "no published release found for $Repo"
        }
        return $newest.tag_name
    }
    if ($Version -ne "latest") {
        return $Version
    }
    # /releases/latest redirects to /releases/tag/<tag>, no API call needed
    $req = [System.Net.WebRequest]::Create("https://github.com/$Repo/releases/latest")
    $req.Method = "HEAD"
    $req.AllowAutoRedirect = $false
    $resp = $req.GetResponse()
    $location = $resp.Headers["Location"]
    $resp.Close()
    if ($location -notmatch "/releases/tag/(.+)$") {
        throw "no published release found for $Repo"
    }
    return $Matches[1]
}

function Get-Release($tag, $workDir) {
    $asset = "wcp_windows_amd64.exe"
    $base = "https://github.com/$Repo/releases/download/$tag"
    Write-Info "downloading $asset @ $tag"
    Invoke-WebRequest -Uri "$base/$asset" -OutFile "$workDir\$asset"
    Invoke-WebRequest -Uri "$base/checksums.txt" -OutFile "$workDir\checksums.txt"
    return $asset
}

function Test-Checksum($workDir, $asset) {
    $line = Select-String -Path "$workDir\checksums.txt" -Pattern " $asset$"
    if (-not $line) {
        throw "no checksum entry for $asset in checksums.txt"
    }
    $expected = ($line.Line -split " ")[0]
    $actual = (Get-FileHash -Path "$workDir\$asset" -Algorithm SHA256).Hash.ToLower()
    if ($expected -ne $actual) {
        throw "checksum mismatch for $asset (got $actual, want $expected)"
    }
}

function Install-Binary($workDir, $asset) {
    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    Copy-Item -Path "$workDir\$asset" -Destination "$InstallDir\wcp.exe" -Force
    foreach ($name in $Aliases) {
        Copy-Item -Path "$InstallDir\wcp.exe" -Destination "$InstallDir\$name.exe" -Force
    }
    Write-Info "installed wcp.exe + $($Aliases -join ', ') to $InstallDir"
}

# Install-Windowed fetches wcpw.exe, the windowed build the hotkey daemon
# runs from so Windows opens no terminal for it. Releases before v0.1.3
# don't have one, and wcp works without it.
function Install-Windowed($tag, $workDir) {
    $asset = "wcpw_windows_amd64.exe"
    try {
        Invoke-WebRequest -Uri "https://github.com/$Repo/releases/download/$tag/$asset" `
            -OutFile "$workDir\$asset"
        Test-Checksum $workDir $asset
        Copy-Item -Path "$workDir\$asset" -Destination "$InstallDir\wcpw.exe" -Force
    } catch {
        Write-Info "skipped wcpw.exe ($($_.Exception.Message)) - the hotkey daemon runs from wcp.exe"
    }
}

function Add-ToUserPath {
    # $env:Path is machine+user combined — read/write the User value
    # directly so this doesn't silently drop the machine-level PATH.
    $userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    $saved = $userPath -split ";" -contains $InstallDir
    if (-not $saved) {
        $newPath = if ($userPath) { "$userPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("PATH", $newPath, "User")
    }
    # This window too, since irm | iex runs in it: wcp works straight away
    if (-not ($env:Path -split ";" -contains $InstallDir)) {
        $env:Path = "$env:Path;$InstallDir"
    }
    if (-not $saved) {
        Write-Info "added $InstallDir to your User PATH"
    }
}

$tempPath = Join-Path $env:TEMP ([guid]::NewGuid())
$workDir = New-Item -ItemType Directory -Force -Path $tempPath
try {
    $tag = Resolve-Tag
    $asset = Get-Release $tag $workDir
    Test-Checksum $workDir $asset
    Install-Binary $workDir $asset
    Install-Windowed $tag $workDir
    Add-ToUserPath
} finally {
    Remove-Item -Recurse -Force $workDir -ErrorAction SilentlyContinue
}

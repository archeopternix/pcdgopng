$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$previous = @{}
foreach ($name in @('GOOS', 'GOARCH', 'CGO_ENABLED')) {
    $previous[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}

function Invoke-Go {
    & go @args
    if ($LASTEXITCODE -ne 0) {
        throw "go $($args -join ' ') failed (exit $LASTEXITCODE)"
    }
}

$scratch = $null
Push-Location -LiteralPath $root
try {
    $target = @(Invoke-Go env GOHOSTOS GOHOSTARCH)
    $env:GOOS = $target[0]
    $env:GOARCH = $target[1]
    $env:CGO_ENABLED = '0'
    $suffix = if ($env:GOOS -eq 'windows') { '.exe' } else { '' }
    $dist = Join-Path $root 'dist'
    [void][IO.Directory]::CreateDirectory($dist)
    $cli = Join-Path $dist "pcdgopng$suffix"
    $gui = Join-Path $dist "pcdgui$suffix"

    Invoke-Go build -o $cli ./cmd/cli
    if ($env:GOOS -eq 'windows') {
        # GoGPU sets its native close flag before asking GoYUI whether closing is safe.
        # Use the pinned GoYUI patch until a compatible backend includes the fix.
        $goyui = Invoke-Go mod download -json github.com/archeopternix/goyui | Out-String | ConvertFrom-Json
        $backend = Invoke-Go list -m -json github.com/gogpu/gogpu | Out-String | ConvertFrom-Json
        if ($backend.Replace) { throw 'The Windows GUI build requires an unreplaced GoGPU module.' }
        $gogpu = Invoke-Go mod download -json "github.com/gogpu/gogpu@$($backend.Version)" | Out-String | ConvertFrom-Json
        $patch = Join-Path $goyui.Dir "patches/gogpu-$($backend.Version)-windows-close-veto.patch"
        if (-not (Test-Path -LiteralPath $patch -PathType Leaf)) {
            throw "The pinned GoYUI does not provide a close-veto patch for GoGPU $($backend.Version)."
        }

        $tmpRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
        $scratch = Join-Path $tmpRoot "pcdgui-$([Guid]::NewGuid().ToString('N'))"
        [void][IO.Directory]::CreateDirectory($scratch)
        $moduleCopy = Join-Path $scratch 'gogpu'
        Copy-Item -LiteralPath $gogpu.Dir -Destination $moduleCopy -Recurse
        foreach ($file in @('app.go', 'internal/platform/platform_windows.go')) {
            (Get-Item -LiteralPath (Join-Path $moduleCopy $file)).IsReadOnly = $false
        }
        git -C $moduleCopy apply -- $patch
        if ($LASTEXITCODE -ne 0) { throw 'Could not apply the GoGPU Windows close-veto patch.' }

        $modfile = Join-Path $scratch 'go.mod'
        Copy-Item -LiteralPath (Join-Path $root 'go.mod') -Destination $modfile
        Copy-Item -LiteralPath (Join-Path $root 'go.sum') -Destination (Join-Path $scratch 'go.sum')
        Invoke-Go mod edit "-modfile=$modfile" "-replace=github.com/gogpu/gogpu=$moduleCopy"
        Invoke-Go build -trimpath "-modfile=$modfile" -o $gui ./cmd/pcdgui
    } else {
        Invoke-Go build -trimpath -o $gui ./cmd/pcdgui
    }

    Write-Output $cli, $gui
} finally {
    foreach ($name in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($name, $previous[$name], 'Process')
    }
    Pop-Location
    if ($scratch) {
        $resolved = (Resolve-Path -LiteralPath $scratch).ProviderPath
        if ([IO.Path]::GetDirectoryName($resolved) -eq $tmpRoot.TrimEnd([IO.Path]::DirectorySeparatorChar)) {
            Remove-Item -LiteralPath $resolved -Recurse -Force
        }
    }
}

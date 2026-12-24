function Get-AipBinPath { Join-Path $script:ModuleRoot 'bin' }

function New-AipShim {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory, Position = 0)][string]$Tool,
        [Parameter(Mandatory, Position = 1)][string]$Name,
        [string]$BinPath = (Get-AipBinPath),
        [switch]$NoPath
    )
    $adapter = Get-AipAdapter -Name $Tool
    $entry = Find-AipProfile -Tool $Tool -Name $Name

    # Sets the env directly instead of going through pwsh, so arguments reach the CLI unchanged.
    $lines = @('@echo off', 'setlocal')
    $envs = Get-AipProfileEnv -Adapter $adapter -HomePath $entry.home
    foreach ($key in $envs.Keys) { $lines += "set `"$key=$($envs[$key])`"" }
    $lines += "$($adapter.Executable) %*"

    New-Item -ItemType Directory -Path $BinPath -Force | Out-Null
    $shim = Join-Path $BinPath "$Tool-$Name.cmd"
    Set-Content -LiteralPath $shim -Value $lines -Encoding ascii
    Write-Host "Created $shim"

    if ($NoPath) { return }
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $parts = @($userPath -split ';' | Where-Object { $_ })
    if ($parts -notcontains $BinPath) {
        [Environment]::SetEnvironmentVariable('Path', (@($parts) + $BinPath) -join ';', 'User')
        Write-Host "Added $BinPath to the user PATH (new terminals pick it up)."
    }
    if (@($env:Path -split ';') -notcontains $BinPath) { $env:Path = "$env:Path;$BinPath" }
}

function Export-AipTerminalProfile {
    [CmdletBinding()]
    param(
        [string]$Path = (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows Terminal\Fragments\ai-profiles\ai-profiles.json'),
        [string]$Tool
    )
    $manifest = Join-Path $script:ModuleRoot 'AiProfiles.psd1'
    $pwsh = (Get-Process -Id $PID).Path

    $profiles = foreach ($p in Get-AipProfile -Tool $Tool) {
        $command = "Import-Module '$($manifest.Replace("'", "''"))'; aip run $($p.Tool) $($p.Name)"
        [ordered]@{
            name              = "$($p.Tool) ($($p.Name))"
            commandline       = "`"$pwsh`" -NoLogo -NoExit -Command `"$command`""
            startingDirectory = '%USERPROFILE%'
            tabTitle          = "$($p.Tool):$($p.Name)"
            suppressApplicationTitle = $true
        }
    }

    New-Item -ItemType Directory -Path (Split-Path $Path) -Force | Out-Null
    [ordered]@{ profiles = @($profiles) } | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $Path -Encoding utf8NoBOM
    Write-Host "Wrote $(@($profiles).Count) Windows Terminal profile(s) to $Path (restart Windows Terminal to load)."
}

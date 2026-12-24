function Get-AipTool {
    [CmdletBinding()]
    param()
    foreach ($adapter in Get-AipAdapter) {
        $exe = Resolve-AipExecutable $adapter
        $adapter | Select-Object Name, Executable, HomeEnvVar, DefaultHome, Source,
            @{ n = 'Installed'; e = { [bool]$exe } }, @{ n = 'ExecutablePath'; e = { $exe.Source } }
    }
}

function Get-AipProfile {
    [CmdletBinding()]
    param([Parameter(Position = 0)][string]$Tool)

    $adapters = if ($Tool) { @(Get-AipAdapter -Name $Tool) } else { @(Get-AipAdapter) }
    $stored = Read-AipStore

    foreach ($adapter in $adapters) {
        $entries = @([pscustomobject]@{ tool = $adapter.Name; name = 'default'; home = $adapter.DefaultHome; note = $null })
        $entries += @($stored | Where-Object { $_.tool -eq $adapter.Name } | Sort-Object name)
        foreach ($entry in $entries) {
            $exists = Test-Path -LiteralPath $entry.home
            $info = if ($exists) { Get-AipAccountInfo -Adapter $adapter -HomePath $entry.home } else { $null }
            [pscustomobject]@{
                Tool     = $adapter.Name
                Name     = $entry.name
                LoggedIn = if ($info) { $info.LoggedIn } else { $false }
                Account  = if ($info) { $info.Account } else { $null }
                Plan     = if ($info) { $info.Plan } else { $null }
                Mode     = if ($info) { $info.Mode } else { $null }
                Home     = $entry.home
                Exists   = $exists
                Note     = if ($entry.PSObject.Properties['note']) { $entry.note } else { $null }
            }
        }
    }
}

function Add-AipProfile {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory, Position = 0)][string]$Tool,
        [Parameter(Mandatory, Position = 1)][string]$Name,
        [switch]$DeviceAuth,
        [switch]$NoLogin,
        [string]$Note
    )
    Assert-AipProfileName $Name
    if ($Name -eq 'default') { throw "'default' is reserved for the tool's normal home." }
    $adapter = Get-AipAdapter -Name $Tool

    $stored = @(Read-AipStore)
    if ($stored | Where-Object { $_.tool -eq $Tool -and $_.name -eq $Name }) {
        throw "Profile '$Tool/$Name' already exists."
    }

    $homePath = Join-Path (Join-Path (Get-AipProfileHomeRoot) $Tool) $Name
    New-Item -ItemType Directory -Path $homePath -Force | Out-Null

    Invoke-AipInitConfig -Adapter $adapter -HomePath $homePath
    foreach ($asset in $adapter.SharedAssets) {
        $result = New-AipLink -Path (Join-Path $homePath $asset) -Target (Join-Path $adapter.DefaultHome $asset)
        Write-Verbose "shared asset ${asset}: $result"
    }

    $stored += [pscustomobject]@{
        tool    = $Tool
        name    = $Name
        home    = $homePath
        created = (Get-Date).ToString('o')
        note    = $Note
    }
    Write-AipStore -Profiles $stored
    Write-Host "Created profile $Tool/$Name at $homePath"

    if ($NoLogin) { return }
    $loginArgs = @(if ($DeviceAuth -and $adapter.DeviceAuthArgs.Count) { $adapter.DeviceAuthArgs } else { $adapter.LoginArgs })
    if (-not $loginArgs.Count) {
        Write-Host "Log in from inside the tool: aip run $Tool $Name"
        return
    }
    Invoke-AipProfile -Tool $Tool -Name $Name -ArgumentList $loginArgs
}

function Invoke-AipProfile {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory, Position = 0)][string]$Tool,
        [Parameter(Mandatory, Position = 1)][string]$Name,
        [Parameter(Position = 2)][string[]]$ArgumentList = @()
    )
    $adapter = Get-AipAdapter -Name $Tool
    $entry = Find-AipProfile -Tool $Tool -Name $Name
    if (-not (Test-Path -LiteralPath $entry.home)) { throw "Profile home '$($entry.home)' does not exist." }
    $exe = Resolve-AipExecutable $adapter
    if (-not $exe) { throw "'$($adapter.Executable)' was not found on PATH." }

    Invoke-AipWithEnv -Environment (Get-AipProfileEnv -Adapter $adapter -HomePath $entry.home) -FilePath $exe.Source -ArgumentList $ArgumentList
}

function Remove-AipProfile {
    [CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'High')]
    param(
        [Parameter(Mandatory, Position = 0)][string]$Tool,
        [Parameter(Mandatory, Position = 1)][string]$Name,
        [switch]$Purge,
        [switch]$Force
    )
    if ($Name -eq 'default') { throw "The default profile cannot be removed; aip never modifies the tool's normal home." }
    $entry = Find-AipProfile -Tool $Tool -Name $Name
    $homePath = $entry.home

    if ($Purge) {
        if (-not (Test-AipPathUnder -Path $homePath -Parent (Get-AipProfileHomeRoot))) {
            throw "Refusing to delete '$homePath': it is outside $(Get-AipProfileHomeRoot)."
        }
        if (-not ($Force -or $PSCmdlet.ShouldProcess($homePath, 'Delete profile folder (credentials, sessions, history)'))) { return }
    }

    Write-AipStore -Profiles @(Read-AipStore | Where-Object { -not ($_.tool -eq $Tool -and $_.name -eq $Name) })

    if ($Purge -and (Test-Path -LiteralPath $homePath)) {
        Remove-AipLinksIn -Path $homePath
        Remove-Item -LiteralPath $homePath -Recurse -Force
        Write-Host "Removed $Tool/$Name and deleted $homePath"
    }
    else {
        Write-Host "Unregistered $Tool/$Name (folder kept: $homePath)"
    }
}

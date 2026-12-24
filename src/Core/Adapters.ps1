$script:AdapterRequiredKeys = 'Name', 'Executable', 'HomeEnvVar', 'DefaultHome'

function Get-AipAdapterFiles {
    $dirs = @(
        (Join-Path $script:ModuleRoot 'adapters')
        (Join-Path (Get-AipRoot) 'adapters')
    )
    $byName = [ordered]@{}
    foreach ($dir in $dirs) {
        if (-not (Test-Path -LiteralPath $dir)) { continue }
        Get-ChildItem -LiteralPath $dir -Filter '*.psd1' | Where-Object { -not $_.Name.StartsWith('_') } | ForEach-Object {
            $byName[$_.BaseName] = $_.FullName
        }
    }
    $byName
}

function ConvertTo-AipAdapter {
    param([Parameter(Mandatory)][hashtable]$Data, [Parameter(Mandatory)][string]$Source)

    foreach ($key in $script:AdapterRequiredKeys) {
        if (-not $Data.ContainsKey($key) -or [string]::IsNullOrWhiteSpace([string]$Data[$key])) {
            throw "Adapter '$Source' is missing required key '$key'."
        }
    }
    $get = { param($k, $default) if ($Data.ContainsKey($k) -and $null -ne $Data[$k]) { $Data[$k] } else { $default } }

    [pscustomobject]@{
        Name           = [string]$Data.Name
        Executable     = [string]$Data.Executable
        HomeEnvVar     = [string]$Data.HomeEnvVar
        DefaultHome    = Resolve-AipPath $Data.DefaultHome
        ExtraEnv       = [hashtable](& $get 'ExtraEnv' @{})
        LoginArgs      = @(& $get 'LoginArgs' @())
        DeviceAuthArgs = @(& $get 'DeviceAuthArgs' @())
        InitConfig     = @(& $get 'InitConfig' @())
        SharedAssets   = @(& $get 'SharedAssets' @())
        NeverShare     = @(& $get 'NeverShare' @())
        AccountInfo    = [hashtable](& $get 'AccountInfo' @{ Kind = 'none' })
        Source         = $Source
    }
}

function Get-AipAdapter {
    param([string]$Name)
    $files = Get-AipAdapterFiles
    if ($Name) {
        if (-not $files.Contains($Name)) {
            throw "Unknown tool '$Name'. Available: $(@($files.Keys) -join ', ')"
        }
        return ConvertTo-AipAdapter -Data (Import-PowerShellDataFile -LiteralPath $files[$Name]) -Source $files[$Name]
    }
    foreach ($key in $files.Keys) {
        ConvertTo-AipAdapter -Data (Import-PowerShellDataFile -LiteralPath $files[$key]) -Source $files[$key]
    }
}

function Resolve-AipExecutable {
    param([Parameter(Mandatory)]$Adapter)
    Get-Command -Name $Adapter.Executable -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
}

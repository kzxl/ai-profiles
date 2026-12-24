function Get-AipProfileEnv {
    param([Parameter(Mandatory)]$Adapter, [Parameter(Mandatory)][string]$HomePath)
    $envs = [ordered]@{ $Adapter.HomeEnvVar = $HomePath }
    foreach ($key in $Adapter.ExtraEnv.Keys) { $envs[$key] = [string]$Adapter.ExtraEnv[$key] }
    $envs
}

function Invoke-AipWithEnv {
    param(
        [Parameter(Mandatory)][System.Collections.IDictionary]$Environment,
        [Parameter(Mandatory)][string]$FilePath,
        [string[]]$ArgumentList = @()
    )
    $saved = @{}
    foreach ($key in $Environment.Keys) {
        $saved[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $Environment[$key], 'Process')
    }
    try {
        & $FilePath @ArgumentList
    }
    finally {
        foreach ($key in $saved.Keys) {
            [Environment]::SetEnvironmentVariable($key, $saved[$key], 'Process')
        }
    }
}

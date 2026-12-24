function Get-AipStorePath { Join-Path (Get-AipRoot) 'profiles.json' }

function Get-AipProfileHomeRoot { Join-Path (Get-AipRoot) 'profiles' }

function Read-AipStore {
    $path = Get-AipStorePath
    if (-not (Test-Path -LiteralPath $path)) { return @() }
    $data = Get-Content -LiteralPath $path -Raw | ConvertFrom-Json
    @($data.profiles)
}

function Write-AipStore {
    param([AllowEmptyCollection()][object[]]$Profiles)
    $path = Get-AipStorePath
    New-Item -ItemType Directory -Path (Split-Path $path) -Force | Out-Null
    $json = [ordered]@{ version = 1; profiles = @($Profiles | Sort-Object tool, name) } | ConvertTo-Json -Depth 5
    $tmp = "$path.tmp"
    Set-Content -LiteralPath $tmp -Value $json -Encoding utf8NoBOM
    Move-Item -LiteralPath $tmp -Destination $path -Force
}

function Find-AipProfile {
    param([Parameter(Mandatory)][string]$Tool, [Parameter(Mandatory)][string]$Name)
    $adapter = Get-AipAdapter -Name $Tool
    if ($Name -eq 'default') {
        return [pscustomobject]@{ tool = $Tool; name = 'default'; home = $adapter.DefaultHome; isDefault = $true; created = $null }
    }
    $entry = Read-AipStore | Where-Object { $_.tool -eq $Tool -and $_.name -eq $Name } | Select-Object -First 1
    if (-not $entry) { throw "Profile '$Tool/$Name' not found. Run 'aip list' to see profiles." }
    $entry | Add-Member -NotePropertyName isDefault -NotePropertyValue $false -PassThru -Force
}

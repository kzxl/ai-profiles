# InitConfig entries: @{ File; Format = 'toml'|'json'; Set = @{...}; CopyFromDefault = @(...) }
# TOML support is limited to top-level `key = value` lines (before the first [table]).

function ConvertTo-AipTomlValue {
    param($Value)
    if ($Value -is [bool]) { return $Value.ToString().ToLowerInvariant() }
    if ($Value -is [int] -or $Value -is [long] -or $Value -is [double]) { return [string]$Value }
    '"' + ([string]$Value).Replace('\', '\\').Replace('"', '\"') + '"'
}

function Get-AipTomlTopLevel {
    param([string[]]$Lines)
    $result = [ordered]@{}
    foreach ($line in $Lines) {
        if ($line -match '^\s*\[') { break }
        if ($line -match '^\s*([A-Za-z0-9_.-]+)\s*=') { $result[$Matches[1]] = $line.Trim() }
    }
    $result
}

function Set-AipTomlTopLevel {
    param([string[]]$Lines, [Parameter(Mandatory)][System.Collections.IDictionary]$RawLines)
    $out = [Collections.Generic.List[string]]::new()
    if ($Lines) { $out.AddRange([string[]]$Lines) }
    $firstTable = $out.FindIndex({ param($l) $l -match '^\s*\[' })
    if ($firstTable -lt 0) { $firstTable = $out.Count }

    foreach ($key in $RawLines.Keys) {
        $pattern = '^\s*' + [regex]::Escape($key) + '\s*='
        $index = -1
        for ($i = 0; $i -lt $firstTable; $i++) { if ($out[$i] -match $pattern) { $index = $i; break } }
        if ($index -ge 0) { $out[$index] = $RawLines[$key] }
        else { $out.Insert($firstTable, $RawLines[$key]); $firstTable++ }
    }
    , $out.ToArray()
}

function Invoke-AipInitConfig {
    param([Parameter(Mandatory)]$Adapter, [Parameter(Mandatory)][string]$HomePath)

    foreach ($entry in $Adapter.InitConfig) {
        $target = Join-Path $HomePath $entry.File
        $source = Join-Path $Adapter.DefaultHome $entry.File
        $set = if ($entry.Set) { $entry.Set } else { @{} }
        $copy = @($entry.CopyFromDefault | Where-Object { $_ })

        switch ($entry.Format) {
            'toml' {
                $raw = [ordered]@{}
                if ($copy -and (Test-Path -LiteralPath $source)) {
                    $defaults = Get-AipTomlTopLevel (Get-Content -LiteralPath $source)
                    foreach ($key in $copy) { if ($defaults.Contains($key)) { $raw[$key] = $defaults[$key] } }
                }
                foreach ($key in $set.Keys) { $raw[$key] = "$key = $(ConvertTo-AipTomlValue $set[$key])" }
                $existing = if (Test-Path -LiteralPath $target) { Get-Content -LiteralPath $target } else { @() }
                Set-Content -LiteralPath $target -Value (Set-AipTomlTopLevel -Lines $existing -RawLines $raw) -Encoding utf8NoBOM
            }
            'json' {
                $data = if (Test-Path -LiteralPath $target) { Get-Content -LiteralPath $target -Raw | ConvertFrom-Json -AsHashtable } else { [ordered]@{} }
                if ($copy -and (Test-Path -LiteralPath $source)) {
                    $defaults = Get-Content -LiteralPath $source -Raw | ConvertFrom-Json -AsHashtable
                    foreach ($key in $copy) { if ($defaults.ContainsKey($key)) { $data[$key] = $defaults[$key] } }
                }
                foreach ($key in $set.Keys) { $data[$key] = $set[$key] }
                Set-Content -LiteralPath $target -Value ($data | ConvertTo-Json -Depth 20) -Encoding utf8NoBOM
            }
            default { throw "Adapter '$($Adapter.Name)': unsupported InitConfig format '$($entry.Format)'." }
        }
    }
}

function Test-AipInitConfig {
    # Returns the list of required Set keys that are missing or have a different value.
    param([Parameter(Mandatory)]$Adapter, [Parameter(Mandatory)][string]$HomePath)
    foreach ($entry in $Adapter.InitConfig) {
        if (-not $entry.Set) { continue }
        $target = Join-Path $HomePath $entry.File
        foreach ($key in $entry.Set.Keys) {
            $ok = $false
            if (Test-Path -LiteralPath $target) {
                if ($entry.Format -eq 'toml') {
                    $top = Get-AipTomlTopLevel (Get-Content -LiteralPath $target)
                    $ok = $top.Contains($key) -and $top[$key] -match ('=\s*' + [regex]::Escape((ConvertTo-AipTomlValue $entry.Set[$key])) + '\s*(#.*)?$')
                }
                else {
                    $data = Get-Content -LiteralPath $target -Raw | ConvertFrom-Json -AsHashtable
                    $ok = $data.ContainsKey($key) -and "$($data[$key])" -eq "$($entry.Set[$key])"
                }
            }
            if (-not $ok) { "$($entry.File): $key" }
        }
    }
}

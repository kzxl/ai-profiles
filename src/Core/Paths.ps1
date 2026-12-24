function Get-AipRoot {
    if ($env:AIP_HOME) { return $env:AIP_HOME }
    Join-Path $HOME '.ai-profiles'
}

function Resolve-AipPath {
    param([Parameter(Mandatory)][string]$Path)
    $expanded = [Environment]::ExpandEnvironmentVariables($Path)
    if ($expanded -eq '~' -or $expanded.StartsWith('~/') -or $expanded.StartsWith('~\')) {
        $expanded = Join-Path $HOME $expanded.Substring([Math]::Min(2, $expanded.Length))
    }
    [IO.Path]::GetFullPath($expanded)
}

function Test-AipPathUnder {
    param([Parameter(Mandatory)][string]$Path, [Parameter(Mandatory)][string]$Parent)
    $p = [IO.Path]::GetFullPath($Path).TrimEnd('\', '/') + '\'
    $root = [IO.Path]::GetFullPath($Parent).TrimEnd('\', '/') + '\'
    $p.StartsWith($root, [StringComparison]::OrdinalIgnoreCase) -and $p -ne $root
}

function Assert-AipProfileName {
    param([Parameter(Mandatory)][string]$Name)
    if ($Name -notmatch '^[a-z0-9][a-z0-9_-]{0,31}$') {
        throw "Invalid profile name '$Name'. Use 1-32 lowercase letters, digits, '-' or '_'."
    }
}

function New-AipLink {
    param([Parameter(Mandatory)][string]$Path, [Parameter(Mandatory)][string]$Target)

    if (Test-Path -LiteralPath $Path) { return 'exists' }
    if (-not (Test-Path -LiteralPath $Target)) { return 'missing-target' }

    if ((Get-Item -LiteralPath $Target -Force).PSIsContainer) {
        New-Item -ItemType Junction -Path $Path -Target $Target | Out-Null
        return 'junction'
    }
    foreach ($type in 'SymbolicLink', 'HardLink') {
        try {
            New-Item -ItemType $type -Path $Path -Target $Target -ErrorAction Stop | Out-Null
            return $type.ToLowerInvariant()
        }
        catch { }
    }
    Copy-Item -LiteralPath $Target -Destination $Path
    'copy'
}

function Remove-AipLinksIn {
    # Links must be removed one by one before deleting a profile folder so a
    # recursive delete never walks into the shared target.
    param([Parameter(Mandatory)][string]$Path)
    Get-ChildItem -LiteralPath $Path -Force -Recurse -Attributes ReparsePoint -ErrorAction SilentlyContinue |
        Sort-Object { $_.FullName.Length } -Descending |
        ForEach-Object {
            if ($_.PSIsContainer) { [IO.Directory]::Delete($_.FullName, $false) }
            else { [IO.File]::Delete($_.FullName) }
        }
}

function Get-AipLinkState {
    param([Parameter(Mandatory)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        $item = Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue
        if ($item -and $item.LinkType) { return 'broken' }
        return 'absent'
    }
    $item = Get-Item -LiteralPath $Path -Force
    if ($item.LinkType) { return $item.LinkType.ToLowerInvariant() }
    'plain'
}

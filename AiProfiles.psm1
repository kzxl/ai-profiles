Set-StrictMode -Version Latest

$script:ModuleRoot = $PSScriptRoot

foreach ($folder in 'src/Core', 'src/Commands') {
    Get-ChildItem -Path (Join-Path $PSScriptRoot $folder) -Filter '*.ps1' | ForEach-Object { . $_.FullName }
}

function aip {
    $command = if ($args.Count -gt 0) { [string]$args[0] } else { 'help' }
    $rest = @($args | Select-Object -Skip 1)

    switch ($command) {
        'tools'  { Get-AipTool @rest | Format-Table Name, Executable, HomeEnvVar, DefaultHome, Installed -AutoSize }
        'list'   { Get-AipProfile @rest | Format-Table Tool, Name, LoggedIn, Account, Plan, Mode, Home -AutoSize }
        'add'    { Add-AipProfile @rest }
        'run'    {
            if ($rest.Count -lt 2) { throw 'Usage: aip run <tool> <profile> [args...]' }
            Invoke-AipProfile -Tool $rest[0] -Name $rest[1] -ArgumentList @($rest | Select-Object -Skip 2)
        }
        'remove' { Remove-AipProfile @rest }
        'doctor' { Test-AipSetup @rest | Format-Table Status, Check, Detail -AutoSize -Wrap }
        'shim'   { New-AipShim @rest }
        'wt'     { Export-AipTerminalProfile @rest }
        { $_ -in 'help', '-h', '--help' } { Show-AipHelp }
        default  { Show-AipHelp; throw "Unknown command '$command'." }
    }
}

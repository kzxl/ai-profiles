@{
    RootModule        = 'AiProfiles.psm1'
    ModuleVersion     = '0.1.0'
    GUID              = '5d0f4f0e-6a1b-4f43-9b8e-2a7c1e0b9a31'
    Author            = 'Phong Vo'
    Description       = 'Keep several legitimate AI CLI accounts (Codex, ...) logged in side by side, one isolated home per profile.'
    PowerShellVersion = '7.2'
    FunctionsToExport = @(
        'aip'
        'Get-AipTool'
        'Get-AipProfile'
        'Add-AipProfile'
        'Invoke-AipProfile'
        'Remove-AipProfile'
        'Test-AipSetup'
        'New-AipShim'
        'Export-AipTerminalProfile'
    )
    CmdletsToExport   = @()
    VariablesToExport = @()
    AliasesToExport   = @()
}

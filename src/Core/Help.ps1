function Show-AipHelp {
    @'
aip - keep several of your own AI CLI accounts apart, one isolated home per profile

  aip tools                                  supported CLIs
  aip list [-Tool <tool>]                    profiles with login state and account
  aip add <tool> <name> [-DeviceAuth] [-NoLogin] [-Note <text>]
  aip run <tool> <name> [args...]            run the CLI as that profile ('default' = its normal home)
  aip remove <tool> <name> [-Purge [-Force]] unregister; -Purge also deletes the profile folder
  aip shim <tool> <name> [-NoPath]           create bin\<tool>-<name>.cmd
  aip wt                                     Windows Terminal tab per profile
  aip doctor                                 check install, isolation and config

No automatic account switching on usage limits, by design. See README.md.
'@ | Write-Host
}

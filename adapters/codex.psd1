@{
    Name           = 'codex'
    Executable     = 'codex'
    HomeEnvVar     = 'CODEX_HOME'
    DefaultHome    = '~/.codex'
    ExtraEnv       = @{}

    LoginArgs      = @('login')
    DeviceAuthArgs = @('login', '--device-auth')

    # The OS keyring entry is not scoped by CODEX_HOME, so profiles must store credentials in files.
    InitConfig     = @(
        @{
            File            = 'config.toml'
            Format          = 'toml'
            Set             = @{ cli_auth_credentials_store = 'file' }
            CopyFromDefault = @('model', 'model_reasoning_effort')
        }
    )

    SharedAssets   = @('AGENTS.md', 'skills')
    NeverShare     = @('auth.json', 'config.toml', 'sessions', 'history.jsonl', 'session_index.jsonl', '*.sqlite')

    AccountInfo    = @{ Kind = 'codex-auth-json'; File = 'auth.json' }
}

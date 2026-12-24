BeforeAll {
    $script:Root = Join-Path ([IO.Path]::GetTempPath()) "aip-tests-$([guid]::NewGuid().ToString('n'))"
    $script:DefaultHome = Join-Path $Root 'default-home'
    $script:FakeBin = Join-Path $Root 'fakebin'
    $env:AIP_HOME = Join-Path $Root 'data'

    New-Item -ItemType Directory -Path $DefaultHome, $FakeBin, (Join-Path $DefaultHome 'skills'), (Join-Path $env:AIP_HOME 'adapters') -Force | Out-Null
    Set-Content (Join-Path $DefaultHome 'AGENTS.md') 'shared instructions'
    Set-Content (Join-Path $DefaultHome 'skills\s.md') 'skill'
    Set-Content (Join-Path $DefaultHome 'config.toml') @('model = "m1"', 'other = 1', '', '[table]', 'model = "nested"')
    Set-Content (Join-Path $FakeBin 'fakecli.cmd') '@echo HOME=%FAKE_HOME% EXTRA=%FAKE_EXTRA% ARGS=%*'
    $env:Path = "$FakeBin;$env:Path"

    @"
@{
    Name           = 'fake'
    Executable     = 'fakecli'
    HomeEnvVar     = 'FAKE_HOME'
    DefaultHome    = '$DefaultHome'
    ExtraEnv       = @{ FAKE_EXTRA = 'x1' }
    LoginArgs      = @('login')
    InitConfig     = @(@{ File = 'config.toml'; Format = 'toml'; Set = @{ store = 'file' }; CopyFromDefault = @('model') })
    SharedAssets   = @('AGENTS.md', 'skills')
    NeverShare     = @('auth.json')
    AccountInfo    = @{ Kind = 'json-path'; File = 'account.json'; EmailPath = 'user.email'; PlanPath = 'user.plan' }
}
"@ | Set-Content (Join-Path $env:AIP_HOME 'adapters\fake.psd1')

    Import-Module (Join-Path $PSScriptRoot '..\AiProfiles.psd1') -Force
}

AfterAll {
    Remove-Module AiProfiles -ErrorAction SilentlyContinue
    Remove-Item $script:Root -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item Env:\AIP_HOME -ErrorAction SilentlyContinue
}

Describe 'adapters' {
    It 'loads built-in and user adapters' {
        $names = (Get-AipTool).Name
        $names | Should -Contain 'codex'
        $names | Should -Contain 'fake'
    }

    It 'rejects an adapter without required keys' {
        InModuleScope AiProfiles {
            { ConvertTo-AipAdapter -Data @{ Name = 'x' } -Source 'x.psd1' } | Should -Throw '*Executable*'
        }
    }
}

Describe 'add' {
    BeforeAll { Add-AipProfile fake work -NoLogin -Note 'n' | Out-Null }

    It 'creates an isolated home with required and copied config' {
        $config = Get-Content (Join-Path $env:AIP_HOME 'profiles\fake\work\config.toml')
        $config | Should -Contain 'store = "file"'
        $config | Should -Contain 'model = "m1"'
        $config | Should -Not -Contain 'other = 1'
    }

    It 'links shared assets to the default home' {
        $home_ = Join-Path $env:AIP_HOME 'profiles\fake\work'
        (Get-Item (Join-Path $home_ 'skills')).LinkType | Should -Be 'Junction'
        Get-Content (Join-Path $home_ 'AGENTS.md') | Should -Be 'shared instructions'
    }

    It 'rejects duplicates, reserved and invalid names' {
        { Add-AipProfile fake work -NoLogin } | Should -Throw '*already exists*'
        { Add-AipProfile fake default -NoLogin } | Should -Throw '*reserved*'
        { Add-AipProfile fake 'Bad Name' -NoLogin } | Should -Throw '*Invalid profile name*'
    }

    It 'runs the login args with the profile env' {
        $out = Add-AipProfile fake withlogin 6>$null
        $out | Should -Match 'ARGS=login'
        $out | Should -Match ([regex]::Escape('profiles\fake\withlogin'))
    }
}

Describe 'run' {
    It 'sets the home and extra env only for the child and passes args through' {
        $env:FAKE_HOME = 'outer'
        $out = Invoke-AipProfile fake work -ArgumentList 'exec', '--flag', 'a b'
        $out | Should -Match ([regex]::Escape("HOME=$(Join-Path $env:AIP_HOME 'profiles\fake\work')"))
        $out | Should -Match 'EXTRA=x1'
        $out | Should -Match 'ARGS=exec --flag "a b"'
        $env:FAKE_HOME | Should -Be 'outer'
        $env:FAKE_EXTRA | Should -BeNullOrEmpty
        Remove-Item Env:\FAKE_HOME
    }

    It 'runs the default profile against the default home' {
        Invoke-AipProfile fake default | Should -Match ([regex]::Escape("HOME=$DefaultHome"))
    }

    It 'passes flags through the aip dispatcher' {
        aip run fake work --model x -c y | Should -Match 'ARGS=--model x -c y'
    }
}

Describe 'list and account info' {
    It 'lists default and registered profiles with account info' {
        Set-Content (Join-Path $env:AIP_HOME 'profiles\fake\work\account.json') '{"user":{"email":"me@example.com","plan":"pro"}}'
        $work = Get-AipProfile fake | Where-Object Name -eq 'work'
        $work.LoggedIn | Should -BeTrue
        $work.Account | Should -Be 'me@example.com'
        $work.Plan | Should -Be 'pro'
        (Get-AipProfile fake).Name | Should -Contain 'default'
    }

    It 'reads Codex auth.json claims without exposing tokens' {
        InModuleScope AiProfiles {
            $dir = Join-Path $TestDrive 'codexhome'
            New-Item -ItemType Directory $dir | Out-Null
            $claims = @{ email = 'a@b.c'; 'https://api.openai.com/auth' = @{ chatgpt_plan_type = 'plus' } } | ConvertTo-Json -Compress
            $payload = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($claims)).TrimEnd('=').Replace('+', '-').Replace('/', '_')
            @{ OPENAI_API_KEY = $null; tokens = @{ id_token = "h.$payload.s"; access_token = 'secret' } } | ConvertTo-Json | Set-Content (Join-Path $dir 'auth.json')

            $info = Get-AipAccountInfo -Adapter (Get-AipAdapter codex) -HomePath $dir
            $info.Account | Should -Be 'a@b.c'
            $info.Plan | Should -Be 'plus'
            $info.Mode | Should -Be 'chatgpt'
            ($info | Out-String) | Should -Not -Match 'secret'
        }
    }
}

Describe 'toml writer' {
    It 'updates top-level keys and leaves tables alone' {
        InModuleScope AiProfiles {
            $out = Set-AipTomlTopLevel -Lines @('a = 1', '[t]', 'b = 2') -RawLines ([ordered]@{ a = 'a = 5'; c = 'c = "x"' })
            $out | Should -Be @('a = 5', 'c = "x"', '[t]', 'b = 2')
        }
    }
}

Describe 'doctor' {
    It 'passes for a healthy profile and flags a broken config' {
        $checks = Test-AipSetup | Where-Object Check -like 'fake/work*'
        $checks.Status | Should -Not -Contain 'FAIL'

        Set-Content (Join-Path $env:AIP_HOME 'profiles\fake\work\config.toml') 'store = "keyring"'
        (Test-AipSetup | Where-Object Check -eq 'fake/work config').Status | Should -Be 'FAIL'
    }
}

Describe 'shim' {
    It 'writes a cmd that sets the profile env' {
        $bin = Join-Path $Root 'bin'
        New-AipShim fake work -BinPath $bin -NoPath 6>$null
        $content = Get-Content (Join-Path $bin 'fake-work.cmd')
        $content | Should -Contain "set `"FAKE_HOME=$(Join-Path $env:AIP_HOME 'profiles\fake\work')`""
        $content | Should -Contain 'set "FAKE_EXTRA=x1"'
        $content | Should -Contain 'fakecli %*'
    }
}

Describe 'remove' {
    It 'refuses the default profile' {
        { Remove-AipProfile fake default } | Should -Throw '*default*'
    }

    It 'unregisters without deleting unless -Purge' {
        Remove-AipProfile fake withlogin 6>$null
        Test-Path (Join-Path $env:AIP_HOME 'profiles\fake\withlogin') | Should -BeTrue
        (Get-AipProfile fake).Name | Should -Not -Contain 'withlogin'
    }

    It 'purges the profile but never the shared targets' {
        Remove-AipProfile fake work -Purge -Force 6>$null
        Test-Path (Join-Path $env:AIP_HOME 'profiles\fake\work') | Should -BeFalse
        Test-Path (Join-Path $DefaultHome 'skills\s.md') | Should -BeTrue
        Test-Path (Join-Path $DefaultHome 'AGENTS.md') | Should -BeTrue
    }
}

function Test-AipSetup {
    [CmdletBinding()]
    param()

    $result = [Collections.Generic.List[object]]::new()
    $add = { param($status, $check, $detail) $result.Add([pscustomobject]@{ Status = $status; Check = $check; Detail = $detail }) }

    $stored = @(Read-AipStore)
    $homes = @{}

    foreach ($adapter in Get-AipAdapter) {
        $tool = $adapter.Name
        $profiles = @($stored | Where-Object { $_.tool -eq $tool })
        $exe = Resolve-AipExecutable $adapter
        if ($exe) { & $add 'OK' "$tool executable" $exe.Source }
        elseif ($profiles.Count) { & $add 'FAIL' "$tool executable" "'$($adapter.Executable)' not on PATH" }
        else { & $add 'INFO' "$tool executable" 'not installed (no profiles)' }

        $homes[$adapter.DefaultHome.ToLowerInvariant()] = "$tool/default"

        foreach ($p in $profiles) {
            $id = "$tool/$($p.name)"
            if (-not (Test-Path -LiteralPath $p.home)) { & $add 'FAIL' "$id home" "missing: $($p.home)"; continue }

            $key = ([IO.Path]::GetFullPath($p.home)).ToLowerInvariant()
            if ($homes.ContainsKey($key)) { & $add 'FAIL' "$id isolation" "same home as $($homes[$key])" }
            else { $homes[$key] = $id; & $add 'OK' "$id isolation" $p.home }

            $missing = @(Test-AipInitConfig -Adapter $adapter -HomePath $p.home)
            if ($missing.Count) { & $add 'FAIL' "$id config" "missing or wrong: $($missing -join ', ')" }
            elseif ($adapter.InitConfig.Count) { & $add 'OK' "$id config" 'required settings present' }

            foreach ($asset in $adapter.SharedAssets) {
                $state = Get-AipLinkState (Join-Path $p.home $asset)
                switch ($state) {
                    'broken' { & $add 'WARN' "$id shared $asset" 'broken link' }
                    'absent' {
                        if (Test-Path -LiteralPath (Join-Path $adapter.DefaultHome $asset)) { & $add 'WARN' "$id shared $asset" 'not linked' }
                    }
                    'plain' { & $add 'INFO' "$id shared $asset" 'local copy (not linked)' }
                    default { & $add 'OK' "$id shared $asset" $state }
                }
            }

            foreach ($pattern in $adapter.NeverShare) {
                Get-ChildItem -Path (Join-Path $p.home $pattern) -Force -ErrorAction SilentlyContinue |
                    Where-Object { $_.LinkType } |
                    ForEach-Object { & $add 'FAIL' "$id never-share" "$($_.Name) is a $($_.LinkType.ToLowerInvariant()) to shared data" }
            }
        }
    }

    foreach ($p in $stored) {
        if (-not (Get-AipAdapterFiles).Contains($p.tool)) { & $add 'WARN' "$($p.tool)/$($p.name)" 'no adapter for this tool' }
    }
    $result
}

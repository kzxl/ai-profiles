# Reads the account identity of a profile from local files only. Never returns tokens.

function ConvertFrom-AipJwtPayload {
    param([Parameter(Mandatory)][string]$Token)
    $parts = $Token.Split('.')
    if ($parts.Count -lt 2) { return $null }
    $payload = $parts[1].Replace('-', '+').Replace('_', '/')
    $payload += '=' * ((4 - $payload.Length % 4) % 4)
    try { [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($payload)) | ConvertFrom-Json -AsHashtable }
    catch { $null }
}

function Get-AipJsonPathValue {
    param($Data, [string]$Path)
    if (-not $Path) { return $null }
    $node = $Data
    foreach ($part in $Path.Split('.')) {
        if ($node -is [System.Collections.IDictionary] -and $node.Contains($part)) { $node = $node[$part] }
        else { return $null }
    }
    $node
}

$script:AccountReaders = @{
    'none'            = { param($HomePath, $Spec) $null }

    'codex-auth-json' = {
        param($HomePath, $Spec)
        $file = Join-Path $HomePath ($(if ($Spec.File) { $Spec.File } else { 'auth.json' }))
        if (-not (Test-Path -LiteralPath $file)) { return @{ LoggedIn = $false } }
        $auth = Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable
        $tokens = $auth['tokens']
        if ($tokens -and $tokens['id_token']) {
            $claims = ConvertFrom-AipJwtPayload $tokens['id_token']
            $openai = if ($claims) { $claims['https://api.openai.com/auth'] } else { $null }
            return @{
                LoggedIn = $true
                Mode     = 'chatgpt'
                Account  = if ($claims) { $claims['email'] } else { $null }
                Plan     = if ($openai) { $openai['chatgpt_plan_type'] } else { $null }
            }
        }
        if ($auth['OPENAI_API_KEY']) { return @{ LoggedIn = $true; Mode = 'api-key' } }
        @{ LoggedIn = $false }
    }

    'json-path'       = {
        param($HomePath, $Spec)
        $file = Join-Path $HomePath $Spec.File
        if (-not (Test-Path -LiteralPath $file)) { return @{ LoggedIn = $false } }
        $data = Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable
        $email = Get-AipJsonPathValue $data $Spec.EmailPath
        @{
            LoggedIn = [bool]$email
            Account  = $email
            Plan     = Get-AipJsonPathValue $data $Spec.PlanPath
        }
    }
}

function Get-AipAccountInfo {
    param([Parameter(Mandatory)]$Adapter, [Parameter(Mandatory)][string]$HomePath)
    $kind = if ($Adapter.AccountInfo.Kind) { $Adapter.AccountInfo.Kind } else { 'none' }
    $reader = $script:AccountReaders[$kind]
    if (-not $reader) { throw "Adapter '$($Adapter.Name)': unknown AccountInfo kind '$kind'." }
    $info = try { & $reader $HomePath $Adapter.AccountInfo } catch { @{ LoggedIn = $null; Error = $_.Exception.Message } }
    if (-not $info) { $info = @{ LoggedIn = $null } }
    [pscustomobject]@{
        LoggedIn = $info['LoggedIn']
        Account  = $info['Account']
        Plan     = $info['Plan']
        Mode     = $info['Mode']
    }
}

# Bootstrap trusted host tools only; never copy authentication material.
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_NAME -cne 'WINDOWS-ALTRUFORGE' -or $env:GITHUB_REPOSITORY -cne 'Lephiziel/altruforge' -or $env:GITHUB_REF -cne 'refs/heads/main') {
    throw 'This bootstrap is restricted to the designated protected-main runner'
}
$public = Join-Path $env:RUNNER_TEMP 'altruforge-public-evidence'
# This directory is owned by this controller, and contains public JSON only.
if (Test-Path $public) { Remove-Item -Recurse -Force $public }
New-Item -ItemType Directory -Force $public | Out-Null
$private = Join-Path $env:LOCALAPPDATA ('Altruforge\acceptance\' + $env:GITHUB_RUN_ID + '-' + $env:GITHUB_RUN_ATTEMPT)
if (Test-Path $private) { throw 'Refusing to reuse a previous private controller directory' }
New-Item -ItemType Directory -Force $private | Out-Null
$bin = Join-Path $private 'bin'
New-Item -ItemType Directory $bin | Out-Null
function Verified-Download($Url, $Path, $Hash) {
    & curl.exe --fail --location --retry 2 --connect-timeout 20 --max-time 300 --output $Path $Url
    if ($LASTEXITCODE -ne 0) { throw 'Pinned tool download failed' }
    if ((Get-FileHash $Path -Algorithm SHA256).Hash -ine $Hash) { throw 'Pinned tool checksum mismatch' }
}
$ghArchive = Join-Path $private 'gh.zip'
Verified-Download 'https://github.com/cli/cli/releases/download/v2.108.0/gh_2.108.0_windows_amd64.zip' $ghArchive 'fbf16c540c4c167fd0b55da15e52cd62ee47a36bdb54e3092583699eff301ef7'
Expand-Archive -LiteralPath $ghArchive -DestinationPath (Join-Path $private 'gh')
$gh = Get-ChildItem (Join-Path $private 'gh') -Recurse -Filter gh.exe | Select-Object -First 1
if (!$gh) { throw 'Verified GitHub CLI archive has no executable' }
$codexArchive = Join-Path $private 'codex.tar.gz'
Verified-Download 'https://github.com/openai/codex/releases/download/rust-v0.171.0/codex-package-x86_64-pc-windows-msvc.tar.gz' $codexArchive '669941eff23dd8470fbf85d919a03d80c4e3d35b441e3fcd361c0f8630945be8'
$codexRoot = Join-Path $private 'codex'
New-Item -ItemType Directory $codexRoot | Out-Null
& tar.exe -xzf $codexArchive -C $codexRoot
if ($LASTEXITCODE -ne 0) { throw 'Verified Codex archive extraction failed' }
$codex = Get-ChildItem $codexRoot -Recurse -Filter codex.exe | Select-Object -First 1
if (!$codex) { throw 'Verified Codex package has no native executable' }
# Add the required strict profile only when no user config exists. Existing
# account stores and configuration are preserved; sign-in uses supported CLIs.
$codexHome = $env:CODEX_HOME
if (!$codexHome) { $codexHome = Join-Path $env:USERPROFILE '.codex' }
New-Item -ItemType Directory -Force $codexHome | Out-Null
$config = Join-Path $codexHome 'config.toml'
if (!(Test-Path $config)) {
    $strictConfig = @'
default_permissions = "workspace-only"
[permissions.workspace-only]
extends = ":workspace"
[permissions.workspace-only.filesystem]
":root" = "deny"
":minimal" = "read"
[permissions.workspace-only.filesystem.":workspace_roots"]
"." = "write"
[shell_environment_policy]
inherit = "core"
ignore_default_excludes = false
[windows]
sandbox = "mxc"
'@
    $stream = [System.IO.File]::Open($config, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    try { $bytes = [System.Text.Encoding]::UTF8.GetBytes($strictConfig); $stream.Write($bytes, 0, $bytes.Length); $stream.Flush() } finally { $stream.Dispose() }
}
# Keep all packaged sandbox companions beside Codex; do not copy just codex.exe.
$env:PATH = $bin + ';' + $gh.Directory.FullName + ';' + $codex.Directory.FullName + ';' + $env:PATH
& go build -o (Join-Path $bin 'altruforge.exe') ./cmd/altruforge
if ($LASTEXITCODE -ne 0) { throw 'Native Altruforge build failed' }
& go build -o (Join-Path $bin 'docker.exe') ./cmd/altruforge-docker-wsl
if ($LASTEXITCODE -ne 0) { throw 'Native WSL Docker adapter build failed' }
& go build -o (Join-Path $bin 'windows-acceptance.exe') ./scripts/windowsacceptance
if ($LASTEXITCODE -ne 0) { throw 'Native acceptance supervisor build failed' }
@("ALTRUFORGE_ACCEPTANCE_BIN=$bin", "ALTRUFORGE_ACCEPTANCE_PRIVATE=$private", "ALTRUFORGE_ACCEPTANCE_EVIDENCE=$public") | Out-File -FilePath $env:GITHUB_ENV -Encoding utf8 -Append
@($bin, $gh.Directory.FullName, $codex.Directory.FullName) | Out-File -FilePath $env:GITHUB_PATH -Encoding utf8 -Append
Write-Host 'Native Windows tools prepared. Existing account stores and provider configuration were preserved.'

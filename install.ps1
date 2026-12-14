#Requires -Version 5.1
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$ServerAddress,
    [string]$TenantId = '',
    [string]$ProvisioningKey = '',
    [string]$PreferredHostname = ''
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$server = [uri]$ServerAddress
if ($server.Scheme -notin @('http','https') -or $server.UserInfo -or $server.Query -or $server.Fragment) {
    throw 'Specify an HTTP or HTTPS Hub address without credentials or query parameters.'
}
$ServerAddress = $ServerAddress.TrimEnd('/')
if ($server.Scheme -eq 'http') {
    Write-Warning 'This Hub uses HTTP. Enrollment and installer downloads are not protected by TLS. Use HTTPS for production.'
}
if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -eq 'ARM64') {
    throw 'This Windows agent release requires x64 Windows.'
}
$directory = Join-Path $env:ProgramData 'VeraHub'
$configuration = Join-Path $directory 'agent.json'
$binary = Join-Path $directory 'agent.exe'
$key = Join-Path $directory 'identity_rsa'
$sshConfig = Join-Path $directory 'sshd_config'
$authorizedKeys = Join-Path $directory 'authorized_keys'
$serviceName = 'VeraHubAgent'
$capability = Get-WindowsCapability -Online -Name 'OpenSSH.Server*'
if (@($capability).Count -ne 1) { throw 'Microsoft OpenSSH Server capability is unavailable.' }
if ($capability.State -ne 'Installed') {
    $result = Add-WindowsCapability -Online -Name $capability.Name
    if ($result.RestartNeeded) { throw 'Restart Windows, then run this installer again.' }
}
New-Item -ItemType Directory -Force -Path $directory | Out-Null
# Protect device identity, enrollment configuration and binaries before writing them.
& icacls.exe $directory /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Cannot restrict the agent directory to SYSTEM and Administrators.' }

$staged = Join-Path $directory 'agent.exe.pending'
$backup = Join-Path $directory 'agent.exe.previous'
$previousConfiguration = $null
if (Test-Path $configuration) { $previousConfiguration = [IO.File]::ReadAllBytes($configuration) }
try {
    Invoke-WebRequest -UseBasicParsing -Uri "$ServerAddress/api/windows/agent.exe" -OutFile $staged
    $manifest = Invoke-RestMethod -Uri "$ServerAddress/api/windows/manifest"
    if ($manifest.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'Invalid agent checksum manifest.' }
    if ((Get-FileHash -Algorithm SHA256 $staged).Hash.ToLowerInvariant() -ne $manifest.sha256) {
        throw 'Agent download checksum mismatch.'
    }
    $sshDirectory = Join-Path $env:WINDIR 'System32\OpenSSH'
    if (-not (Test-Path $key)) {
        # Empty passphrase is intentional for the protected SYSTEM service key.
        $keygen = Join-Path $sshDirectory 'ssh-keygen.exe'
        $process = Start-Process -FilePath $keygen -ArgumentList @('-t','rsa','-b','3072','-m','PEM','-f',('"' + $key + '"'),'-N','""') -Wait -PassThru -NoNewWindow
        if ($process.ExitCode -ne 0) { throw 'Device identity creation failed.' }
    }
    if (-not (Test-Path $authorizedKeys)) {
        $public = & (Join-Path $sshDirectory 'ssh-keygen.exe') -y -f $key
        if ($LASTEXITCODE -ne 0) { throw 'Cannot derive the local agent public key.' }
        [IO.File]::WriteAllText($authorizedKeys, ($public + "`r`n"), [Text.UTF8Encoding]::new($false))
    }
    # The file contains a public key only. Standard accounts need read access
    # when Windows OpenSSH checks their authorized keys; private keys stay protected.
    & icacls.exe $authorizedKeys /grant:r '*S-1-5-32-545:R' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Cannot grant Windows account access to the public authorization file.' }
    if (-not (Test-Path $sshConfig)) {
        $keyPath = $key.Replace('\','/')
        $sftp = (Join-Path $sshDirectory 'sftp-server.exe').Replace('\','/')
        $text = @"
Port 22220
ListenAddress 127.0.0.1
ListenAddress ::1
HostKey "$keyPath"
PasswordAuthentication yes
PubkeyAuthentication yes
AuthorizedKeysFile "$($authorizedKeys.Replace('\','/'))"
AllowTcpForwarding no
AllowAgentForwarding no
PermitTunnel no
Subsystem sftp "$sftp"
"@
        [IO.File]::WriteAllText($sshConfig, $text, [Text.UTF8Encoding]::new($false))
    }
    & (Join-Path $sshDirectory 'sshd.exe') -t -f $sshConfig
    if ($LASTEXITCODE -ne 0) { throw 'Local SSH configuration validation failed.' }

    if (Test-Path $configuration) {
        $config = Get-Content -Raw $configuration | ConvertFrom-Json
        if ($config.server -ne $ServerAddress) { throw 'This agent belongs to another Hub. Existing identity is preserved.' }
        if ($TenantId -and $config.tenant -and $TenantId -ne $config.tenant) { throw 'Existing workspace differs. Re-enrollment requires an explicit migration.' }
    } else {
        if (-not $PreferredHostname) { $PreferredHostname = $env:COMPUTERNAME.ToLowerInvariant() }
        $config = [ordered]@{
            server = $ServerAddress; tenant = $TenantId; provisioning_key = $ProvisioningKey
            identity = [guid]::NewGuid().ToString(); hostname = $PreferredHostname
            private_key = $key; ssh_port = 22220; rdp_port = [int](Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp').PortNumber; ssh_config = $sshConfig
        }
        [IO.File]::WriteAllText($configuration, ($config | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
    }
    $existing = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
    if ($existing) { Stop-Service -Name $serviceName -ErrorAction Stop }
    if (Test-Path $binary) { Copy-Item $binary $backup -Force }
    Move-Item $staged $binary -Force
    try {
        if (-not $config.tenant -and -not $config.provisioning_key) {
            & $binary -config $configuration -pair
            if ($LASTEXITCODE -ne 0) { throw 'Device pairing did not complete.' }
        }
        if (-not $existing) {
            New-Service -Name $serviceName -DisplayName 'VeraHub Windows Agent' -BinaryPathName ('"' + $binary + '" -config "' + $configuration + '"') -StartupType Automatic | Out-Null
        }
        # Recovery restarts a failed private SSH child/tunnel service without touching global sshd.
        & sc.exe failure $serviceName reset= 86400 actions= restart/5000/restart/15000/restart/60000 | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Cannot configure service recovery.' }
        Start-Service -Name $serviceName
        Start-Sleep -Seconds 3
        if ((Get-Service $serviceName).Status -ne 'Running') { throw 'The Windows agent did not remain running.' }
        Write-Host 'VeraHub agent is running. Approve this device in the Hub if enrollment is pending.'
        Write-Host 'Use your assigned Windows username and Hub SSH identity for terminal access. Browser RDP is a separate Hub capability.'
    } catch {
        Stop-Service -Name $serviceName -ErrorAction SilentlyContinue
        if ($null -ne $previousConfiguration) { [IO.File]::WriteAllBytes($configuration, $previousConfiguration) }
        if (-not $existing -and (Get-Service -Name $serviceName -ErrorAction SilentlyContinue)) {
            & sc.exe delete $serviceName | Out-Null
        }
        if (Test-Path $backup) {
            Copy-Item $backup $binary -Force
            if ($existing) { Start-Service -Name $serviceName }
        }
        throw
    }
} finally {
    if (Test-Path $staged) { Remove-Item -LiteralPath $staged }
}

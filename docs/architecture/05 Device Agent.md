# Device agent

The agent is an application running on the managed host, separate from the five-container control stack. Its source lives in `agent/`; `agent/pkg/agentd` owns configuration, authentication, device state and reverse-tunnel lifecycle.

## Lifecycle

```mermaid
flowchart LR
  Install["Install on managed host"] --> Key["Load / create device identity"]
  Key --> Enroll["Pair or provision into namespace"]
  Enroll --> Connect["Dial server outbound"]
  Connect --> Tunnel["Maintain reverse tunnel"]
  Tunnel --> Session["Handle authorized device session"]
  Tunnel --> Retry["Reconnect / update liveness"]
  Retry --> Connect
```

Configuration includes the server address, device private-key path and tenant/namespace association. The current agent code supports legacy reverse dialing and a newer multiplexed transport. Device OS authentication and system information helpers live under `agent/pkg/osauth` and `agent/pkg/sysinfo`.

A browser login is not a device installation. Running the control stack on a Mac does not enroll that Mac as a managed Linux host. The default production Compose configuration does not start a sample agent. Development/test agent Compose files are separate and are not implicitly active.

Before a real device can reach this server, its address must be reachable from that device. `localhost` on a remote Ubuntu host refers to that host, not this Mac. Avoid copying private device keys into the Obsidian vault or Git.

No real device enrollment or interactive SSH/SCP/SFTP session is claimed by these notes.

Related: [04 Gateway and Connections](04%20Gateway%20and%20Connections.md), [06 Data and Trust](06%20Data%20and%20Trust.md).


## Windows service preview

`agent/cmd/windows-agent` is a Windows SCM service using the existing device-authentication API and V2 reverse tunnel. `install.ps1` is generated into the Add Device flow through a PowerShell command builder. Server-owned endpoints expose the script, x64 executable and checksum. Both source server Dockerfiles cross-build the executable and bundle it with the installer.

The agent’s RSA identity is also the host key of its private loopback OpenSSH process. Hub public-key authentication uses the existing signed proof, binding username and device name to the offered ephemeral RSA key. The agent completes incoming SSH proof before making a native Windows login. The dedicated loopback sshd trusts the protected device public key to log into the requested Windows account, using OpenSSH’s Windows token and shell implementation. This is a privileged device agent. Its installation directory and private keys are restricted to SYSTEM and Administrators. The authorized-keys file contains only a public key and grants Windows users read access for OpenSSH account validation. No machine-wide SSH configuration is changed. Installing the Microsoft capability may create its vendor-default firewall rule; the private SSH listener binds only loopback. Protected agent diagnostics are written to `agent.log` in the installation directory.

The relay preserves channel requests, terminal resize, stdout, stderr, exit status and SFTP session transport. SSH EOF is delayed until stderr has drained. Session closure and tunnel loss close associated SSH connections. The service reauthenticates periodically and reconnects outbound after transport failures. Completed terminal sessions continue through the existing Hub recording code, storage and retention model. A local RDP-only broker destination is groundwork for desktop transport. It does not provide a desktop viewer or graphical recording.

Windows runtime validation remains pending. Automated Linux-based relay tests are not evidence of Windows account/service compatibility. Persistent installation identity is product state. No persistent Hub fixtures were created by the focused tests.

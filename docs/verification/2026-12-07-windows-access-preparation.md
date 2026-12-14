# Windows agent preview verification

Dates: December 7–8, 2026. Local preview: `v0.31.0-windows.1`.

## Implemented scope

- An x64 Windows executable using the existing device-authentication, pairing, approval and outbound V2 tunnel APIs, with a persistent Windows SCM service.
- A dedicated loopback-only Microsoft OpenSSH child process. Hub ephemeral SSH key proofs are verified before using the protected device key for a target Windows account. Password authentication passes through to Windows OpenSSH. This is a privileged SYSTEM agent, equivalent to the Linux agent's account-switching trust model.
- Session-channel bridging for shell, command, PTY, resize, stdout, stderr and exit status; forwarding channels are rejected. Session close and tunnel loss close tracked SSH connections. A failed private SSH process terminates the agent so SCM recovery can restart it.
- A PowerShell bootstrap served by the Hub, binary/checksum endpoints, Windows enrollment UI and a role-gated What's New preview tutorial. Installation preserves persistent device identity, validates private SSH configuration, verifies download checksums and retains the previous binary/configuration for failed-upgrade rollback. HTTP warns about unprotected transport; checksums alone do not authenticate an HTTP download.
- A bounded, local-machine RDP transport foundation. **There is no browser RDP gateway, graphical recording or RDP playback in this preview.**

## Verified checks

- Go tests in `agent/cmd/windows-agent` pass. Tests cover both mocked Windows-password and Hub ephemeral-key SSH handshakes, stdout/stderr, exit status, disconnect teardown, invalid enrollment configuration and rejection of altered key-proof data. These are protocol fixtures on Linux, not native Windows login tests.
- The agent cross-builds for `windows/amd64`.
- Server `windowsagent` and `app` tests pass, including release downloads/checksum, no-store responses and missing-artifact behavior. The first file-serving attempt returned 404 because of the framework filesystem wrapper; explicit streaming corrected it.
- Six enrollment UI tests pass, TypeScript checking passes, targeted ESLint passes in the complete build context, and the production console builds. A bind-mounted lint experiment masked generated API files and reported unresolved types; lint in the complete build context passed.
- Installer AST parsing succeeds in Microsoft's official PowerShell 7.4 container. This does **not** validate Windows PowerShell 5.1 execution, Windows services or ACL semantics.
- The workstation stack was started without deleting volumes. The dashboard rendered its sign-in screen in an isolated browser tab. Live public artifact probes retrieved the exact source installer and a Windows binary whose SHA256 matched the served manifest.
- A relay regression could forward EOF before stderr drained. The bridge now drains stderr first and both authentication integration cases pass.

## Native Windows observations and remaining gates

The user designated the Windows machine reached through the `vira remote` RDP connection for testing. Administrator PowerShell was accessible; its command shell reported build `10.0.20348.169`. Microsoft OpenSSH Server was installed through Optional Features. Afterwards `sc query sshd` reported STOPPED, and existing RDP remained available. The private agent has not been installed or executed on this machine.

On resuming verification Windows App was showing a different connection, `Almahdi`; no changes were made to that machine. The user was asked to reopen the designated test connection. Workstation Hub ports are bound to loopback; a remote machine must have an explicitly reachable Hub address to enroll. No public exposure, DNS or firewall change was made.

Outstanding acceptance: actual PowerShell 5.1 installation and rerun/rollback, standard/admin/domain Windows account behavior, host-key pinning against native OpenSSH, enrollment and approval, denied/unassigned access, reconnect/reboot, revocation/session closure and recording playback/retention through the real Hub. Windows support remains preview until these pass.

RDP requires a separate authenticated desktop gateway, NLA and destination-certificate handling, Hub access-rule/approval integration, graphical recording and playback, recording storage/retention, and tenant-isolation tests. A TCP relay alone does not provide any of these guarantees. Apache Guacamole documents an available graphical protocol recording approach: https://guacamole.apache.org/doc/gug/configuring-guacamole.html#graphical-session-recording .

## Test ownership and cleanup

No persistent Hub test users, devices, namespaces or session records were created. Protocol fixtures (`fixture-user`, `fixture-windows`, `owned-session`) exist only in test process memory. File fixtures use test-owned temporary directories with framework teardown. Live Hub probes were read-only. No Hub cleanup was needed. Existing accounts, devices, session records, volumes, settings, signing keys and user files were preserved. The installed Microsoft OpenSSH capability is retained as an authorized test-host prerequisite. No credentials were put in source or this report.

README and the repository's Device Agent / Session Recording architecture notes were updated. The configured nested Obsidian vault `../CloudMateHub/CloudMateHub` is absent; no vault file was created or replaced. No Git or registry publication was performed. Unchanged workstation components reuse the previously built v0.30.0 binaries under the local versioned preview tags; server and UI are rebuilt for this preview.

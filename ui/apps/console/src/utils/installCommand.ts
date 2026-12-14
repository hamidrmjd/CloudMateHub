/**
 * Builds the CloudMateHub agent install command. Pass the credential env pair:
 * `PROVISIONING_KEY=<key>` to enroll into the key's namespace under the key's mode,
 * or the deprecated `TENANT_ID=<id>` to land the device in the namespace's pending list.
 */
export function buildInstallCommand(
  credential: string,
  serverAddress: string,
): string {
  return [
    `curl -sSf ${serverAddress}/install.sh | \\`,
    `        ${credential} \\`,
    "        sh",
  ].join("\n");
}

/**
 * Builds the one-line Docker connector install command. Pass the same credential env pair as
 * {@link buildInstallCommand}: every container the connector finds enrolls with it.
 */
export function buildConnectorCommand(
  credential: string,
  serverAddress: string,
): string {
  return `curl -sSf ${serverAddress}/install.sh | ${credential} SERVER_ADDRESS=${serverAddress} sh -s connector`;
}

/** Builds a PowerShell bootstrap using the current Hub and enrollment context. */
export function buildWindowsInstallCommand(
  serverAddress: string,
  credential = "",
  hostname = "",
): string {
  const quote = (value: string) => `'${value.replaceAll("'", "''")}'`;
  const parts = [
    `& ([scriptblock]::Create((Invoke-WebRequest -UseBasicParsing ${quote(`${serverAddress}/api/windows/install.ps1`)}).Content))`,
    `-ServerAddress ${quote(serverAddress)}`,
  ];
  if (credential) {
    const separator = credential.indexOf("=");
    const key = credential.slice(0, separator);
    const value = credential.slice(separator + 1);
    if (separator < 0 || !["TENANT_ID", "PROVISIONING_KEY"].includes(key)) {
      throw new Error("Unsupported Windows enrollment credential");
    }
    parts.push(`${key === "TENANT_ID" ? "-TenantId" : "-ProvisioningKey"} ${quote(value)}`);
  }
  if (hostname.trim()) parts.push(`-PreferredHostname ${quote(hostname.trim())}`);
  return parts.join(" ");
}

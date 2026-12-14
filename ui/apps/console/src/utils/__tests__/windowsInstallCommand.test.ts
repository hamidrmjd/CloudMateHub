import { describe, expect, it } from "vitest";
import { buildWindowsInstallCommand } from "../installCommand";

describe("Windows enrollment command", () => {
  it("uses the current Hub address including its published port", () => {
    const command = buildWindowsInstallCommand("https://hub.example:8443");
    expect(command).toContain("https://hub.example:8443/api/windows/install.ps1");
    expect(command).toContain("-ServerAddress 'https://hub.example:8443'");
    expect(command).not.toContain("-TenantId");
  });
  it("quotes provisioning credentials and optional hostnames as PowerShell literals", () => {
    const command = buildWindowsInstallCommand("https://hub.example", "PROVISIONING_KEY=abc'def", "pc'; Write-Host example");
    expect(command).toContain("-ProvisioningKey 'abc''def'");
    expect(command).toContain("-PreferredHostname 'pc''; Write-Host example'");
  });
  it("rejects unsupported enrollment parameters", () => {
    expect(() => buildWindowsInstallCommand("https://hub.example", "SHELL=bad")).toThrow();
  });
});

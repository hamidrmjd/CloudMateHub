import type { Action } from "@/utils/permission";

type TutorialStep = {
  id: string;
  title: string;
  description: string;
  instructions: readonly string[];
  path: string;
  link: string;
  instanceAdmin?: boolean;
  permission?: Action;
  requiresAccessPolicies?: boolean;
};

/** One-time walkthrough for the current user-facing feature release. */
export const latestUpdate: { id: string; title: string; steps: readonly TutorialStep[] } = {
  id: "windows-0.31.0-preview-1",
  title: "Windows agent preview",
  steps: [
    {
      id: "install-windows-agent",
      title: "Enroll a Windows machine",
      description: "Install an outbound Windows service from administrator PowerShell.",
      instructions: [
        "Open Devices → Add device and select Windows.",
        "Copy the generated command and run it in administrator PowerShell on the Windows machine.",
        "Complete device pairing or approve the pending device in the selected workspace.",
        "This preview requires a Hub address reachable from the Windows machine. End-to-end Windows validation is still in progress.",
      ],
      path: "/devices",
      link: "Go to Devices",
      instanceAdmin: true,
    },
    {
      id: "windows-terminal",
      title: "Windows terminal recording",
      description: "Windows terminal output uses the existing SSH recording path.",
      instructions: [
        "Choose an online Windows device and select Open console.",
        "Use your assigned login and access rules. Review recordings under Sessions.",
        "Browser RDP and graphical recordings are the next development stage.",
      ],
      path: "/console",
      link: "Go to Browser Console",
    },
  ],
};

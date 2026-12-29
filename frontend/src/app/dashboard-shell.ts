import { createContext } from "react";

export const SidebarVisitContext = createContext<string | undefined>(undefined);
export const SidebarVisibilityContext = createContext(true);
export const DashboardSwitchContext = createContext<{
  requestSwitch: (workspace: string) => void;
  requestCreate: () => void;
} | null>(null);
export const ReturnProjectContext = createContext<{
  projectId?: string;
  pending: boolean;
  title?: string;
  duplicate?: boolean;
  onProjectVisit?: (name: string) => void;
}>({ pending: false });

export type DashboardFrameShellTargets = {
  banner: HTMLDivElement | null;
  body: HTMLDivElement | null;
};

export type DashboardShellTargets = {
  desktopSidebar: HTMLDivElement | null;
  mobileSidebar: HTMLDivElement | null;
  mobileSidebarOpen?: boolean;
  content: HTMLDivElement | null;
  quickstart: HTMLDivElement | null;
  mainContainer: HTMLDivElement | null;
};

export type DashboardFrameShellProps = {
  onReady?: (targets: DashboardFrameShellTargets) => void;
};

export type DashboardBodyShellProps = {
  isRootPath?: boolean;
  routeKey?: string;
  onReady?: (targets: DashboardShellTargets) => void;
};

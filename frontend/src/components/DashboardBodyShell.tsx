import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";
import type {
  DashboardBodyShellProps,
  DashboardShellTargets,
} from "@/app/dashboard-shell";
import { MAIN_SCROLL_RESTORATION_ID } from "@/app/router/NavigationScrollRestoration";
import { DashboardHeader } from "@/components/header/DashboardHeader";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

function subscribeToViewport(onStoreChange: () => void) {
  window.addEventListener("resize", onStoreChange);
  return () => window.removeEventListener("resize", onStoreChange);
}

function getDesktopSnapshot() {
  return window.innerWidth >= 768;
}

function getServerDesktopSnapshot() {
  return true;
}

function useDesktopViewport() {
  return useSyncExternalStore(
    subscribeToViewport,
    getDesktopSnapshot,
    getServerDesktopSnapshot
  );
}

export function DashboardBodyShell({
  variant,
  isRootPath = false,
  routeKey = "",
  onReady,
}: DashboardBodyShellProps) {
  const { t } = useTranslation();
  const desktopSidebarRef = useRef<HTMLDivElement>(null);
  // BodyLayout portals here before opening; keep the target and its children mounted.
  const [mobileSidebarTarget, setMobileSidebarTarget] =
    useState<HTMLDivElement | null>(null);
  const mobileSidebarOpenerRef = useRef<HTMLElement | null>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const quickstartRef = useRef<HTMLDivElement>(null);
  const mainContainerRef = useRef<HTMLDivElement>(null);
  const isDesktop = useDesktopViewport();
  const [isMobileSidebarOpen, setIsMobileSidebarOpen] = useState(false);

  const showWorkspaceChrome = variant === "workspace" && !isRootPath;
  const showHeader = variant === "issues" || showWorkspaceChrome;
  const mobileSidebarOverlay = (
    <Sheet
      open={isMobileSidebarOpen && !isDesktop}
      onOpenChange={setIsMobileSidebarOpen}
    >
      <SheetContent
        side="left"
        width="navigation"
        keepMounted
        inert={!isMobileSidebarOpen || isDesktop}
        finalFocus={() => (isDesktop ? false : mobileSidebarOpenerRef.current)}
        className="bg-control-bg"
      >
        <SheetHeader>
          <SheetTitle className="sr-only">{t("common.navigation")}</SheetTitle>
        </SheetHeader>
        <div
          ref={setMobileSidebarTarget}
          className="min-h-0 flex-1 overflow-y-auto overscroll-y-contain bg-control-bg"
        />
      </SheetContent>
    </Sheet>
  );

  useEffect(() => {
    setIsMobileSidebarOpen(false);
  }, [routeKey]);

  useEffect(() => {
    if (isDesktop) {
      setIsMobileSidebarOpen(false);
    }
  }, [isDesktop]);

  useEffect(() => {
    const targets: DashboardShellTargets = {
      desktopSidebar: showWorkspaceChrome ? desktopSidebarRef.current : null,
      mobileSidebar: showWorkspaceChrome ? mobileSidebarTarget : null,
      mobileSidebarOpen:
        showWorkspaceChrome && isMobileSidebarOpen && !isDesktop,
      content: contentRef.current,
      quickstart: quickstartRef.current,
      mainContainer: mainContainerRef.current,
    };
    onReady?.(targets);
  }, [
    isDesktop,
    isMobileSidebarOpen,
    mobileSidebarTarget,
    onReady,
    showWorkspaceChrome,
  ]);

  return (
    <div className="flex h-full flex-col overflow-hidden">
      {showHeader ? (
        <nav
          className="shrink-0 border-b border-block-border bg-background"
          data-label="bb-dashboard-header"
        >
          <div className="mx-auto max-w-full">
            <DashboardHeader
              showLogo={showHeader}
              showMobileSidebarToggle={showWorkspaceChrome}
              mobileSidebarOpen={isMobileSidebarOpen && !isDesktop}
              onOpenMobileSidebar={(trigger) => {
                mobileSidebarOpenerRef.current = trigger;
                setIsMobileSidebarOpen(true);
              }}
            />
          </div>
        </nav>
      ) : null}

      <div
        className="flex flex-1 overflow-hidden"
        data-label="bb-dashboard-body"
      >
        {showWorkspaceChrome ? (
          <>
            {mobileSidebarOverlay}

            <aside
              className={cn("shrink-0", isDesktop ? "flex" : "hidden")}
              data-label="bb-dashboard-static-sidebar"
            >
              <div className="flex w-52 flex-col bg-control-bg">
                <div
                  ref={desktopSidebarRef}
                  className="flex flex-1 flex-col overflow-y-auto overscroll-y-contain py-0"
                />
              </div>
            </aside>
          </>
        ) : null}

        <div
          className={cn(
            "flex min-w-0 flex-1 flex-col",
            variant === "issues" ? "border-x border-block-border" : ""
          )}
          data-label="bb-main-body-wrapper"
        >
          <div
            id="bb-layout-main"
            role="main"
            data-scroll-restoration-id={MAIN_SCROLL_RESTORATION_ID}
            ref={mainContainerRef}
            className={cn(
              "flex-1 overflow-y-auto overscroll-y-contain",
              variant === "workspace" ? "overflow-x-auto md:min-w-0" : "min-w-0"
            )}
          >
            <div ref={contentRef} className="h-full" />
          </div>
        </div>
      </div>

      <div ref={quickstartRef} />
    </div>
  );
}

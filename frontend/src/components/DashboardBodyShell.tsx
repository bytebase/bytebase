import { PanelLeftClose } from "lucide-react";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useTranslation } from "react-i18next";
import type {
  DashboardBodyShellProps,
  DashboardShellTargets,
} from "@/app/dashboard-shell";
import { MAIN_SCROLL_RESTORATION_ID } from "@/app/router/NavigationScrollRestoration";
import { DashboardHeader } from "@/components/header/DashboardHeader";
import { SidebarChrome, SidebarLogo } from "@/components/header/SidebarChrome";
import { IconButton } from "@/components/ui/icon-button";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { navigationStyles } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { STORAGE_KEY_SIDEBAR_HIDDEN } from "@/utils/storage-keys";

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

  const showWorkspaceChrome = !isRootPath;
  const [hidden, setHidden] = useState(() => {
    try {
      return localStorage.getItem(STORAGE_KEY_SIDEBAR_HIDDEN) === "true";
    } catch {
      return false;
    }
  });
  const visible = isDesktop && !hidden;
  const showRef = useRef<HTMLButtonElement>(null);
  const hideRef = useRef<HTMLButtonElement>(null);
  const moveFocus = useRef(false);

  function changeVisibility(nextHidden: boolean) {
    moveFocus.current = true;
    setHidden(nextHidden);
    try {
      localStorage.setItem(STORAGE_KEY_SIDEBAR_HIDDEN, String(nextHidden));
    } catch {
      // Keep the toggle usable when the browser blocks storage.
    }
  }
  useLayoutEffect(() => {
    if (moveFocus.current) {
      moveFocus.current = false;
      (hidden ? showRef : hideRef).current?.focus();
    }
  }, [hidden]);
  const scrollArea = "min-h-0 flex-1 overflow-y-auto overscroll-y-contain";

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
        className="bg-sidebar px-2.5"
      >
        <SheetHeader className="min-h-13 items-center border-none px-0 py-1 [&>button]:size-11 [&>button]:grid [&>button]:place-items-center">
          <SheetTitle className="sr-only">{t("common.navigation")}</SheetTitle>
          <SidebarLogo />
        </SheetHeader>
        <SidebarChrome visible={isMobileSidebarOpen && !isDesktop}>
          <div ref={setMobileSidebarTarget} className={scrollArea} />
        </SidebarChrome>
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
    <div className="flex h-full overflow-hidden" data-label="bb-dashboard-body">
      {showWorkspaceChrome && (
        <>
          {mobileSidebarOverlay}
          <aside
            data-label="bb-dashboard-static-sidebar"
            inert={!visible}
            className={cn(
              "w-52 shrink-0 flex-col border-r border-block-border bg-sidebar px-2.5",
              visible ? "flex" : "hidden"
            )}
          >
            <div className={cn(navigationStyles.bar, "justify-between")}>
              <SidebarLogo />
              {visible && (
                <IconButton
                  ref={hideRef}
                  icon={PanelLeftClose}
                  tooltip
                  aria-label={t("common.hide-sidebar")}
                  onClick={() => changeVisibility(true)}
                />
              )}
            </div>
            <SidebarChrome visible={visible}>
              <div ref={desktopSidebarRef} className={scrollArea} />
            </SidebarChrome>
          </aside>
        </>
      )}
      <div
        className="flex min-w-0 flex-1 flex-col"
        data-label="bb-main-body-wrapper"
      >
        {showWorkspaceChrome && (
          <DashboardHeader
            sidebarHidden={hidden}
            showRef={showRef}
            onShowSidebar={() => changeVisibility(false)}
            mobileSidebarOpen={isMobileSidebarOpen && !isDesktop}
            onOpenMobileSidebar={(trigger) => {
              mobileSidebarOpenerRef.current = trigger;
              setIsMobileSidebarOpen(true);
            }}
          />
        )}
        <div
          id="bb-layout-main"
          role="main"
          data-scroll-restoration-id={MAIN_SCROLL_RESTORATION_ID}
          ref={mainContainerRef}
          className="min-w-0 flex-1 overflow-x-auto overflow-y-auto overscroll-y-contain"
        >
          <div ref={contentRef} className="h-full" />
        </div>
        <div
          id="bb-layout-selection"
          className="shrink-0 px-4 pt-2 pb-6 empty:hidden"
        />
        <div ref={quickstartRef} className="shrink-0" />
      </div>
    </div>
  );
}

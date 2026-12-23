import { Settings } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DASHBOARD } from "@/app/router/handles";
import { Button } from "@/components/ui/button";
import { FeatureModal } from "@/components/ui/feature-modal";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { useSqlEditorAgentOverlay } from "@/modules/sql-editor/hooks/useSqlEditorAgentOverlay";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { getSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { ConnectionPane } from "./ConnectionPane/ConnectionPane";
import { requestSQLEditorFocus } from "./StandardPanel/state";

function currentFocusActor() {
  const app = useAppStore.getState();
  const actor = app.currentUser;
  const workspace = app.serverInfo?.workspace ?? app.workspace?.name;
  if (!workspace || !actor?.name || !actor.email || !actor.workspace) return;
  return JSON.stringify([workspace, actor.name, actor.email, actor.workspace]);
}

type ConnectionFocusScope = { tabId: string; project: string; actor: string };

/**
 * Right-side Sheet hosting the `ConnectionPane`.
 */
export function ConnectionPanel() {
  const { t } = useTranslation();
  const open = useSQLEditorStore((s) => s.showConnectionPanel);
  useSqlEditorAgentOverlay(open);
  const setShowConnectionPanel = useSQLEditorStore(
    (s) => s.setShowConnectionPanel
  );
  const mounted = useRef(false);
  const focusScope = useRef<ConnectionFocusScope>(undefined);
  const [closedFocusScope, setClosedFocusScope] =
    useState<ConnectionFocusScope>();
  useLayoutEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useLayoutEffect(() => {
    if (!open) return;
    const tabs = getSQLEditorTabsState();
    const tab = tabs.tabsById.get(tabs.currentTabId);
    const actor = currentFocusActor();
    focusScope.current =
      tab?.mode === "SAVED_QUERY" && actor
        ? { tabId: tab.id, project: getSQLEditorEditorState().project, actor }
        : undefined;
  }, [open]);
  // The Sheet's close callbacks precede its aria-hidden cleanup.
  useEffect(() => {
    const scope = closedFocusScope;
    if (!scope) return;
    requestSQLEditorFocus({
      tabId: scope.tabId,
      isCurrent: () => {
        const tabs = getSQLEditorTabsState();
        return (
          mounted.current &&
          !useSQLEditorStore.getState().showConnectionPanel &&
          getSQLEditorEditorState().project === scope.project &&
          currentFocusActor() === scope.actor &&
          tabs.currentTabId === scope.tabId &&
          tabs.tabsById.get(scope.tabId)?.mode === "SAVED_QUERY"
        );
      },
    });
    setClosedFocusScope(undefined);
  }, [closedFocusScope]);
  const allowManageInstance = hasWorkspacePermissionV2("bb.instances.list");
  // Hoisted from ConnectionPaneInner so the FeatureModal portal mounts as
  // a SIBLING of the drawer Sheet rather than a descendant. With both at
  // the same nesting level the FeatureModal's overlay reliably stacks
  // above the Sheet's overlay regardless of Base UI portal scheduling.
  const [missingFeature, setMissingFeature] = useState<PlanFeature | undefined>(
    undefined
  );

  // Escape doesn't close the drawer, but a mask click does: cancel Base UI's
  // close handling when the reason is `escape-key`; outside-press (mask
  // click) is allowed through.
  const handleOpenChange = (
    next: boolean,
    eventDetails?: { reason?: string; cancel?: () => void }
  ) => {
    if (!next && eventDetails?.reason === "escape-key") {
      eventDetails.cancel?.();
      return;
    }
    setShowConnectionPanel(next);
  };

  const handleOpenChangeComplete = (next: boolean) => {
    const scope = focusScope.current;
    if (next || !scope) return;
    setClosedFocusScope(scope);
  };

  return (
    <>
      <Sheet
        open={open}
        onOpenChange={handleOpenChange}
        onOpenChangeComplete={handleOpenChangeComplete}
      >
        <SheetContent
          width="wide"
          className="p-0"
          finalFocus={() => !focusScope.current}
        >
          <SheetHeader>
            <div className="flex items-center gap-x-1">
              <SheetTitle>{t("database.select")}</SheetTitle>
              {allowManageInstance && (
                <Tooltip content={t("sql-editor.manage-connections")}>
                  <Button
                    appearance="secondary"
                    size="sm"
                    className={cn("w-7 p-1")}
                    aria-label={t("sql-editor.manage-connections")}
                    // Just navigate. The route change unmounts the SQL
                    // editor; pre-closing the drawer adds an unnecessary
                    // close transition.
                    onClick={() => {
                      void router.push({ name: INSTANCE_ROUTE_DASHBOARD });
                    }}
                  >
                    <Settings className="size-4" />
                  </Button>
                </Tooltip>
              )}
            </div>
          </SheetHeader>
          <SheetBody className="p-0">
            <ConnectionPane show={open} onMissingFeature={setMissingFeature} />
          </SheetBody>
        </SheetContent>
      </Sheet>
      {/* Sibling-of-Sheet placement: ensures the modal portal mounts after
          the Sheet's portal in the overlay layer, so its backdrop reliably
          stacks ABOVE the drawer. */}
      <FeatureModal
        open={!!missingFeature}
        feature={missingFeature}
        onOpenChange={(o) => {
          if (!o) setMissingFeature(undefined);
        }}
      />
    </>
  );
}

import {
  closestCenter,
  DndContext,
  type DragEndEvent,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  horizontalListSortingStrategy,
  SortableContext,
} from "@dnd-kit/sortable";
import { House, Plus } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { TabScroller } from "@/components/ui/tab-scroller";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { tabListEvents } from "@/modules/sql-editor/model/TabList/events";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { getSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useOpenTabList,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import type { SQLEditorTab } from "@/types/sqlEditor/tab";
import { isValidProjectName } from "@/types/v1/project";
import { TabContextMenu, type TabContextMenuHandle } from "./TabContextMenu";
import { TabItem } from "./TabItem/TabItem";

type CloseTabAction =
  "CLOSE" | "CLOSE_OTHERS" | "CLOSE_TO_THE_RIGHT" | "CLOSE_SAVED" | "CLOSE_ALL";

type PendingClose = {
  tab: SQLEditorTab;
  anchor: HTMLElement | null;
  resolve: (confirmed: boolean) => void;
};

type Props = {
  homeActive?: boolean;
  onGoHome?: () => void;
  onSelectTab?: (tab: SQLEditorTab) => void;
};

/**
 * Horizontal tab bar at the top of the SQL editor. Drag-reorder via
 * @dnd-kit, overflow-x scroll, "+" button to add a new saved query, and
 * right-click context menu delegated to TabContextMenu.
 */
export function TabList({ homeActive, onGoHome, onSelectTab }: Props = {}) {
  const { t } = useTranslation();
  const setShowConnectionPanel = useSQLEditorStore(
    (s) => s.setShowConnectionPanel
  );

  // Zustand's selector subscribes to in-place tab mutations because
  // `updateTab` reassigns / triggers an immer produce on `tabsById`,
  // bumping the slice identity.
  const tabs = useOpenTabList();
  const currentTabId = useSQLEditorTabState((s) => s.currentTabId);
  const isHomeActive = homeActive ?? !currentTabId;

  const scrollRef = useRef<HTMLDivElement>(null);
  const contextMenuRef = useRef<TabContextMenuHandle>(null);

  const [loading, setLoading] = useState(false);
  const [pendingClose, setPendingClose] = useState<PendingClose | null>(null);
  const pendingCloseRef = useRef<PendingClose | null>(null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      pendingCloseRef.current?.resolve(false);
      pendingCloseRef.current = null;
    };
  }, []);

  // Prevent the trackpad / horizontal wheel from triggering browser
  // back/forward navigation when the tab list can't scroll further.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const handler = (e: WheelEvent) => {
      const maxX = el.scrollWidth - el.clientWidth;
      const target = el.scrollLeft + e.deltaX;
      if (target < 0 || target > maxX) {
        e.preventDefault();
      }
    };
    el.addEventListener("wheel", handler, { passive: false });
    return () => el.removeEventListener("wheel", handler);
  }, []);

  const confirmCloseUnsaved = useCallback(
    (tab: SQLEditorTab) =>
      new Promise<boolean>((resolve) => {
        pendingCloseRef.current?.resolve(false);
        const row = Array.from(
          scrollRef.current?.querySelectorAll<HTMLElement>("[data-tab-id]") ??
            []
        ).find((element) => element.dataset.tabId === tab.id);
        const next = {
          tab,
          resolve,
          anchor:
            row?.querySelector<HTMLElement>("[data-tab-close]") ??
            row?.querySelector<HTMLElement>("button") ??
            row ??
            null,
        };
        pendingCloseRef.current = next;
        setPendingClose(next);
      }),
    []
  );

  const removeTab = useCallback(
    async (tab: SQLEditorTab, focusWhenConfirm = false) => {
      if (!mountedRef.current) return false;
      const tabsState = getSQLEditorTabsState();
      if (tab.mode === "SAVED_QUERY" && tab.status !== "CLEAN") {
        if (focusWhenConfirm) {
          tabsState.setCurrentTabId(tab.id);
        }
        const confirmed = await confirmCloseUnsaved(tab);
        if (!confirmed || !mountedRef.current) return false;
      }
      tabsState.closeTab(tab.id);
      return true;
    },
    [confirmCloseUnsaved]
  );

  const handleAddTab = () => {
    if (loading) return;
    setLoading(true);
    try {
      // A blank tab stays local until auto-save sees SQL content.
      const addedTab = getSQLEditorTabsState().addTab();
      onSelectTab?.(addedTab);
      const editor = getSQLEditorEditorState();
      if (
        !homeActive &&
        editor.projectContextReady &&
        isValidProjectName(editor.project)
      ) {
        setShowConnectionPanel(true);
      }
      requestAnimationFrame(() => {
        const el = scrollRef.current;
        if (el) el.scrollTo(el.scrollWidth, 0);
      });
    } finally {
      setLoading(false);
    }
  };

  const handleSelect = (tab: SQLEditorTab) => {
    getSQLEditorTabsState().setCurrentTabId(tab.id);
    onSelectTab?.(tab);
  };

  const handleClose = (tab: SQLEditorTab) => {
    void removeTab(tab);
  };

  const handleContextMenu = (
    tab: SQLEditorTab,
    index: number,
    e: React.MouseEvent
  ) => {
    contextMenuRef.current?.show(tab, index, e);
  };

  // Drag-reorder.
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } })
  );

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const oldIndex = tabs.findIndex((t) => t.id === active.id);
    const newIndex = tabs.findIndex((t) => t.id === over.id);
    if (oldIndex < 0 || newIndex < 0) return;
    const next = [...tabs];
    const [moved] = next.splice(oldIndex, 1);
    next.splice(newIndex, 0, moved);
    // Rewrite the persisted tab order without touching individual tabs.
    getSQLEditorTabsState().setOpenTabListOrder(next.map((tab) => tab.id));
  };

  // Listen for close-tab events from the context menu (batch actions).
  useEffect(() => {
    const unsubscribe = tabListEvents.on(
      "close-tab",
      async ({ data: { tab, index, action } }) => {
        const tabsState = getSQLEditorTabsState();
        const snapshot = tabsState.openTmpTabList
          .map((persisted) => tabsState.tabsById.get(persisted.id))
          .filter((t): t is SQLEditorTab => !!t);
        const max = snapshot.length - 1;
        const remove = async (t: SQLEditorTab) => {
          await removeTab(t, true);
          await new Promise((r) => requestAnimationFrame(r));
        };
        switch (action as CloseTabAction) {
          case "CLOSE":
            await remove(tab);
            return;
          case "CLOSE_OTHERS": {
            for (let i = max; i > index; i--) await remove(snapshot[i]);
            for (let i = index - 1; i >= 0; i--) await remove(snapshot[i]);
            return;
          }
          case "CLOSE_TO_THE_RIGHT": {
            for (let i = max; i > index; i--) await remove(snapshot[i]);
            return;
          }
          case "CLOSE_SAVED": {
            for (let i = max; i >= 0; i--) {
              const t = snapshot[i];
              if (t.status === "CLEAN") await remove(t);
            }
            return;
          }
          case "CLOSE_ALL": {
            for (let i = max; i >= 0; i--) await remove(snapshot[i]);
            return;
          }
        }
      }
    );
    return () => {
      unsubscribe();
    };
  }, [removeTab]);

  return (
    <div
      className={cn(
        "bb-sql-editor-tab-list flex justify-between items-end pt-0.5",
        // pl-2 keeps the first tab off the vertical resize bar to its left.
        "box-border text-control-light text-sm border-b pl-2 pr-2 gap-1"
      )}
    >
      <Tooltip
        content={t("common.home")}
        render={<span className="inline-flex shrink-0" />}
      >
        <Button
          appearance="secondary"
          size="md"
          type="button"
          className={cn(
            "shrink-0 border-t border-x rounded-t-sm rounded-b-none hover:border-control-outline",
            isHomeActive
              ? "border-block-border border-t-primary bg-background text-main hover:bg-background"
              : "bg-control-bg/50 text-control hover:bg-control-bg"
          )}
          aria-label={t("common.home")}
          aria-pressed={isHomeActive}
          onClick={
            onGoHome ?? (() => getSQLEditorTabsState().setCurrentTabId(""))
          }
        >
          <House size={16} />
        </Button>
      </Tooltip>
      <TabScroller
        viewportRef={scrollRef}
        onScroll={() => contextMenuRef.current?.hide()}
        className="flex-1"
      >
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragEnd={handleDragEnd}
        >
          <SortableContext
            items={tabs.map((tab) => tab.id)}
            strategy={horizontalListSortingStrategy}
          >
            <div className="relative flex w-max min-w-full flex-nowrap">
              {tabs.map((tab, index) => (
                <TabItem
                  key={tab.id}
                  tab={tab}
                  index={index}
                  active={isHomeActive ? false : undefined}
                  onSelect={handleSelect}
                  onClose={handleClose}
                  onContextMenu={handleContextMenu}
                />
              ))}
              <div
                data-tab-trailing=""
                className="shrink-0 sticky right-0 bg-background flex items-stretch justify-end"
              >
                <Button
                  appearance="secondary"
                  size="md"
                  type="button"
                  className={cn(
                    "bg-control-bg/50 hover:bg-control-bg",
                    "border-t border-x rounded-t-sm rounded-b-none hover:border-control-outline disabled:opacity-50"
                  )}
                  disabled={loading}
                  onClick={handleAddTab}
                  aria-label={t("common.add")}
                >
                  <Plus className="size-4" strokeWidth={2.5} />
                </Button>
              </div>
            </div>
          </SortableContext>
        </DndContext>
      </TabScroller>

      <TabContextMenu ref={contextMenuRef} />

      <ConfirmationPopover
        key={pendingClose?.tab.id ?? "closed"}
        open={pendingClose !== null}
        anchor={pendingClose?.anchor}
        title={t("sql-editor.hint-tips.confirm-to-close-unsaved-sheet.title")}
        description={t(
          "sql-editor.hint-tips.confirm-to-close-unsaved-sheet.content"
        )}
        confirmLabel={t("sql-editor.close-sheet")}
        onOpenChange={(open) => {
          if (!open && pendingClose) {
            pendingClose.resolve(false);
            pendingCloseRef.current = null;
            setPendingClose(null);
          }
        }}
        onConfirm={() => {
          pendingClose?.resolve(true);
          pendingCloseRef.current = null;
          setPendingClose(null);
        }}
      />
    </div>
  );
}

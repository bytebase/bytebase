import { MoreHorizontal, Star, Users, X } from "lucide-react";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import {
  type SavedQueryFolderNode,
  type SheetViewMode,
  useSheetContext,
} from "@/modules/sql-editor/model/Sheet";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";

// Arborist also handles Enter and Space for the containing tree row.
function handleActionKey(event: React.KeyboardEvent) {
  if (event.key === "Enter" || event.key === " ") event.stopPropagation();
}

type Props = {
  readonly node: SavedQueryFolderNode;
  readonly view: SheetViewMode;
  readonly onSharePanelShow: (
    e: React.MouseEvent,
    node: SavedQueryFolderNode
  ) => void;
  readonly onContextMenuShow: (
    e: React.MouseEvent,
    node: SavedQueryFolderNode
  ) => void;
  readonly onToggleStar: (args: {
    savedQuery: string;
    starred: boolean;
  }) => void;
};

export function TreeNodeSuffix({
  node,
  view,
  onSharePanelShow,
  onContextMenuShow,
  onToggleStar,
}: Props) {
  const { t } = useTranslation();

  const { isSavedQueryCreator } = useSheetContext();

  // `useShallow` is required: this selector builds a fresh object each
  // call, which would fail `useSyncExternalStore`'s `Object.is` snapshot
  // check and spin an infinite render loop. Shallow-comparing the fields
  // keeps the snapshot stable when the saved query's values are unchanged.
  const savedQueryLite = useAppStore(
    useShallow((state) => {
      if (!node.savedQuery) {
        return undefined;
      }
      const sheet = state.getSavedQueryByName(node.savedQuery.name);
      if (!sheet) {
        return undefined;
      }
      return {
        name: sheet.name,
        starred: sheet.starred,
        creator: sheet.creator,
      };
    })
  );
  const savedQueryCreatorTitle = useAppStore((state) =>
    savedQueryLite?.creator
      ? state.getUserByIdentifier(savedQueryLite.creator)?.title
      : undefined
  );
  const getOrFetchUserByIdentifier = useAppStore(
    (state) => state.getOrFetchUserByIdentifier
  );

  useEffect(() => {
    if (!savedQueryLite?.creator || savedQueryCreatorTitle) {
      return;
    }
    void getOrFetchUserByIdentifier({ identifier: savedQueryLite.creator });
  }, [
    getOrFetchUserByIdentifier,
    savedQueryCreatorTitle,
    savedQueryLite?.creator,
  ]);

  const creatorForSheet = (creator: string) => {
    return savedQueryCreatorTitle ?? creator;
  };

  // Draft view: show X button to close the draft tab
  if (view === "draft") {
    if (!node.savedQuery) {
      return null;
    }
    return (
      <IconButton
        icon={X}
        size="xs"
        appearance="secondary"
        aria-label={`${t("sql-editor.close-sheet")}: ${node.label || t("common.untitled")}`}
        onKeyDown={handleActionKey}
        onClick={(e) => {
          e.stopPropagation();
          if (!node.savedQuery?.name) return;
          // Draft nodes use tab.id as savedQuery.name (drafts have no saved query field).
          const tabsState = getSQLEditorTabsState();
          const tab = tabsState.tabsById.get(node.savedQuery.name);
          if (tab && tab.status !== "CLEAN") {
            if (
              !window.confirm(
                t("sql-editor.hint-tips.confirm-to-close-unsaved-sheet.content")
              )
            ) {
              e.currentTarget.focus();
              return;
            }
          }
          tabsState.closeTab(node.savedQuery.name);
        }}
      />
    );
  }

  // Folder node: only show "More" button
  if (!node.savedQuery) {
    if (view === "shared") {
      return null;
    }
    return (
      <Button
        type="button"
        appearance="secondary"
        size="xs"
        className="h-auto shrink-0 p-0 text-control hover:bg-transparent"
        aria-label={t("common.more")}
        data-saved-query-menu
        onKeyDown={handleActionKey}
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          onContextMenuShow(e, node);
        }}
      >
        <MoreHorizontal className="size-4" />
      </Button>
    );
  }

  // SavedQuery node: creator badge (admin view of someone else's query) +
  // star + more
  if (!savedQueryLite) {
    return null;
  }

  return (
    <div className="inline-flex shrink-0 items-center gap-x-1">
      {!isSavedQueryCreator(savedQueryLite) && (
        <Tooltip
          content={
            <div>
              {t("common.creator")}
              {": "}
              {creatorForSheet(savedQueryLite.creator)}
            </div>
          }
        >
          <Users
            className="size-4 text-control-light shrink-0"
            onClick={(e) => {
              e.stopPropagation();
              onSharePanelShow(e, node);
            }}
          />
        </Tooltip>
      )}
      <Star
        className={cn(
          "size-4 shrink-0",
          savedQueryLite.starred ? "text-warning" : "text-control-light"
        )}
        onClick={(e) => {
          e.stopPropagation();
          onToggleStar({
            savedQuery: savedQueryLite.name,
            starred: !savedQueryLite.starred,
          });
        }}
      />
      <Button
        type="button"
        appearance="secondary"
        size="xs"
        className="h-auto shrink-0 p-0 text-control hover:bg-transparent"
        aria-label={t("common.more")}
        data-saved-query-menu
        onKeyDown={handleActionKey}
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          onContextMenuShow(e, node);
        }}
      >
        <MoreHorizontal className="size-4" />
      </Button>
    </div>
  );
}

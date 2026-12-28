/**
 * SheetTree features:
 *  1.  Tree display
 *  2.  Click saved query → open in editor
 *  3.  Click folder → expand/collapse
 *  4.  Multi-select mode (checkbox column)
 *  5.  Drag-and-drop  (wired via react-arborist onMove)
 *  6.  In-place rename
 *  7.  Context menu (right-click)
 *  8.  Star/unstar  (via TreeNodeSuffix)
 *  9.  Contextual deletion and folder organization choices
 * 10.  Highlighted matching label  (HighlightLabelText)
 * 11.  Loading spinner  (Loader2)
 */

import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { Loader2 } from "lucide-react";
import type { CSSProperties, Ref } from "react";
import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import type { MoveHandler, NodeApi } from "react-arborist";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import { savedQueryServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { HighlightLabelText } from "@/components/HighlightLabelText";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import type { TreeDataNode } from "@/components/ui/tree";
import { Tree } from "@/components/ui/tree";
import { countVisibleRows } from "@/components/ui/tree-utils";
import { cn } from "@/lib/utils";
import {
  openSavedQueryByName,
  revealNodes,
  revealSavedQueries,
  type SavedQueryFolderNode,
  type SavedQueryFolderPathUpdate,
  type SheetViewMode,
  useSheetContext,
  useSheetContextByView,
} from "@/modules/sql-editor/model/Sheet";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import {
  GetSavedQueryRequestSchema,
  ListSavedQueriesRequestSchema,
} from "@/types/proto-es/v1/saved_query_service_pb";
import {
  canSearchSavedQueriesInProject,
  isSavedQueryWritableV1,
} from "@/utils";
import { filterNode } from "./filterNode";
import { SharePopoverBody } from "./SharePopoverBody";
import { TreeNodePrefix } from "./TreeNodePrefix";
import { TreeNodeSuffix } from "./TreeNodeSuffix";
import { type DropdownOptionType, useDropdown } from "./useDropdown";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export type SheetTreeHandle = {
  handleMultiDelete: (
    nodes: SavedQueryFolderNode[],
    anchor?: HTMLElement | null
  ) => Promise<void>;
};

type Props = {
  readonly view: SheetViewMode;
  // Multi-select state is only wired on the "my" tree. When the callbacks
  // are absent, the context-menu "Multi-select" action is hidden so
  // shared/draft rows cannot populate the `my` tree's checkedNodes (which
  // feeds Delete + Move-to-folder).
  readonly multiSelectMode?: boolean;
  readonly checkedNodes?: SavedQueryFolderNode[];
  readonly onMultiSelectModeChange?: (next: boolean) => void;
  readonly onCheckedNodesChange?: (nodes: SavedQueryFolderNode[]) => void;
  readonly ref?: Ref<SheetTreeHandle>;
};

// ---------------------------------------------------------------------------
// Dialog types
// ---------------------------------------------------------------------------

type DeleteDialogState =
  | { type: "none" }
  | {
      type: "delete-sheet";
      savedQueryName: string;
    }
  | {
      type: "delete-folders";
      folders: string[];
      savedQueries: string[];
    }
  | {
      type: "multi-delete";
      folders: string[];
      savedQueries: string[];
    }
  | {
      type: "duplicate-folder-name";
      existingLabel: string;
      merge: () => Promise<void>;
    };

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/** Build a flat→tree data structure for the Tree primitive. */
function toTreeData(
  node: SavedQueryFolderNode
): TreeDataNode<SavedQueryFolderNode> {
  return {
    id: node.key,
    data: node,
    children: node.children.map(toTreeData),
  };
}

// Generate unique folder name based on existing children
// Returns "new folder", "new folder2", "new folder3", etc.
function generateNewFolderName(children: SavedQueryFolderNode[]): string {
  const baseName = "new folder";
  const regex = /^new folder(\d+)$/;

  let maxNumber = 0;
  for (let i = children.length - 1; i >= 0; i--) {
    const child = children[i];
    if (child.savedQuery || child.loadMore) {
      continue;
    }
    const match = child.label.match(regex);
    if (match) {
      maxNumber = parseInt(match[1], 10);
      break;
    } else if (child.label === baseName) {
      maxNumber = 1;
      break;
    } else if (child.label < baseName) {
      break;
    }
  }
  return maxNumber === 0 ? baseName : `${baseName}${maxNumber + 1}`;
}

function selectableNodes(node: SavedQueryFolderNode[]): SavedQueryFolderNode[];
function selectableNodes(node: SavedQueryFolderNode): SavedQueryFolderNode[];
function selectableNodes(
  node: SavedQueryFolderNode | SavedQueryFolderNode[]
): SavedQueryFolderNode[] {
  if (Array.isArray(node)) {
    return node.filter((n) => !n.loadMore);
  }
  return revealNodes(node, (n) => (n.loadMore ? undefined : n));
}

function SavedQueryTreeLoadMoreButton({
  label,
  onClick,
}: Readonly<{
  label: string;
  onClick: (e: React.MouseEvent<HTMLButtonElement>) => void;
}>) {
  return (
    <span
      data-testid="load-more-wrapper"
      className="min-w-0 flex-1 truncate text-left"
    >
      <Button
        type="button"
        appearance="secondary"
        size="xs"
        className="tree-label cursor-pointer pb-1 text-xs font-medium text-accent hover:text-main"
        onClick={onClick}
      >
        <span aria-hidden="true">···</span>
        <span>{label}</span>
      </Button>
    </span>
  );
}

function HiddenDropCursor() {
  return null;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function SheetTree({
  view,
  multiSelectMode = false,
  checkedNodes = [],
  onMultiSelectModeChange,
  onCheckedNodesChange,
  ref,
}: Props) {
  const { t } = useTranslation();

  // ---- Stores ---------------------------------------------------------------
  const createSavedQuery = useSQLEditorStore((s) => s.createSavedQuery);

  // ---- Sheet contexts -------------------------------------------------------
  const {
    filter: savedQueryFilter,
    selectedKeys,
    expandedKeys,
    editingNode,
    batchUpdateSavedQueryFolders,
    batchUpdateSavedQueryFolderPaths,
    setExpandedKeys,
    setEditingNode,
  } = useSheetContext();
  const {
    isInitialized,
    isLoading,
    sheetTree,
    fetchSheetList,
    fetchNextPage,
    fetchSavedQueriesByFolder,
    folderContext,
    getFoldersForSavedQuery,
    rebuildTree,
    events,
  } = useSheetContextByView(view);

  const project = useSQLEditorEditorState((s) => s.project);
  const expandedKeysArray = useMemo(
    () => Array.from(expandedKeys ?? []),
    [expandedKeys]
  );

  // ---- Dropdown hook -------------------------------------------------------
  const {
    currentNode: contextMenuNode,
    options: dropdownOptions,
    savedQueryEntity,
    showSharePanel,
    handleContextMenu,
    handleSharePanelShow,
    handleClickOutside: handleContextMenuClickOutside,
  } = useDropdown(
    view,
    savedQueryFilter,
    // Only expose the "Multi-select" entry when the parent wires the
    // multi-select callbacks — i.e. on the `my` tree inside SavedQueryPane.
    !!onMultiSelectModeChange && !!onCheckedNodesChange
  );

  // ---- Menu anchor ----------------------------------------------------------
  // Base UI's popup hover-floating interaction closes the menu on
  // mouseleave UNLESS the open event was a click/mousedown. We therefore
  // open the menu by programmatically `.click()`-ing an invisible 0x0
  // trigger at the target coordinates — Base UI records a real click event
  // and the popup stays open while the cursor moves between rows.
  const [menuAnchorPos, setMenuAnchorPos] = useState({ x: 0, y: 0 });
  const menuTriggerRef = useRef<HTMLButtonElement>(null);
  const actionAnchorRef = useRef<HTMLElement | null>(null);
  const treeContainerRef = useRef<HTMLDivElement>(null);
  const returnToRow = () => {
    const anchor = actionAnchorRef.current;
    return anchor?.isConnected ? anchor : treeContainerRef.current;
  };

  const openMenuAtPoint = useCallback(
    (clientX: number, clientY: number, node: SavedQueryFolderNode) => {
      // flushSync so the trigger is repositioned before the synthetic click
      // fires — otherwise Floating UI anchors against the previous position.
      flushSync(() => {
        setMenuAnchorPos({ x: clientX, y: clientY });
      });
      handleContextMenu(
        {
          preventDefault: () => {},
          stopPropagation: () => {},
        } as React.MouseEvent,
        node
      );
      menuTriggerRef.current?.click();
    },
    [handleContextMenu]
  );

  const openMenuAtElement = useCallback(
    (element: Element, node: SavedQueryFolderNode) => {
      actionAnchorRef.current = element as HTMLElement;
      const rect = element.getBoundingClientRect();
      flushSync(() => {
        setMenuAnchorPos({ x: rect.right, y: rect.bottom });
      });
      handleContextMenu(
        {
          preventDefault: () => {},
          stopPropagation: () => {},
        } as React.MouseEvent,
        node
      );
      menuTriggerRef.current?.click();
    },
    [handleContextMenu]
  );

  const openSharePanelAtElement = useCallback(
    (e: React.MouseEvent, node: SavedQueryFolderNode) => {
      const rect = e.currentTarget.getBoundingClientRect();
      setMenuAnchorPos({ x: rect.right, y: rect.bottom });
      handleSharePanelShow(e, node);
    },
    [handleSharePanelShow]
  );

  // ---- Dialog state --------------------------------------------------------
  const [deleteDialogState, setDeleteDialogState] = useState<DeleteDialogState>(
    { type: "none" }
  );
  const [dialogPending, setDialogPending] = useState(false);
  const [dialogFailed, setDialogFailed] = useState(false);
  const [mergeOutcomeUnknown, setMergeOutcomeUnknown] = useState(false);
  const dialogPendingRef = useRef(false);
  const dialogStateRef = useRef(deleteDialogState);
  dialogStateRef.current = deleteDialogState;
  const completedDeletesRef = useRef(new Set<string>());
  const unknownDeletesRef = useRef(new Set<string>());
  const [unknownDeletes, setUnknownDeletes] = useState<Set<string>>(new Set());
  const refreshDeletedQueriesRef = useRef(false);
  const duplicateRef = useRef<AbortController | null>(null);
  const contextGenerationRef = useRef(0);
  const settleFolderMergeRef = useRef<((cancelled?: boolean) => void) | null>(
    null
  );
  const deleteTargetNames =
    deleteDialogState.type === "delete-sheet"
      ? [deleteDialogState.savedQueryName]
      : deleteDialogState.type === "delete-folders" ||
          deleteDialogState.type === "multi-delete"
        ? deleteDialogState.savedQueries
        : [];
  const deleteRecoveryNames = [
    ...new Set([
      ...deleteTargetNames,
      ...((deleteDialogState.type === "delete-folders" ||
        deleteDialogState.type === "multi-delete") &&
      deleteDialogState.folders.length > 0
        ? unknownDeletes
        : []),
    ]),
  ];
  const needsDeletionVerification = deleteRecoveryNames.some((name) =>
    unknownDeletes.has(name)
  );

  // ---- Input ref for in-place rename ---------------------------------------
  const inputRef = useRef<HTMLInputElement>(null);

  // ---- Auto-fetch on mount + project change --------------------------------
  useEffect(() => {
    // Without discovery access the search and folder calls can only come back
    // denied, so the tree stays empty instead of failing on every mount. The
    // Draft view is local and unaffected -- it never fetches.
    if (!isInitialized && project && canSearchSavedQueriesInProject(project)) {
      void fetchSheetList();
    }
  }, [isInitialized, project, fetchSheetList]);

  // Focus + select-all ONCE when a new node enters editing. `editingNode` is
  // a fresh object on every keystroke (onChange calls setEditingNode),
  // so depending on its identity would re-select on every keypress. Key the
  // effect on the node's stable `.key` instead.
  const editingKey = editingNode?.node.key;
  useEffect(() => {
    if (!editingKey) return;
    const input = document.getElementById(
      `sheet-input-${editingKey}`
    ) as HTMLInputElement | null;
    if (input) {
      input.focus();
      input.select();
    }
  }, [editingKey]);

  // If the tree rebuilds while editing (different views, refetch), re-focus
  // the input. Again keyed on the stable `.key`, not the object identity.
  useEffect(() => {
    if (!editingKey) return;
    const unsub = events.on("on-built", ({ data: { viewMode } }) => {
      if (viewMode !== view) return;
      const input = document.getElementById(
        `sheet-input-${editingKey}`
      ) as HTMLInputElement | null;
      input?.focus();
      input?.select();
    });
    return () => {
      unsub();
    };
  }, [editingKey, events, view]);

  // ---- Tree data -----------------------------------------------------------
  const treeData = useMemo((): TreeDataNode<SavedQueryFolderNode>[] => {
    return [toTreeData(sheetTree)];
  }, [sheetTree]);

  // Row height must match the <Tree rowHeight={...}> prop below.
  const ROW_HEIGHT = 26;

  // primitive's 300px default viewport. Must account for both expand state
  // AND the search filter — when the keyword is active, arborist hides
  // non-matching rows, so the viewport should shrink accordingly.
  const nodeMatches = useCallback(
    (node: SavedQueryFolderNode, term: string): boolean =>
      filterNode(folderContext.rootPath)(term, node),
    [folderContext.rootPath]
  );
  const treeHeight = useMemo(
    () =>
      countVisibleRows(
        sheetTree,
        new Set(expandedKeysArray),
        savedQueryFilter.keyword,
        nodeMatches
      ) * ROW_HEIGHT,
    [sheetTree, expandedKeysArray, savedQueryFilter.keyword, nodeMatches]
  );

  useEffect(() => {
    if (view === "draft" || !isInitialized || isLoading) return;
    const expandedKeySet = new Set(expandedKeysArray);
    for (const node of revealNodes(sheetTree, (node) => node)) {
      if (
        node.savedQuery ||
        node.loadMore ||
        node.key === folderContext.rootPath ||
        !expandedKeySet.has(node.key)
      ) {
        continue;
      }
      void fetchSavedQueriesByFolder(node.key);
    }
  }, [
    expandedKeysArray,
    fetchSavedQueriesByFolder,
    folderContext.rootPath,
    isInitialized,
    isLoading,
    sheetTree,
    view,
  ]);

  // ---- Expand/collapse toggle -----------------------------------------------
  const handleToggleExpand = useCallback(
    (node: SavedQueryFolderNode) => {
      const isOpening = !expandedKeysArray.includes(node.key);
      if (
        isOpening &&
        !node.savedQuery &&
        !node.loadMore &&
        node.key !== folderContext.rootPath
      ) {
        void fetchSavedQueriesByFolder(node.key);
      }
      setExpandedKeys((prev) => {
        const next = new Set(prev);
        if (next.has(node.key)) {
          next.delete(node.key);
        } else {
          next.add(node.key);
        }
        return next;
      });
    },
    [
      expandedKeysArray,
      fetchSavedQueriesByFolder,
      folderContext.rootPath,
      setExpandedKeys,
    ]
  );

  // ---- Helpers: folder/tree operations ------------------------------------

  const findParentNode = useCallback(
    (
      root: SavedQueryFolderNode,
      key: string
    ): SavedQueryFolderNode | undefined => {
      if (root.key === key) return undefined;
      for (const child of root.children) {
        if (child.key === key) return root;
        const result = findParentNode(child, key);
        if (result) return result;
      }
      return undefined;
    },
    []
  );

  const replaceExpandedKeys = useCallback(
    ({ oldKey, newKey }: { oldKey: string; newKey?: string }) => {
      setExpandedKeys((prev) => {
        const newSet = new Set<string>();
        for (const path of prev) {
          if (
            path === oldKey ||
            folderContext.isSubFolder({ parent: oldKey, path, dig: true })
          ) {
            if (newKey) {
              newSet.add(path.replace(oldKey, newKey));
            }
          } else {
            newSet.add(path);
          }
        }
        return newSet;
      });
    },
    [setExpandedKeys, folderContext]
  );

  const updateSavedQueryFolders = useCallback(
    async (
      node: SavedQueryFolderNode,
      oldParentKey: string,
      newParentKey: string
    ) => {
      const savedQueries = revealSavedQueries(
        node,
        (n: SavedQueryFolderNode) => {
          if (n.savedQuery) {
            const newFullPath = n.key.replace(oldParentKey, newParentKey);
            return {
              name: n.savedQuery.name,
              folders: getFoldersForSavedQuery(newFullPath),
            };
          }
          return undefined;
        }
      );
      await batchUpdateSavedQueryFolders(savedQueries);
    },
    [batchUpdateSavedQueryFolders, getFoldersForSavedQuery]
  );

  const collectFolderKeys = useCallback(
    (folderKey: string): string[] => [
      folderKey,
      ...folderContext
        .listSubFolders(folderKey)
        .flatMap((child) => collectFolderKeys(child)),
    ],
    [folderContext]
  );

  const updateFolderFolders = useCallback(
    async (oldKey: string, newKey: string) => {
      const updates = collectFolderKeys(oldKey).map<SavedQueryFolderPathUpdate>(
        (sourceKey) => ({
          sourceFolder: getFoldersForSavedQuery(sourceKey),
          targetFolder: getFoldersForSavedQuery(
            sourceKey === oldKey
              ? newKey
              : sourceKey.replace(`${oldKey}/`, `${newKey}/`)
          ),
        })
      );
      await batchUpdateSavedQueryFolderPaths(view, updates);
    },
    [
      batchUpdateSavedQueryFolderPaths,
      collectFolderKeys,
      getFoldersForSavedQuery,
      view,
    ]
  );

  const moveFoldersToRoot = useCallback(
    async (folders: string[]) => {
      const folderKeys = new Set<string>();
      for (const folder of folders) {
        for (const key of collectFolderKeys(folder)) {
          folderKeys.add(key);
        }
      }
      const updates = [...folderKeys].map<SavedQueryFolderPathUpdate>(
        (key) => ({
          sourceFolder: getFoldersForSavedQuery(key),
          targetFolder: [],
        })
      );
      if (updates.length === 0) return;
      await batchUpdateSavedQueryFolderPaths(view, updates);
    },
    [
      batchUpdateSavedQueryFolderPaths,
      collectFolderKeys,
      getFoldersForSavedQuery,
      view,
    ]
  );

  // ---- Delete helpers -------------------------------------------------------

  const closeDeletedQueryTabs = (savedQueries: string[]) => {
    const tabsState = getSQLEditorTabsState();
    for (const savedQuery of savedQueries) {
      if (!completedDeletesRef.current.has(savedQuery)) continue;
      const tab = Array.from(tabsState.tabsById.values()).find(
        (t) => t.savedQuery === savedQuery
      );
      if (tab) {
        tabsState.closeTab(tab.id);
      }
    }
  };

  const verifySavedQueryDeletes = async (names: string[]) => {
    const generation = contextGenerationRef.current;
    const governanceReads = new Map<string, Promise<Set<string> | undefined>>();
    const statuses = await Promise.all(
      names.map(async (name) => {
        const options = {
          contextValues: createContextValues().set(silentContextKey, true),
        };
        try {
          const current = await savedQueryServiceClientConnect.getSavedQuery(
            create(GetSavedQueryRequestSchema, { name }),
            options
          );
          return current.name === name
            ? ("present" as const)
            : ("unknown" as const);
        } catch {
          // Get hides denied resources as NotFound. Only the governance list
          // can establish absence from the original project without that mask.
          const cached = useAppStore.getState().getSavedQueryByName(name);
          const parent = name.startsWith("projects/")
            ? name.split("/savedQueries/")[0]
            : project;
          if (!parent) return "unknown" as const;
          const filter = cached?.creator
            ? `creator == ${JSON.stringify(cached.creator)}`
            : "";
          const key = JSON.stringify([parent, filter]);
          let read = governanceReads.get(key);
          if (!read) {
            read = (async () => {
              const found = new Set<string>();
              const visited = new Set<string>();
              let pageToken = "";
              do {
                if (
                  generation !== contextGenerationRef.current ||
                  visited.has(pageToken)
                )
                  return undefined;
                visited.add(pageToken);
                const response =
                  await savedQueryServiceClientConnect.listSavedQueries(
                    create(ListSavedQueriesRequestSchema, {
                      parent,
                      filter,
                      pageSize: 1000,
                      pageToken,
                    }),
                    options
                  );
                for (const query of response.savedQueries)
                  found.add(query.name);
                pageToken = response.nextPageToken;
              } while (pageToken);
              return found;
            })().catch(() => undefined);
            governanceReads.set(key, read);
          }
          const found = await read;
          return found
            ? found.has(name)
              ? ("present" as const)
              : ("absent" as const)
            : ("unknown" as const);
        }
      })
    );
    if (generation !== contextGenerationRef.current) return;
    for (const [index, name] of names.entries()) {
      if (statuses[index] === "unknown") unknownDeletesRef.current.add(name);
      else unknownDeletesRef.current.delete(name);
      if (statuses[index] === "absent") {
        completedDeletesRef.current.add(name);
        refreshDeletedQueriesRef.current = true;
      }
    }
    setUnknownDeletes(new Set(unknownDeletesRef.current));
    closeDeletedQueryTabs(names);
    if (refreshDeletedQueriesRef.current) {
      await fetchSheetList();
      if (generation === contextGenerationRef.current)
        refreshDeletedQueriesRef.current = false;
    }
  };

  const doDeleteSavedQueries = async (savedQueries: string[]) => {
    if (savedQueries.some((name) => unknownDeletesRef.current.has(name)))
      throw new Error("Saved query deletion status is unverified");
    const generation = contextGenerationRef.current;
    const pending = [...new Set(savedQueries)].filter(
      (name) => !completedDeletesRef.current.has(name)
    );
    const results = await Promise.allSettled(
      pending.map((name) => useAppStore.getState().deleteSavedQueryByName(name))
    );
    if (generation !== contextGenerationRef.current) return;
    const uncertain: string[] = [];
    for (const [index, name] of pending.entries()) {
      if (results[index].status === "fulfilled")
        completedDeletesRef.current.add(name);
      else {
        unknownDeletesRef.current.add(name);
        uncertain.push(name);
      }
    }
    await verifySavedQueryDeletes(uncertain);
    if (generation !== contextGenerationRef.current) return;
    closeDeletedQueryTabs(savedQueries);
    if (savedQueries.some((name) => !completedDeletesRef.current.has(name)))
      throw new Error("Saved query deletion failed");
  };

  const confirmDeleteSavedQueries = async (names: string[]) => {
    setDialogFailed(false);
    try {
      await doDeleteSavedQueries(names);
    } catch (error) {
      if (names.some((name) => unknownDeletesRef.current.has(name))) {
        return "keep-open" as const;
      }
      throw error;
    }
  };

  const verifyPendingDeletes = async () => {
    if (dialogPendingRef.current) return;
    const generation = contextGenerationRef.current;
    dialogPendingRef.current = true;
    setDialogPending(true);
    try {
      await verifySavedQueryDeletes(
        deleteRecoveryNames.filter((name) =>
          unknownDeletesRef.current.has(name)
        )
      );
      if (generation === contextGenerationRef.current) setDialogFailed(false);
    } catch {
      if (generation === contextGenerationRef.current) setDialogFailed(true);
    } finally {
      if (generation === contextGenerationRef.current) {
        dialogPendingRef.current = false;
        setDialogPending(false);
      }
    }
  };

  // ---- handleRenameNode (debounced via ref) ---------------------------------
  const renameTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const requestFolderMerge = useCallback(
    (
      existingLabel: string,
      merge: () => Promise<void>,
      onCancel?: () => void
    ): Promise<void> => {
      if (
        dialogStateRef.current.type !== "none" ||
        settleFolderMergeRef.current
      )
        return Promise.resolve();

      return new Promise<void>((resolve) => {
        const settle = (cancelled?: boolean) => {
          if (settleFolderMergeRef.current !== settle) return;
          settleFolderMergeRef.current = null;
          if (cancelled) onCancel?.();
          resolve();
        };
        settleFolderMergeRef.current = settle;
        setDeleteDialogState({
          type: "duplicate-folder-name",
          existingLabel,
          merge: async () => {
            await merge();
            settle();
          },
        });
      });
    },
    []
  );

  const execRenameNode = useCallback(async () => {
    const editing = editingNode;
    if (!editing) return;

    const cleanup = () => {
      setTimeout(() => {
        setEditingNode(undefined);
      }, 0);
    };

    // `rawLabel` holds the in-progress edit value. `node.label` is the
    // original (the immer-frozen tree node is never mutated in place).
    const newTitle = editing.rawLabel.trim();
    // Folders can't be renamed to empty (the label IS the folder name and the
    // key segment). SavedQueries can — they fall back to the "Untitled"
    // placeholder in the UI.
    if (!newTitle && !editing.node.savedQuery) {
      // Empty folder name — abort the rename, leave the node untouched.
      cleanup();
      return;
    }

    const parts = editing.node.key.split("/");
    const newKey = [...parts.slice(0, -1), newTitle].join("/");
    if (newKey === editing.node.key) {
      cleanup();
      return;
    }

    if (editing.node.savedQuery) {
      const savedQuery = useAppStore
        .getState()
        .getSavedQueryByName(editing.node.savedQuery.name);
      if (!savedQuery) {
        cleanup();
        return;
      }
      try {
        await useAppStore
          .getState()
          .patchSavedQuery({ ...savedQuery, title: newTitle }, ["title"]);
      } catch (error) {
        // The global middleware ignores NotFound — and a permission denial
        // is masked as NotFound — so surface the failure here or the rename
        // silently never persists.
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.error"),
          description: error instanceof Error ? error.message : String(error),
        });
        cleanup();
        return;
      }
      const tabsState = getSQLEditorTabsState();
      const tab = Array.from(tabsState.tabsById.values()).find(
        (t) => t.savedQuery === savedQuery.name
      );
      if (tab) {
        tabsState.updateTab(tab.id, { title: newTitle });
      }
      cleanup();
    } else {
      // Folder rename — check for duplicate name
      const parentNode = findParentNode(sheetTree, editing.node.key);
      const sameNode = parentNode?.children.find(
        (child) => child.key === newKey
      );

      if (sameNode) {
        const generation = contextGenerationRef.current;
        await requestFolderMerge(
          sameNode.label,
          async () => {
            if (generation !== contextGenerationRef.current) return;
            await updateFolderFolders(editing.node.key, newKey);
            if (generation !== contextGenerationRef.current) return;
            replaceExpandedKeys({ oldKey: editing.node.key, newKey });
            folderContext.moveFolder(editing.node.key, newKey);
            rebuildTree();
            cleanup();
          },
          cleanup
        );
      } else {
        await updateFolderFolders(editing.node.key, newKey);
        replaceExpandedKeys({ oldKey: editing.node.key, newKey });
        folderContext.moveFolder(editing.node.key, newKey);
        rebuildTree();
        cleanup();
      }
    }
  }, [
    editingNode,
    setEditingNode,
    findParentNode,
    requestFolderMerge,
    sheetTree,
    updateFolderFolders,
    replaceExpandedKeys,
    folderContext,
    rebuildTree,
  ]);

  const handleRenameNode = useCallback(() => {
    if (renameTimerRef.current !== null) {
      clearTimeout(renameTimerRef.current);
    }
    renameTimerRef.current = setTimeout(() => {
      void execRenameNode();
    }, 0);
  }, [execRenameNode]);

  const restoreRenameInputSelection = useCallback(
    (selectionStart: number | null, selectionEnd: number | null) => {
      if (selectionStart === null || selectionEnd === null) {
        return;
      }
      window.setTimeout(() => {
        const input = inputRef.current;
        if (!input || document.activeElement !== input) {
          return;
        }
        const start = Math.min(selectionStart, input.value.length);
        const end = Math.min(selectionEnd, input.value.length);
        input.setSelectionRange(start, end);
      }, 0);
    },
    []
  );

  // ---- Click handler -------------------------------------------------------
  const handleNodeClick = useCallback(
    (e: React.MouseEvent, node: SavedQueryFolderNode) => {
      if (editingNode) return;
      if (node.loadMore) {
        void fetchNextPage(node.loadMoreFolderKey);
        return;
      }
      if (node.savedQuery) {
        if (node.savedQuery.type === "savedQuery") {
          void openSavedQueryByName({
            savedQuery: node.savedQuery.name,
            forceNewTab: e.metaKey || e.ctrlKey,
          });
        } else {
          // draft tab
          getSQLEditorTabsState().setCurrentTabId(node.savedQuery.name);
        }
      } else {
        handleToggleExpand(node);
      }
    },
    [editingNode, fetchNextPage, handleToggleExpand]
  );

  // ---- Duplicate sheet -------------------------------------------------------
  const handleDuplicateSheet = useCallback(
    async (savedQueryName: string) => {
      if (duplicateRef.current) return;
      const controller = new AbortController();
      duplicateRef.current = controller;
      try {
        const savedQuery = await useAppStore
          .getState()
          .getOrFetchSavedQueryByName(
            savedQueryName,
            false,
            () => !controller.signal.aborted
          );
        if (!savedQuery || controller.signal.aborted) return;
        const created = await createSavedQuery({
          title: savedQuery.title,
          statement: new TextDecoder().decode(savedQuery.content),
          folders: savedQuery.folder ? savedQuery.folder.split("/") : [],
          database: savedQuery.database,
          signal: controller.signal,
        });
        if (!created || controller.signal.aborted) return;
        useAppStore.getState().notify({
          module: "bytebase",
          style: "INFO",
          title: t("sheet.notifications.duplicate-success"),
        });
      } catch {
        if (!controller.signal.aborted)
          useAppStore.getState().notify({
            module: "bytebase",
            style: "CRITICAL",
            title: t("common.failed"),
          });
      } finally {
        if (duplicateRef.current === controller) duplicateRef.current = null;
      }
    },
    [createSavedQuery, t]
  );

  // ---- handleDeleteFolders -------------------------------------------------
  // Returns a promise that resolves true if deletion happened, false if cancelled.
  const handleDeleteFolders = useCallback(
    (folders: string[], savedQueries: string[]): Promise<boolean> => {
      const generation = contextGenerationRef.current;
      setDialogFailed(false);
      return new Promise<boolean>((resolve) => {
        const cleanFolders = () => {
          for (const folder of folders) {
            folderContext.removeFolder(folder);
          }
        };

        if (savedQueries.length === 0 && unknownDeletesRef.current.size === 0) {
          void moveFoldersToRoot(folders).then(
            () => {
              if (generation !== contextGenerationRef.current) {
                resolve(false);
                return;
              }
              cleanFolders();
              resolve(true);
            },
            () => resolve(false)
          );
          return;
        }

        // Show dialog — resolved via onConfirm/onCancel callbacks
        setDeleteDialogState({
          type: "delete-folders",
          folders,
          savedQueries,
        });

        // The dialog will call resolve via the dialog-specific actions below.
        // We stash resolve in a ref so the dialog buttons can pick it up.
        deleteFoldersResolveRef.current = {
          resolve,
          cleanFolders,
          savedQueries,
        };
      });
    },
    [folderContext, moveFoldersToRoot]
  );

  // Ref to hold the pending promise resolve for delete-folders dialog
  const deleteFoldersResolveRef = useRef<{
    resolve: (v: boolean) => void;
    cleanFolders: () => void;
    savedQueries: string[];
  } | null>(null);

  // ---- handleMultiDelete (exposed via ref) ---------------------------------
  const handleMultiDelete = useCallback(
    (
      nodes: SavedQueryFolderNode[],
      anchor?: HTMLElement | null
    ): Promise<void> => {
      if (multiDeleteResolveRef.current) return Promise.resolve();
      actionAnchorRef.current =
        anchor ??
        (document.activeElement instanceof HTMLElement
          ? document.activeElement
          : null);
      const folders: string[] = [];
      const savedQueries: string[] = [];
      for (const node of nodes) {
        if (node.loadMore) {
          continue;
        }
        if (node.savedQuery) {
          savedQueries.push(node.savedQuery.name);
          continue;
        }
        if (node.key === folderContext.rootPath) {
          continue;
        }
        if (
          folders.length > 0 &&
          folderContext.isSubFolder({
            parent: folders[folders.length - 1],
            path: node.key,
            dig: true,
          })
        ) {
          continue;
        }
        folders.push(node.key);
      }
      if (folders.length === 0 && savedQueries.length === 0) {
        return Promise.resolve();
      }
      // The selection includes loaded descendants only. Unselected queries
      // must be preserved by the server-side folder move before removal.
      return new Promise<void>((resolve) => {
        multiDeleteResolveRef.current = resolve;
        setDeleteDialogState({ type: "multi-delete", folders, savedQueries });
      });
    },
    [folderContext]
  );

  // Ref to hold the pending promise resolve for the multi-delete dialog.
  const multiDeleteResolveRef = useRef<(() => void) | null>(null);

  const cancelDialog = useCallback(() => {
    if (dialogPendingRef.current) return;
    settleFolderMergeRef.current?.(true);
    deleteFoldersResolveRef.current?.resolve(false);
    deleteFoldersResolveRef.current = null;
    multiDeleteResolveRef.current?.();
    multiDeleteResolveRef.current = null;
    setDeleteDialogState({ type: "none" });
    setDialogFailed(false);
    setMergeOutcomeUnknown(false);
  }, []);

  useEffect(() => {
    completedDeletesRef.current.clear();
    unknownDeletesRef.current.clear();
    setUnknownDeletes(new Set());
    refreshDeletedQueriesRef.current = false;
    setDeleteDialogState({ type: "none" });
    setDialogPending(false);
    setDialogFailed(false);
    setMergeOutcomeUnknown(false);
    dialogPendingRef.current = false;
    return () => {
      contextGenerationRef.current++;
      duplicateRef.current?.abort();
      duplicateRef.current = null;
      settleFolderMergeRef.current?.();
      deleteFoldersResolveRef.current?.resolve(false);
      deleteFoldersResolveRef.current = null;
      multiDeleteResolveRef.current?.();
      multiDeleteResolveRef.current = null;
    };
  }, [project, view]);

  const runDialogAction = async (action: () => Promise<void>) => {
    if (dialogPendingRef.current || mergeOutcomeUnknown) return;
    const generation = contextGenerationRef.current;
    dialogPendingRef.current = true;
    setDialogPending(true);
    setDialogFailed(false);
    try {
      await action();
      if (generation !== contextGenerationRef.current) return;
      setDeleteDialogState({ type: "none" });
    } catch (error) {
      if (generation === contextGenerationRef.current) {
        setDialogFailed(true);
        if (dialogStateRef.current.type === "duplicate-folder-name") {
          const rejected =
            error instanceof ConnectError &&
            [
              Code.InvalidArgument,
              Code.PermissionDenied,
              Code.Unauthenticated,
              Code.FailedPrecondition,
            ].includes(error.code);
          if (!rejected) setMergeOutcomeUnknown(true);
        }
      }
    } finally {
      if (generation === contextGenerationRef.current) {
        dialogPendingRef.current = false;
        setDialogPending(false);
      }
    }
  };

  // Expose handleMultiDelete via an imperative ref so SavedQueryPane can call it
  useImperativeHandle(ref, () => ({ handleMultiDelete }), [handleMultiDelete]);

  // ---- Context menu select handler -----------------------------------------
  const handleContextMenuSelect = useCallback(
    async (key: DropdownOptionType) => {
      if (!contextMenuNode) return;

      switch (key) {
        case "share":
          // Open the share popover anchored at the current menu position.
          handleSharePanelShow(
            {
              preventDefault: () => {},
              stopPropagation: () => {},
            } as React.MouseEvent,
            contextMenuNode
          );
          break;
        case "rename":
          setEditingNode({
            node: contextMenuNode,
            rawLabel: contextMenuNode.label,
          });
          // Focus happens via useEffect above
          break;
        case "delete":
          setDialogFailed(false);
          if (contextMenuNode.savedQuery) {
            setDeleteDialogState({
              type: "delete-sheet",
              savedQueryName: contextMenuNode.savedQuery.name,
            });
          } else {
            const savedQueries = revealSavedQueries(
              contextMenuNode,
              (n) => n.savedQuery?.name
            );
            void handleDeleteFolders([contextMenuNode.key], savedQueries);
          }
          break;
        case "duplicate":
          if (contextMenuNode.savedQuery) {
            await handleDuplicateSheet(contextMenuNode.savedQuery.name);
          }
          break;
        case "add-folder": {
          setExpandedKeys((prev) => {
            const next = new Set(prev);
            next.add(contextMenuNode.key);
            return next;
          });
          const label = generateNewFolderName(contextMenuNode.children ?? []);
          const newPath = folderContext.addFolder(
            `${contextMenuNode.key}/${label}`
          );
          setEditingNode({
            node: {
              key: newPath,
              editable: true,
              label,
              children: [],
            },
            rawLabel: label,
          });
          break;
        }
        case "add-saved-query":
          await createSavedQuery({
            folders: getFoldersForSavedQuery(contextMenuNode.key),
          });
          break;
        case "multi-select":
          // Guarded — the menu item is only surfaced when the callbacks exist
          // (the "my" tree); the optional-chaining is a belt-and-braces safety.
          onMultiSelectModeChange?.(true);
          onCheckedNodesChange?.(selectableNodes(contextMenuNode));
          break;
        default:
          break;
      }

      // NOTE: don't reset useDropdown state (currentNode/showSharePanel) here.
      // The "share" case just set showSharePanel=true; wiping it would close
      // the popover before it opens. Cleanup happens when the follow-up
      // surface (share popover, delete dialog, etc.) closes.
    },
    [
      contextMenuNode,
      setEditingNode,
      setExpandedKeys,
      folderContext,
      getFoldersForSavedQuery,
      createSavedQuery,
      handleDeleteFolders,
      handleDuplicateSheet,
      handleSharePanelShow,
      onMultiSelectModeChange,
      onCheckedNodesChange,
    ]
  );

  // ---- handleSavedQueryToggleStar (debounced) --------------------------------
  const starTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const handleSavedQueryToggleStar = useCallback(
    ({ savedQuery, starred }: { savedQuery: string; starred: boolean }) => {
      if (starTimerRef.current !== null) {
        clearTimeout(starTimerRef.current);
      }
      starTimerRef.current = setTimeout(() => {
        void useAppStore.getState().updateSavedQueryStar(savedQuery, starred);
      }, 300);
    },
    []
  );

  // ---- handleMove (DnD via react-arborist) ---------------------------------
  // react-arborist provides the destination parentNode (always a folder —
  // arborist resolves drop-on-leaf to its parent) and an array of dragged
  // nodes. Only single-drag is supported.
  const handleMove: MoveHandler<TreeDataNode<SavedQueryFolderNode>> =
    useCallback(
      async ({ dragNodes, parentNode: arboristParent }) => {
        // Resolve the destination folder node
        const candidate = arboristParent?.data.data ?? sheetTree;
        const parentFolderNode = candidate.savedQuery
          ? findParentNode(sheetTree, candidate.key)
          : candidate;
        if (!parentFolderNode || parentFolderNode.loadMore) return;

        // Only handle single drag
        const draggedTreeNode = dragNodes[0] as
          | NodeApi<TreeDataNode<SavedQueryFolderNode>>
          | undefined;
        if (!draggedTreeNode) return;

        const draggedNode = draggedTreeNode.data.data;
        if (draggedNode.loadMore) return;
        const oldParentNode = findParentNode(sheetTree, draggedNode.key);
        if (!oldParentNode) return;

        // No-op if parent folder didn't change
        if (oldParentNode.key === parentFolderNode.key) return;

        const nodeId = draggedNode.key.split("/").slice(-1)[0];
        const newKey = folderContext.ensureFolderPath(
          `${parentFolderNode.key}/${nodeId}`
        );

        const generation = contextGenerationRef.current;
        const shouldCloseOldParent =
          !draggedNode.savedQuery && oldParentNode.children.length === 1;

        const move = async () => {
          if (generation !== contextGenerationRef.current) return;
          if (draggedNode.savedQuery) {
            await updateSavedQueryFolders(
              draggedNode,
              oldParentNode.key,
              parentFolderNode.key
            );
          } else {
            await updateFolderFolders(draggedNode.key, newKey);
          }
          if (generation !== contextGenerationRef.current) return;

          if (!draggedNode.savedQuery) {
            folderContext.moveFolder(draggedNode.key, newKey);
            rebuildTree();
          }

          setTimeout(() => {
            if (generation !== contextGenerationRef.current) return;
            replaceExpandedKeys({ oldKey: draggedNode.key, newKey });
            setExpandedKeys((prev) => new Set(prev).add(parentFolderNode.key));
            if (shouldCloseOldParent) {
              replaceExpandedKeys({ oldKey: oldParentNode.key });
            }
          }, 0);
        };

        const collision = parentFolderNode.children.find(
          (child) => child.key === newKey
        );
        if (collision) await requestFolderMerge(collision.label, move);
        else await move();
      },
      [
        sheetTree,
        findParentNode,
        folderContext,
        requestFolderMerge,
        updateSavedQueryFolders,
        updateFolderFolders,
        rebuildTree,
        replaceExpandedKeys,
        setExpandedKeys,
      ]
    );

  // ---- Search match for Tree primitive ------------------------------------
  const searchMatch = useCallback(
    (node: TreeDataNode<SavedQueryFolderNode>, term: string): boolean => {
      const pred = filterNode(folderContext.rootPath);
      return pred(term, node.data);
    },
    [folderContext.rootPath]
  );

  // ---- renderNode ----------------------------------------------------------
  const renderNode = useCallback(
    ({
      node,
      style,
      dragHandle,
    }: {
      node: {
        id: string;
        data: TreeDataNode<SavedQueryFolderNode>;
        isSelected: boolean;
        isOpen?: boolean;
        willReceiveDrop?: boolean;
      };
      style: React.CSSProperties;
      dragHandle?: (el: HTMLDivElement | null) => void;
    }) => {
      const folderNode = node.data.data;
      const isSelected = selectedKeys.includes(node.id);
      const isOpen =
        expandedKeysArray.includes(node.id) || node.isOpen === true;
      const isEditing =
        !!editingNode && editingNode.node.key === folderNode.key;
      const isChecked = checkedNodes.some((n) => n.key === folderNode.key);
      const isDropTargetFolder =
        !folderNode.savedQuery &&
        !folderNode.loadMore &&
        !!node.willReceiveDrop;

      // react-arborist injects `paddingLeft: level * indent` via `style`,
      // which overrides `className`'s `px-2` padding-left. Merge indent with
      // a horizontal gutter so the left edge gets matched padding.
      const ROW_GUTTER_X = 8;
      const indentPadding =
        typeof style.paddingLeft === "number" ? style.paddingLeft : 0;
      const rowStyle: CSSProperties = {
        ...style,
        paddingLeft: indentPadding + ROW_GUTTER_X,
        paddingRight: ROW_GUTTER_X,
        width: "100%",
        maxWidth: "100%",
        boxSizing: "border-box",
      };
      return (
        <div
          key={folderNode.key}
          ref={folderNode.loadMore ? undefined : dragHandle}
          style={rowStyle}
          data-item-key={folderNode.key}
          className={cn(
            "flex min-w-0 max-w-full items-center gap-x-1 text-sm cursor-pointer select-none",
            isEditing ? "overflow-visible py-0" : "overflow-hidden py-0.5",
            // Align with the connection-panel database tree: subtle neutral
            // hover, accent-tinted selection (was a too-light gray fill).
            "hover:bg-control-bg/70 rounded-xs",
            isSelected && "bg-accent/10",
            isDropTargetFolder && "bg-accent/15 ring-1 ring-accent/40"
          )}
          onClick={(e) => {
            // Only handle clicks on text/prefix area, not suffix
            const target = e.target as Element;
            const inText = target.closest(".tree-label");
            const inPrefix = target.closest(".tree-prefix");
            if (!inText && !inPrefix) return;
            handleNodeClick(e, folderNode);
          }}
          onContextMenu={(e) => {
            e.preventDefault();
            e.stopPropagation();
            if (
              view === "draft" ||
              folderNode.loadMore ||
              (view === "shared" && !folderNode.savedQuery)
            ) {
              return;
            }
            actionAnchorRef.current =
              e.currentTarget.querySelector<HTMLElement>(
                "[data-saved-query-menu]"
              ) ?? e.currentTarget;
            openMenuAtPoint(e.clientX, e.clientY, folderNode);
          }}
        >
          {/* Multi-select checkbox */}
          {multiSelectMode && !folderNode.loadMore && (
            <Checkbox
              checked={isChecked}
              className="shrink-0 cursor-pointer"
              onClick={(e) => e.stopPropagation()}
              onCheckedChange={(checked) => {
                // Checking a folder recursively includes all descendants so
                // users don't have to tick each child individually.
                const affected = folderNode.savedQuery
                  ? [folderNode]
                  : selectableNodes(folderNode);
                if (checked) {
                  const existing = new Set(checkedNodes.map((n) => n.key));
                  onCheckedNodesChange?.([
                    ...checkedNodes,
                    ...affected.filter((n) => !existing.has(n.key)),
                  ]);
                } else {
                  const affectedKeys = new Set(affected.map((n) => n.key));
                  onCheckedNodesChange?.(
                    checkedNodes.filter((n) => !affectedKeys.has(n.key))
                  );
                }
              }}
            />
          )}

          {/* Prefix icon */}
          {!folderNode.loadMore && (
            <span className="tree-prefix shrink-0">
              <TreeNodePrefix
                node={folderNode}
                isOpen={isOpen}
                rootPath={folderContext.rootPath}
                view={view}
              />
            </span>
          )}

          {folderNode.loadMore ? (
            <SavedQueryTreeLoadMoreButton
              label={folderNode.label}
              onClick={(e) => {
                e.stopPropagation();
                void fetchNextPage(folderNode.loadMoreFolderKey);
              }}
            />
          ) : (
            <span
              className={cn(
                "tree-label min-w-0 flex-1",
                isEditing ? "overflow-visible" : "overflow-hidden"
              )}
            >
              {isEditing ? (
                <Input
                  ref={inputRef}
                  id={`sheet-input-${folderNode.key}`}
                  size="sm"
                  // Bind to the editable `rawLabel`, NOT `node.label`. The
                  // editingNode lives in the immer-backed sheet-context
                  // store and is frozen — mutating `node.label` silently
                  // no-ops, which froze the input (could not type).
                  value={editingNode.rawLabel}
                  className="h-6 w-full min-w-0 py-0 text-sm px-1!"
                  autoFocus
                  onBlur={() => handleRenameNode()}
                  onKeyDown={(e) => {
                    // react-arborist's container intercepts Space (toggles node)
                    // and other keys for tree navigation; stop propagation so
                    // typing inside the rename input is unaffected.
                    e.stopPropagation();
                    if (e.key === "Enter") {
                      e.preventDefault();
                      handleRenameNode();
                    }
                  }}
                  onChange={(e) => {
                    const val = e.target.value;
                    const { selectionStart, selectionEnd } = e.currentTarget;
                    if (!editingNode) return;
                    if (!editingNode.node.savedQuery) {
                      // folder names cannot contain "/" or "."
                      if (val.includes("/") || val.includes(".")) return;
                    }
                    setEditingNode({ ...editingNode, rawLabel: val });
                    restoreRenameInputSelection(selectionStart, selectionEnd);
                  }}
                  onClick={(e) => e.stopPropagation()}
                />
              ) : (
                <>
                  {folderNode.savedQuery && !folderNode.label ? (
                    // Untitled saved query — render a placeholder. We don't
                    // pipe this through HighlightLabelText since there's
                    // nothing to highlight and the muted italic styling
                    // signals "empty title".
                    <span className="truncate block text-control-placeholder italic">
                      {t("common.untitled")}
                    </span>
                  ) : (
                    <HighlightLabelText
                      text={folderNode.label}
                      keyword={savedQueryFilter.keyword}
                      className="truncate block"
                    />
                  )}
                </>
              )}
            </span>
          )}

          {/* Suffix (star, visibility badge, more) */}
          {!isEditing && !folderNode.loadMore && (
            <TreeNodeSuffix
              node={folderNode}
              view={view}
              onSharePanelShow={openSharePanelAtElement}
              onContextMenuShow={(e, n) =>
                openMenuAtElement(e.currentTarget, n)
              }
              onToggleStar={handleSavedQueryToggleStar}
            />
          )}
        </div>
      );
    },
    [
      selectedKeys,
      expandedKeysArray,
      editingNode,
      setEditingNode,
      checkedNodes,
      multiSelectMode,
      savedQueryFilter,
      view,
      folderContext,
      handleNodeClick,
      handleRenameNode,
      restoreRenameInputSelection,
      handleSavedQueryToggleStar,
      openMenuAtPoint,
      openMenuAtElement,
      openSharePanelAtElement,
      t,
      onCheckedNodesChange,
    ]
  );

  // ---- Loading spinner -----------------------------------------------------
  if (isLoading && !isInitialized) {
    return (
      <div className="flex items-center justify-center p-4">
        <Loader2 className="size-4 animate-spin text-control-light" />
      </div>
    );
  }

  // ---- Delete sheet dialog -------------------------------------------------
  const renderDeletionRecovery = () =>
    needsDeletionVerification ? (
      <Alert
        variant="warning"
        actions={
          <AlertActions>
            <Button
              appearance="outline"
              size="sm"
              className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
              disabled={dialogPending}
              onClick={() => void verifyPendingDeletes()}
            >
              {t("common.verify")}
            </Button>
          </AlertActions>
        }
      >
        {t("sheet.hint-tips.delete-status-unverified")}
      </Alert>
    ) : dialogFailed ? (
      <Alert variant="error">{t("common.failed")}</Alert>
    ) : null;

  const renderDeleteSheetDialog = () => {
    const isOpen = deleteDialogState.type === "delete-sheet";
    const name =
      deleteDialogState.type === "delete-sheet"
        ? deleteDialogState.savedQueryName
        : "";
    return (
      <ConfirmationPopover
        key={`${project}/${view}/${name}`}
        open={isOpen}
        anchor={actionAnchorRef.current ?? menuTriggerRef}
        finalFocus={returnToRow}
        onOpenChange={(open) => {
          if (!open) cancelDialog();
        }}
        title={t("sheet.hint-tips.delete-saved-query-title", {
          name:
            useAppStore.getState().getSavedQueryByName(name)?.title ||
            t("common.untitled"),
        })}
        confirmLabel={t("common.delete")}
        disabled={dialogPending || needsDeletionVerification}
        onConfirm={() => confirmDeleteSavedQueries([name])}
      >
        {renderDeletionRecovery()}
      </ConfirmationPopover>
    );
  };

  // ---- Delete folders dialog -----------------------------------------------
  const renderDeleteFoldersDialog = () => {
    const isOpen = deleteDialogState.type === "delete-folders";
    return (
      <Dialog
        open={isOpen}
        onOpenChange={(open) => {
          if (!open) cancelDialog();
        }}
      >
        <DialogContent className="flex max-w-xl flex-col gap-4">
          <div>
            <DialogTitle>
              {t("sheet.hint-tips.non-empty-folder-title")}
            </DialogTitle>
            <DialogDescription>
              {t("sheet.hint-tips.non-empty-folder-loaded-content", {
                count:
                  deleteDialogState.type === "delete-folders"
                    ? deleteDialogState.savedQueries.length
                    : 0,
              })}
            </DialogDescription>
          </div>
          {renderDeletionRecovery()}
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              appearance="outline"
              size="sm"
              disabled={dialogPending}
              onClick={cancelDialog}
            >
              {t("common.cancel")}
            </Button>
            <Button
              appearance="outline"
              size="sm"
              disabled={dialogPending || needsDeletionVerification}
              onClick={() =>
                void runDialogAction(async () => {
                  if (deleteDialogState.type !== "delete-folders") return;
                  const { folders } = deleteDialogState;
                  const pending = deleteFoldersResolveRef.current;
                  await moveFoldersToRoot(folders);
                  if (pending !== deleteFoldersResolveRef.current) return;
                  pending?.cleanFolders();
                  pending?.resolve(true);
                  deleteFoldersResolveRef.current = null;
                })
              }
            >
              {t("sheet.hint-tips.move-to-root-folder")}
            </Button>
            <Button
              variant="destructive"
              size="sm"
              disabled={dialogPending || needsDeletionVerification}
              onClick={() =>
                void runDialogAction(async () => {
                  if (deleteDialogState.type !== "delete-folders") return;
                  const { folders, savedQueries } = deleteDialogState;
                  const pending = deleteFoldersResolveRef.current;
                  await doDeleteSavedQueries(savedQueries);
                  if (pending !== deleteFoldersResolveRef.current) return;
                  await moveFoldersToRoot(folders);
                  if (pending !== deleteFoldersResolveRef.current) return;
                  pending?.cleanFolders();
                  pending?.resolve(true);
                  deleteFoldersResolveRef.current = null;
                })
              }
            >
              {t("sheet.hint-tips.delete-loaded-sheets", {
                count:
                  deleteDialogState.type === "delete-folders"
                    ? deleteDialogState.savedQueries.length
                    : 0,
              })}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    );
  };

  // ---- Multi-delete dialog -------------------------------------------------
  const renderMultiDeleteDialog = () => {
    const isOpen = deleteDialogState.type === "multi-delete";
    return (
      <ConfirmationPopover
        key={`${project}/${view}/selection`}
        open={isOpen}
        anchor={actionAnchorRef.current ?? menuTriggerRef}
        finalFocus={returnToRow}
        onOpenChange={(open) => {
          if (!open) cancelDialog();
        }}
        title={t("sheet.hint-tips.confirm-multi-delete-title")}
        description={t("sheet.hint-tips.confirm-multi-delete-scope", {
          count:
            deleteDialogState.type === "multi-delete"
              ? deleteDialogState.savedQueries.length
              : 0,
          folderCount:
            deleteDialogState.type === "multi-delete"
              ? deleteDialogState.folders.length
              : 0,
        })}
        confirmLabel={t("common.delete")}
        disabled={dialogPending || needsDeletionVerification}
        onConfirm={async () => {
          if (deleteDialogState.type !== "multi-delete") return false;
          const { folders, savedQueries } = deleteDialogState;
          const resolve = multiDeleteResolveRef.current;
          const result = await confirmDeleteSavedQueries(savedQueries);
          if (result === "keep-open") return result;
          if (resolve !== multiDeleteResolveRef.current) return false;
          await moveFoldersToRoot(folders);
          if (resolve !== multiDeleteResolveRef.current) return false;
          for (const folder of folders) folderContext.removeFolder(folder);
          onMultiSelectModeChange?.(false);
          multiDeleteResolveRef.current?.();
          multiDeleteResolveRef.current = null;
        }}
      >
        {renderDeletionRecovery()}
      </ConfirmationPopover>
    );
  };

  // ---- Duplicate folder name dialog ----------------------------------------
  const renderDuplicateFolderDialog = () => {
    const isOpen = deleteDialogState.type === "duplicate-folder-name";
    const existingLabel =
      deleteDialogState.type === "duplicate-folder-name"
        ? deleteDialogState.existingLabel
        : "";
    return (
      <Dialog
        open={isOpen}
        onOpenChange={(open) => {
          if (!open) cancelDialog();
        }}
      >
        <DialogContent
          className="flex max-w-xl flex-col gap-4"
          aria-busy={dialogPending}
        >
          <div>
            <DialogTitle>
              {t("sheet.hint-tips.duplicate-folder-name-title")}
            </DialogTitle>
            <DialogDescription>
              {t("sheet.hint-tips.duplicate-folder-name-content", {
                folder: existingLabel,
              })}
            </DialogDescription>
          </div>
          {dialogFailed && (
            <Alert variant={mergeOutcomeUnknown ? "warning" : "error"}>
              {t(
                mergeOutcomeUnknown
                  ? "common.action-outcome-unknown"
                  : "common.failed"
              )}
            </Alert>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              appearance="outline"
              size="sm"
              disabled={dialogPending}
              onClick={cancelDialog}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={dialogPending || mergeOutcomeUnknown}
              onClick={() =>
                void runDialogAction(async () => {
                  if (deleteDialogState.type !== "duplicate-folder-name")
                    return;
                  await deleteDialogState.merge();
                })
              }
            >
              {t("common.merge")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    );
  };

  // ---- Main render ---------------------------------------------------------
  return (
    <div
      data-testid="saved-query-tree"
      ref={treeContainerRef}
      tabIndex={-1}
      className="relative flex min-w-0 max-w-full flex-col items-stretch gap-y-1 overflow-x-clip"
    >
      <Tree<SavedQueryFolderNode>
        data={treeData}
        renderNode={renderNode}
        selectedIds={selectedKeys}
        expandedIds={expandedKeysArray}
        searchTerm={savedQueryFilter.keyword}
        searchMatch={searchMatch}
        height={treeHeight}
        rowHeight={ROW_HEIGHT}
        indent={12}
        renderCursor={HiddenDropCursor}
        className={cn(
          "min-w-0 max-w-full !overflow-x-clip !overflow-y-visible text-sm [&_[role=treeitem]]:!min-w-0 [&_[role=treeitem]]:!max-w-full",
          editingNode
            ? "[&_[role=treeitem]]:overflow-visible"
            : "[&_[role=treeitem]]:overflow-hidden"
        )}
        onMove={handleMove}
        // Dragging re-files, which is UpdateSavedQuery's folder field, so a
        // Shared-tree saved query is draggable exactly when the caller can
        // update it — the predicate that gates rename. Folders stay pinned
        // outside the my tree: MoveMySavedQueries rewrites only the caller's
        // own rows, so dragging a shared folder would move nothing.
        disableDrag={
          view === "draft" || !!editingNode || multiSelectMode
            ? true
            : ({ data }) => {
                if (data.loadMore) return true;
                if (view === "my") return false;
                if (!data.savedQuery) return true;
                const entity = useAppStore
                  .getState()
                  .getSavedQueryByName(data.savedQuery.name);
                return !entity || !isSavedQueryWritableV1(entity);
              }
        }
        disableDrop={
          view === "draft" || !!editingNode || multiSelectMode
            ? true
            : ({ parentNode: p, dragNodes }) =>
                !!p?.data.data.savedQuery ||
                !!p?.data.data.loadMore ||
                dragNodes.some((node) => !!node.data.data.loadMore)
        }
      />

      {/* Share popover — anchored at the same coordinates as the context
          menu (the row's More button or the cursor). Opens when the user
          selects "Share" from the context menu or clicks the Users badge. */}
      <Popover
        open={showSharePanel && !!savedQueryEntity}
        onOpenChange={(next) => {
          if (!next) handleContextMenuClickOutside();
        }}
      >
        <PopoverTrigger
          nativeButton={false}
          render={
            <div
              aria-hidden
              style={{
                position: "fixed",
                top: menuAnchorPos.y,
                left: menuAnchorPos.x,
                width: 0,
                height: 0,
                pointerEvents: "none",
              }}
            />
          }
        />
        <PopoverContent align="start" sideOffset={4}>
          {savedQueryEntity && (
            <SharePopoverBody savedQuery={savedQueryEntity} />
          )}
        </PopoverContent>
      </Popover>

      {/* Shared row context menu. The trigger is an invisible 0x0 div whose
          position we update + .click() programmatically so Base UI records a
          real click-type open event (otherwise its hover-floating interaction
          closes the popup when the cursor leaves). Base UI auto-closes the
          menu on item press or outside press. */}
      <DropdownMenu>
        <DropdownMenuTrigger
          ref={menuTriggerRef}
          aria-hidden
          tabIndex={-1}
          style={{
            position: "fixed",
            top: menuAnchorPos.y,
            left: menuAnchorPos.x,
            width: 0,
            height: 0,
            pointerEvents: "none",
            opacity: 0,
          }}
        />
        <DropdownMenuContent
          align="start"
          sideOffset={4}
          positionMethod="fixed"
          finalFocus={() =>
            dialogStateRef.current.type === "none" &&
            !editingNode &&
            !showSharePanel
              ? returnToRow()
              : false
          }
        >
          {dropdownOptions.map((item, idx) => {
            if (item.type === "separator") {
              return <DropdownMenuSeparator key={`sep-${idx}`} />;
            }
            return (
              <DropdownMenuItem
                key={item.key}
                onClick={() => {
                  void handleContextMenuSelect(item.key);
                }}
              >
                {item.label}
              </DropdownMenuItem>
            );
          })}
        </DropdownMenuContent>
      </DropdownMenu>

      {/* Dialogs */}
      {renderDeleteSheetDialog()}
      {renderDeleteFoldersDialog()}
      {renderMultiDeleteDialog()}
      {renderDuplicateFolderDialog()}
    </div>
  );
}

import { Loader2 } from "lucide-react";
import {
  forwardRef,
  useCallback,
  useImperativeHandle,
  useMemo,
  useState,
} from "react";
import {
  Panel,
  Group as PanelGroup,
  Separator as PanelResizeHandle,
} from "react-resizable-panels";
import { AsideTree } from "./Aside/AsideTree";
import { SchemaEditorProvider } from "./context";
import { EditorPanel } from "./EditorPanel";
import { resizeHandleClass } from "./resize";
import type {
  RebuildMetadataEditReset,
  SchemaEditorContextValue,
  SchemaEditorHandle,
  SchemaEditorProps,
} from "./types";
import { useAlgorithm } from "./useAlgorithm";
import { useEditStatus } from "./useEditStatus";
import { useTabs } from "./useTabs";

export const SchemaEditorLite = forwardRef<
  SchemaEditorHandle,
  SchemaEditorProps
>(function SchemaEditorLite(props, ref) {
  const { targets: targetsProp, loading = false } = props;

  const targets = useMemo(() => targetsProp ?? [], [targetsProp]);
  const ready = targets.length > 0;
  const combinedLoading = loading || !ready;

  // Tree rebuild trigger — version bumps cause AsideTree to re-derive tree data
  const [treeBuildVersion, setTreeBuildVersion] = useState(0);
  const rebuildTree = useCallback(() => {
    setTreeBuildVersion((v) => v + 1);
  }, []);

  // Sub-hooks
  const tabs = useTabs();
  const editStatus = useEditStatus();

  // Algorithm layer
  const algorithmCallbacks = useMemo(
    () => ({
      clearTabs: tabs.clearTabs,
      rebuildTree,
    }),
    [tabs.clearTabs, rebuildTree]
  );
  const { rebuildMetadataEdit, applyMetadataEdit } = useAlgorithm(
    editStatus,
    algorithmCallbacks
  );

  // Rebuild edit status callback
  const rebuildEditStatusCallback = useCallback(
    (resets: RebuildMetadataEditReset[]) => {
      if (ready) {
        targets.forEach((target) => {
          rebuildMetadataEdit(target, resets);
        });
      }
    },
    [ready, targets, rebuildMetadataEdit]
  );

  // Compose context value
  const contextValue = useMemo<SchemaEditorContextValue>(
    () => ({
      targets,
      treeBuildVersion,
      tabs,
      editStatus,
      rebuildTree,
      rebuildEditStatus: rebuildEditStatusCallback,
    }),
    [
      targets,
      treeBuildVersion,
      tabs,
      editStatus,
      rebuildTree,
      rebuildEditStatusCallback,
    ]
  );

  // Imperative handle
  useImperativeHandle(ref, () => ({ applyMetadataEdit }), [applyMetadataEdit]);

  return (
    <SchemaEditorProvider value={contextValue}>
      <div className="bb-schema-editor relative flex size-full flex-col overflow-hidden rounded-sm border">
        {combinedLoading && (
          <div className="absolute inset-0 z-10 flex items-center justify-center bg-background/60">
            <Loader2 className="size-8 animate-spin text-accent" />
          </div>
        )}
        {ready && (
          <PanelGroup id="schema-editor" orientation="horizontal">
            <Panel defaultSize="25%" minSize="15%" maxSize="40%">
              <div className="size-full overflow-hidden">
                <AsideTree />
              </div>
            </Panel>
            <PanelResizeHandle
              className={resizeHandleClass("vertical", "w-0.5")}
            />
            <Panel defaultSize="75%">
              <div className="size-full overflow-hidden">
                <EditorPanel />
              </div>
            </Panel>
          </PanelGroup>
        )}
      </div>
    </SchemaEditorProvider>
  );
});

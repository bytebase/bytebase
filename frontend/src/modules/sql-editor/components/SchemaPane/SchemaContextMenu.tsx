import { Menu as BaseMenu } from "@base-ui/react/menu";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSubmenu,
  DropdownMenuSubmenuContent,
  DropdownMenuSubmenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  type SchemaMenuDeps,
  type SchemaMenuItem,
  useSchemaPaneContextMenu,
} from "./actions";
import type { TreeNode } from "./schemaTree";

export type SchemaContextMenuHandle = {
  show: (node: TreeNode, e: React.MouseEvent) => void;
  hide: () => void;
};

type Target = {
  x: number;
  y: number;
  node: TreeNode;
};

type Props = SchemaMenuDeps & {
  onOpenChange?: (open: boolean) => void;
};

/**
 * Schema tree right-click menu. Uses the same pattern as
 * `ConnectionContextMenu`: a 0×0 fixed-position trigger at the cursor is
 * programmatically clicked so Base UI records a click-type open event and
 * the popup stays open while the pointer moves to a menu item.
 *
 * `open` is controlled so `hide()` can dismiss the menu deterministically.
 */
export const SchemaContextMenu = forwardRef<SchemaContextMenuHandle, Props>(
  function SchemaContextMenu({ onOpenChange, ...deps }, ref) {
    const [target, setTarget] = useState<Target | null>(null);
    const [open, setOpen] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const openRef = useRef(false);
    const onOpenChangeRef = useRef(onOpenChange);

    useLayoutEffect(() => {
      onOpenChangeRef.current = onOpenChange;
    }, [onOpenChange]);

    const handleOpenChange = useCallback((next: boolean) => {
      setOpen(next);
      if (!next) setTarget(null);
      if (openRef.current === next) return;
      openRef.current = next;
      onOpenChangeRef.current?.(next);
    }, []);

    const items = useSchemaPaneContextMenu(target?.node ?? null, deps);

    useLayoutEffect(() => {
      if (items.length === 0 && openRef.current) handleOpenChange(false);
    }, [items.length, handleOpenChange]);

    useEffect(
      () => () => {
        if (openRef.current) {
          openRef.current = false;
          onOpenChangeRef.current?.(false);
        }
      },
      []
    );

    useImperativeHandle(
      ref,
      () => ({
        show(node, e) {
          e.preventDefault();
          e.stopPropagation();
          flushSync(() => {
            setTarget({ x: e.clientX, y: e.clientY, node });
          });
          triggerRef.current?.click();
        },
        hide() {
          handleOpenChange(false);
        },
      }),
      [handleOpenChange]
    );

    if (items.length === 0) return null;

    return (
      <DropdownMenu open={open} onOpenChange={handleOpenChange}>
        <BaseMenu.Trigger
          ref={triggerRef}
          aria-hidden
          tabIndex={-1}
          render={
            <Button
              appearance="secondary"
              size="xs"
              type="button"
              style={{
                position: "fixed",
                top: target?.y ?? 0,
                left: target?.x ?? 0,
                width: 0,
                height: 0,
                pointerEvents: "none",
                opacity: 0,
              }}
            />
          }
        />
        <DropdownMenuContent
          align="start"
          sideOffset={4}
          positionMethod="fixed"
        >
          {items.map((item) => renderItem(item, () => handleOpenChange(false)))}
        </DropdownMenuContent>
      </DropdownMenu>
    );
  }
);

function renderItem(item: SchemaMenuItem, close: () => void) {
  if (item.children && item.children.length > 0) {
    return (
      <DropdownMenuSubmenu key={item.key}>
        <DropdownMenuSubmenuTrigger>
          <span className="inline-flex items-center gap-x-2">
            {item.icon}
            {item.label}
          </span>
        </DropdownMenuSubmenuTrigger>
        <DropdownMenuSubmenuContent>
          {item.children.map((child) => renderItem(child, close))}
        </DropdownMenuSubmenuContent>
      </DropdownMenuSubmenu>
    );
  }
  return (
    <DropdownMenuItem
      key={item.key}
      onClick={() => {
        item.onSelect?.();
        close();
      }}
    >
      <span className="inline-flex items-center gap-x-2">
        {item.icon}
        {item.label}
      </span>
    </DropdownMenuItem>
  );
}

import { ChevronDown } from "lucide-react";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { cn } from "@/lib/utils";

interface TilePickerContextValue {
  disabled: boolean;
  onItemClick: () => void;
}

const TilePickerContext = createContext<TilePickerContextValue>({
  disabled: false,
  onItemClick: () => undefined,
});

// Collapsible radio-tile picker that collapses to a single-line summary bar
// showing the active choice and expands into a responsive grid of tiles.
export function CollapsibleTilePicker({
  label,
  summary,
  value,
  onValueChange,
  collapsed: collapsedProp,
  defaultCollapsed = false,
  onCollapsedChange,
  disabled = false,
  children,
}: {
  label: string;
  summary: ReactNode;
  value: string;
  onValueChange: (value: string) => void;
  collapsed?: boolean;
  defaultCollapsed?: boolean;
  onCollapsedChange?: (collapsed: boolean) => void;
  disabled?: boolean;
  children: ReactNode;
}) {
  const panelId = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const isControlled = collapsedProp !== undefined;
  const [internalCollapsed, setInternalCollapsed] = useState(defaultCollapsed);
  const isCollapsed = isControlled ? collapsedProp : internalCollapsed;

  const setCollapsed = useCallback(
    (next: boolean) => {
      if (!isControlled) {
        setInternalCollapsed(next);
      }
      onCollapsedChange?.(next);
    },
    [isControlled, onCollapsedChange]
  );

  const collapse = useCallback(() => {
    if (panelRef.current?.contains(document.activeElement)) {
      triggerRef.current?.focus();
    }
    setCollapsed(true);
  }, [setCollapsed]);

  const contextValue = useMemo(
    () => ({
      disabled,
      onItemClick: collapse,
    }),
    [disabled, collapse]
  );

  return (
    <TilePickerContext.Provider value={contextValue}>
      <Button
        ref={triggerRef}
        type="button"
        appearance="outline"
        className="w-full justify-between"
        disabled={disabled}
        aria-expanded={!isCollapsed}
        aria-controls={panelId}
        onClick={() => setCollapsed(!isCollapsed)}
      >
        <span className="sr-only">{label}: </span>
        <span className="flex min-w-0 items-center gap-2">{summary}</span>
        <ChevronDown
          aria-hidden="true"
          className={cn(
            "size-4 shrink-0 text-control-light transition-transform duration-150 ease-out motion-reduce:transition-none",
            !isCollapsed && "rotate-180"
          )}
        />
      </Button>
      <div
        id={panelId}
        ref={panelRef}
        className="@container"
        hidden={isCollapsed}
        inert={isCollapsed ? true : undefined}
      >
        <RadioGroup
          aria-label={label}
          value={value}
          disabled={disabled}
          onValueChange={(nextValue) => onValueChange(String(nextValue))}
          onKeyDown={(event) => {
            if (disabled) return;
            if (event.key === "Enter" || event.key === "Escape") {
              event.preventDefault();
              collapse();
            }
          }}
          className="grid w-full grid-cols-1 items-stretch gap-2 @min-[368px]:grid-cols-2 @min-[556px]:grid-cols-3"
        >
          {children}
        </RadioGroup>
      </div>
    </TilePickerContext.Provider>
  );
}

export function TileRadioItem({
  value,
  icon,
  children,
  disabled = false,
  className,
}: {
  value: string;
  icon?: ReactNode;
  children: ReactNode;
  disabled?: boolean;
  className?: string;
}) {
  const { disabled: groupDisabled, onItemClick } =
    useContext(TilePickerContext);
  const isDisabled = disabled || groupDisabled;

  return (
    <div
      className="contents"
      onClick={() => {
        if (!isDisabled) {
          onItemClick();
        }
      }}
    >
      <RadioGroupItem
        value={value}
        disabled={disabled}
        card
        contentClassName="flex min-w-0 flex-1 items-center gap-2"
        className={cn("min-h-9", className)}
      >
        {icon}
        <span className="min-w-0 font-medium text-main">{children}</span>
      </RadioGroupItem>
    </div>
  );
}

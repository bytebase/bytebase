import { Select as BaseSelect } from "@base-ui/react/select";
import * as stylex from "@stylexjs/stylex";
import { cva } from "class-variance-authority";
import { Check, ChevronDown } from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type MouseEvent,
  type ReactNode,
  useContext,
  useState,
} from "react";
import { cn } from "@/lib/utils";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "./layer";
import {
  MultiSelectIndicator,
  multiSelectRowClassName,
  SelectionChip,
} from "./selection";
import {
  type ControlSize,
  controlSize,
  controlTriggerStyle,
  menuRowStateClassName,
  menuRowStyle,
  overlaySurfaceClassName,
} from "./styles.stylex";

// ---- Root ----
const SelectContext = createContext<{
  multiple: boolean;
  disabled: boolean;
  getLabel: (value: unknown) => ReactNode;
  getKey: (value: unknown) => string;
  removeValue: (value: unknown, event: MouseEvent<HTMLButtonElement>) => void;
} | null>(null);

function Select<Value, Multiple extends boolean | undefined = false>(
  props: BaseSelect.Root.Props<Value, Multiple>
) {
  type ChangedValue = Parameters<NonNullable<typeof props.onValueChange>>[0];
  const [uncontrolledValue, setUncontrolledValue] = useState(
    (props.defaultValue ?? (props.multiple ? [] : null)) as ChangedValue
  );
  const value = props.value === undefined ? uncontrolledValue : props.value;
  const disabled = !!(props.disabled || props.readOnly);
  const equals = props.isItemEqualToValue ?? Object.is;

  const handleValueChange = (
    nextValue: ChangedValue,
    details: BaseSelect.Root.ChangeEventDetails
  ) => {
    props.onValueChange?.(nextValue, details);
    if (!details.isCanceled && props.value === undefined) {
      setUncontrolledValue(nextValue);
    }
  };

  const getLabel = (itemValue: unknown): ReactNode => {
    if (props.itemToStringLabel) {
      return props.itemToStringLabel(itemValue as Value);
    }
    if (itemValue && typeof itemValue === "object" && "label" in itemValue) {
      return itemValue.label as ReactNode;
    }
    if (Array.isArray(props.items)) {
      const items = props.items.flatMap((item) =>
        "items" in item ? item.items : [item]
      );
      return (
        items.find((item) => equals(item.value, itemValue as Value))?.label ??
        String(itemValue)
      );
    }
    return (
      (props.items as Record<string, ReactNode> | undefined)?.[
        String(itemValue)
      ] ?? String(itemValue)
    );
  };

  return (
    <SelectContext.Provider
      value={{
        multiple: !!props.multiple,
        disabled,
        getLabel,
        getKey: (value) =>
          props.itemToStringValue?.(value as Value) ??
          (value && typeof value === "object"
            ? "value" in value
              ? String(value.value)
              : JSON.stringify(value)
            : String(value)),
        removeValue: (itemValue, event) => {
          if (disabled || !Array.isArray(value)) return;
          const details: BaseSelect.Root.ChangeEventDetails = {
            reason: "none",
            event: event.nativeEvent,
            trigger: event.currentTarget,
            isCanceled: false,
            isPropagationAllowed: false,
            cancel() {
              details.isCanceled = true;
            },
            allowPropagation() {
              details.isPropagationAllowed = true;
            },
          };
          handleValueChange(
            value.filter(
              (item) => !equals(item, itemValue as Value)
            ) as ChangedValue,
            details
          );
        },
      }}
    >
      <BaseSelect.Root
        {...props}
        modal={props.modal ?? false}
        value={value}
        onValueChange={handleValueChange}
      />
    </SelectContext.Provider>
  );
}

// ---- Trigger ----
const selectTriggerVariants = cva(
  cn(
    "inline-flex items-center justify-between rounded-xs border border-control-outline bg-background text-control whitespace-nowrap",
    "cursor-pointer",
    "hover:bg-control-bg field-focus",
    "disabled:pointer-events-none disabled:opacity-50"
  )
);

type SelectTriggerProps = ComponentProps<typeof BaseSelect.Trigger> & {
  size?: ControlSize;
};

function SelectTrigger({
  className,
  children,
  ref,
  size = "md",
  style,
  ...props
}: SelectTriggerProps) {
  const context = useContext(SelectContext);
  const multiple = !!context?.multiple;
  const stylexProps = stylex.props(controlTriggerStyle(size, multiple));
  return (
    <SelectContext.Provider
      value={
        context
          ? { ...context, disabled: context.disabled || !!props.disabled }
          : null
      }
    >
      <BaseSelect.Trigger
        {...props}
        // Chip removal buttons cannot be nested inside a native button.
        {...(multiple ? { render: <div />, nativeButton: false } : {})}
        ref={ref}
        className={cn(
          selectTriggerVariants(),
          stylexProps.className,
          multiple &&
            "py-1 aria-disabled:pointer-events-none aria-disabled:opacity-50",
          className
        )}
        style={{ ...stylexProps.style, ...style }}
      >
        {children}
        <BaseSelect.Icon className="shrink-0">
          <ChevronDown
            size={controlSize[size].iconSize}
            className="opacity-50 shrink-0"
          />
        </BaseSelect.Icon>
      </BaseSelect.Trigger>
    </SelectContext.Provider>
  );
}

// ---- Value ----
function SelectValue({
  children,
  className,
  ...props
}: ComponentProps<typeof BaseSelect.Value>) {
  const context = useContext(SelectContext);
  if (!context?.multiple || children != null) {
    return (
      <BaseSelect.Value
        {...props}
        className={(state) =>
          cn(
            "min-w-0 truncate",
            typeof className === "function" ? className(state) : className
          )
        }
      >
        {children}
      </BaseSelect.Value>
    );
  }
  return (
    <BaseSelect.Value
      {...props}
      className={cn("flex min-w-0 flex-1 flex-wrap gap-1", className)}
    >
      {(values: unknown[]) =>
        !Array.isArray(values) || values.length === 0 ? (
          <span className="truncate">{props.placeholder}</span>
        ) : (
          values.map((value) => {
            const label = context.getLabel(value);
            const key = context.getKey(value);
            return (
              <SelectionChip
                key={key}
                name={typeof label === "string" ? label : key}
                onRemove={
                  context.disabled
                    ? undefined
                    : (event) => context.removeValue(value, event)
                }
              >
                {label}
              </SelectionChip>
            );
          })
        )
      }
    </BaseSelect.Value>
  );
}

// ---- Portal + Positioner + Popup  ----
type SelectContentProps = ComponentProps<typeof BaseSelect.Popup> & {
  positionerProps?: Omit<
    ComponentProps<typeof BaseSelect.Positioner>,
    "children"
  >;
};

function SelectContent({
  className,
  children,
  positionerProps,
  ref,
  ...props
}: SelectContentProps) {
  const {
    align = "start",
    alignItemWithTrigger = false,
    className: positionerClassName,
    sideOffset = 4,
    ...restPositionerProps
  } = positionerProps ?? {};

  return (
    <BaseSelect.Portal container={getLayerRoot("overlay")}>
      <BaseSelect.Positioner
        align={align}
        alignItemWithTrigger={alignItemWithTrigger}
        sideOffset={sideOffset}
        className={cn(LAYER_SURFACE_CLASS, positionerClassName)}
        {...restPositionerProps}
      >
        <BaseSelect.Popup
          ref={ref}
          className={cn(
            "min-w-[min(var(--anchor-width),var(--available-width))]",
            overlaySurfaceClassName,
            className
          )}
          {...props}
        >
          {children}
        </BaseSelect.Popup>
      </BaseSelect.Positioner>
    </BaseSelect.Portal>
  );
}

// ---- Item ----
function SelectItem({
  className,
  children,
  ref,
  ...props
}: ComponentProps<typeof BaseSelect.Item>) {
  const multiple = useContext(SelectContext)?.multiple;
  const stylexProps = stylex.props(menuRowStyle("sm"));
  return (
    <BaseSelect.Item
      {...props}
      ref={ref}
      className={cn(
        stylexProps.className,
        menuRowStateClassName,
        multiple && multiSelectRowClassName,
        "group/option data-highlighted:inset-ring data-highlighted:inset-ring-indicator",
        className
      )}
      style={{ ...stylexProps.style, ...props.style }}
    >
      {multiple && <MultiSelectIndicator />}
      <BaseSelect.ItemText className="min-w-0 flex-1 wrap-anywhere">
        {children}
      </BaseSelect.ItemText>
      {!multiple && (
        <span className="flex size-4 shrink-0 items-center justify-center">
          <BaseSelect.ItemIndicator>
            <Check className="size-3.5" />
          </BaseSelect.ItemIndicator>
        </span>
      )}
    </BaseSelect.Item>
  );
}

export { Select, SelectContent, SelectItem, SelectTrigger, SelectValue };

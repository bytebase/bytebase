import { Combobox as BaseCombobox } from "@base-ui/react/combobox";
import * as stylex from "@stylexjs/stylex";
import { Check, ChevronDown, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { DEBOUNCE_SEARCH_DELAY } from "@/types/common";
import { HighlightLabelText } from "../HighlightLabelText";
import { Button } from "./button";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "./layer";
import { SearchField } from "./search-input";
import {
  type ControlSize,
  controlSize,
  controlTriggerStyle,
  menuRowStateClassName,
  menuRowStyle,
  overlaySurfaceClassName,
} from "./styles.stylex";

export interface ComboboxOption {
  value: string;
  label: string;
  /** Secondary text shown below the label */
  description?: string;
  /** Custom render for the option row */
  render?: (keyword: string) => React.ReactNode;
  /** Whether this option is disabled (shown but not selectable) */
  disabled?: boolean;
}

export interface ComboboxGroup {
  label: string;
  options: ComboboxOption[];
}

// ---- Single-select props ----
interface ComboboxSingleProps {
  multiple?: false;
  value: string;
  onChange: (value: string) => void | Promise<void>;
}

// ---- Multi-select props ----
interface ComboboxMultiProps {
  multiple: true;
  value: string[];
  onChange: (value: string[]) => void;
}

type ComboboxBaseProps = {
  triggerRef?: React.Ref<HTMLDivElement>;
  /** Flat options list OR grouped options. */
  options: ComboboxOption[] | ComboboxGroup[];
  placeholder?: string;
  /** Custom render for the selected value in the trigger (single mode only) */
  renderValue?: (option: ComboboxOption) => React.ReactNode;
  /** Text shown when no options match the search. Ignored when
   *  `noResultsContent` is provided. */
  noResultsText?: string;
  /** Custom rich empty-state node — replaces `noResultsText`. Useful when
   *  the empty state needs links or conditional copy beyond a flat string. */
  noResultsContent?: React.ReactNode;
  /** Server-side search callback. When provided, filters via this instead of client-side. */
  onSearch?: (query: string) => void | Promise<void>;
  /** Whether another page of server-side options is available. */
  hasMore?: boolean;
  loadingMore?: boolean;
  onLoadMore?: () => void | Promise<void>;
  className?: string;
  disabled?: boolean;
  clearable?: boolean;
  /** Trigger size — matches the shared control size tier names. Defaults to `md`. */
  size?: ControlSize;
};

type ComboboxProps = ComboboxBaseProps &
  (ComboboxSingleProps | ComboboxMultiProps);

function isGrouped(
  options: ComboboxOption[] | ComboboxGroup[]
): options is ComboboxGroup[] {
  return options.length > 0 && "options" in options[0];
}

function flattenOptions(
  options: ComboboxOption[] | ComboboxGroup[]
): ComboboxOption[] {
  if (isGrouped(options)) {
    return options.flatMap((g) => g.options);
  }
  return options;
}

export function Combobox(props: ComboboxProps) {
  const {
    options,
    placeholder = "",
    renderValue,
    noResultsText,
    noResultsContent,
    onSearch,
    hasMore,
    loadingMore,
    onLoadMore,
    className,
    disabled,
    clearable = true,
    size = "md",
  } = props;
  const { t } = useTranslation();
  const multiple = props.multiple === true;

  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  const allOptions = useMemo(() => flattenOptions(options), [options]);

  const selectedValues: string[] = multiple
    ? (props as ComboboxMultiProps).value
    : (props as ComboboxSingleProps).value
      ? [(props as ComboboxSingleProps).value]
      : [];

  const selectedOptions = useMemo(
    () => allOptions.filter((o) => selectedValues.includes(o.value)),
    [allOptions, selectedValues]
  );

  useEffect(() => {
    if (!onSearch || !open) return;
    if (!search) {
      void onSearch("");
      return;
    }
    const timer = window.setTimeout(
      () => void onSearch(search),
      DEBOUNCE_SEARCH_DELAY
    );
    return () => window.clearTimeout(timer);
  }, [search, onSearch, open]);

  // Filter options
  const filteredGroups: ComboboxGroup[] = useMemo(() => {
    const groups = isGrouped(options)
      ? options
      : [{ label: "", options: options as ComboboxOption[] }];

    if (onSearch || !search) return groups;

    const q = search.toLowerCase();
    return groups
      .map((g) => ({
        ...g,
        options: g.options.filter(
          (o) =>
            o.label.toLowerCase().includes(q) ||
            (o.description?.toLowerCase().includes(q) ?? false) ||
            o.value.toLowerCase().includes(q)
        ),
      }))
      .filter((g) => g.options.length > 0);
  }, [options, search, onSearch]);

  const handleRemoveChip = useCallback(
    (optionValue: string, e: React.MouseEvent) => {
      e.stopPropagation();
      if (multiple) {
        const multiOnChange = (props as ComboboxMultiProps).onChange;
        const current = (props as ComboboxMultiProps).value;
        multiOnChange(current.filter((v) => v !== optionValue));
      }
    },
    [multiple, props]
  );

  const handleClear = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (multiple) {
        (props as ComboboxMultiProps).onChange([]);
      } else {
        (props as ComboboxSingleProps).onChange("");
      }
      setSearch("");
    },
    [multiple, props]
  );

  const hasValue = selectedValues.length > 0;

  // ---- Render trigger ----
  const renderTrigger = () => {
    if (multiple) {
      return (
        <>
          {selectedOptions.map((opt) => (
            <span
              key={opt.value}
              className="inline-flex min-w-0 max-w-full items-center gap-x-1 rounded-xs bg-control-bg px-1.5 py-0.5 text-xs"
            >
              <span className="min-w-0 truncate">{opt.label}</span>
              {!disabled && (
                <button
                  type="button"
                  aria-label={`${t("common.remove")} ${opt.label}`}
                  title={t("common.remove")}
                  className="shrink-0 rounded-xs hover:text-error focus-visible:ring-2 focus-visible:ring-accent"
                  onMouseDown={(event) => event.stopPropagation()}
                  onKeyDown={(event) => event.stopPropagation()}
                  onClick={(e) => handleRemoveChip(opt.value, e)}
                >
                  <X className="size-3" />
                </button>
              )}
            </span>
          ))}
          {selectedValues.length === 0 && (
            <span className="text-control-placeholder">{placeholder}</span>
          )}
        </>
      );
    }

    const singleSelected = selectedOptions[0];
    return (
      <span
        className={cn(
          // `min-w-0` ensures the span can shrink below its content
          // width in the flex trigger row so `truncate` actually
          // applies. Without it, flex's default `min-width: auto`
          // sizes the span to the longest unbreakable text run and the
          // X/chevron get pushed onto a new line in narrow sidebars.
          "truncate min-w-0",
          !singleSelected && "text-control-placeholder"
        )}
      >
        {singleSelected
          ? renderValue
            ? renderValue(singleSelected)
            : singleSelected.label
          : placeholder}
      </span>
    );
  };

  // ---- Render option row ----
  const renderOptionRow = (option: ComboboxOption) => {
    const isSelected = selectedValues.includes(option.value);
    const stylexProps = stylex.props(menuRowStyle("sm"));
    return (
      <BaseCombobox.Item
        key={option.value}
        value={option.value}
        disabled={option.disabled}
        className={cn(
          stylexProps.className,
          menuRowStateClassName,
          option.disabled && "cursor-not-allowed"
        )}
        style={stylexProps.style}
      >
        {multiple && (
          <div
            className={cn(
              "size-4 rounded-xs border flex items-center justify-center shrink-0",
              isSelected
                ? "bg-accent border-accent text-accent-text"
                : "border-control-border"
            )}
          >
            {isSelected && <Check className="size-3" />}
          </div>
        )}
        <div className="flex flex-col min-w-0 flex-1">
          {option.render ? (
            option.render(search)
          ) : (
            <>
              <HighlightLabelText
                text={option.label}
                keyword={search}
                className={cn(
                  "truncate",
                  !multiple && isSelected && "text-accent font-medium"
                )}
              />
              {option.description && (
                <HighlightLabelText
                  text={option.description}
                  keyword={search}
                  className="text-xs text-control-light truncate"
                />
              )}
            </>
          )}
        </div>
        {!multiple && isSelected && (
          <Check className="size-4 text-accent shrink-0" />
        )}
      </BaseCombobox.Item>
    );
  };

  const triggerStylexProps = stylex.props(
    controlTriggerStyle(size, !!multiple)
  );

  const dropdownContent = (
    <BaseCombobox.Portal container={getLayerRoot("overlay")}>
      <BaseCombobox.Positioner
        align="start"
        sideOffset={4}
        className={LAYER_SURFACE_CLASS}
      >
        <BaseCombobox.Popup
          initialFocus={inputRef}
          className={cn("w-(--anchor-width)", overlaySurfaceClassName)}
        >
          <BaseCombobox.Input
            ref={inputRef}
            render={<SearchField wrapperClassName="m-2" size="sm" />}
            aria-label={t("common.type-to-search")}
          />
          <div className="px-2 pb-2">
            <BaseCombobox.List
              aria-label={placeholder || undefined}
              aria-multiselectable={multiple || undefined}
            >
              {filteredGroups.every((g) => g.options.length === 0) ? (
                noResultsContent !== undefined ? (
                  <div className="p-3">{noResultsContent}</div>
                ) : (
                  <div className="px-3 py-6 text-sm text-control-placeholder text-center">
                    {noResultsText ?? "—"}
                  </div>
                )
              ) : (
                filteredGroups.map((group) => (
                  <div
                    key={group.label}
                    role={group.label ? "group" : undefined}
                    aria-label={group.label || undefined}
                  >
                    {group.label && (
                      <div
                        role="presentation"
                        className="px-3 py-1.5 text-xs font-medium text-control-light uppercase tracking-wide bg-control-bg"
                      >
                        {group.label}
                      </div>
                    )}
                    {group.options.map(renderOptionRow)}
                  </div>
                ))
              )}
            </BaseCombobox.List>
            {hasMore && onLoadMore && (
              <Button
                type="button"
                appearance="secondary"
                size="sm"
                className="w-full mt-1"
                disabled={loadingMore}
                onClick={onLoadMore}
              >
                {loadingMore ? t("common.loading") : t("common.load-more")}
              </Button>
            )}
          </div>
        </BaseCombobox.Popup>
      </BaseCombobox.Positioner>
    </BaseCombobox.Portal>
  );

  return (
    <BaseCombobox.Root<string, boolean>
      multiple={multiple}
      disabled={disabled}
      filter={null}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setSearch("");
      }}
      inputValue={search}
      onInputValueChange={setSearch}
      value={props.value || null}
      onValueChange={(next) => {
        if (props.multiple) {
          if (Array.isArray(next)) props.onChange(next);
        } else if (!Array.isArray(next)) {
          void props.onChange(next ?? "");
        }
      }}
    >
      <div className={cn("relative", className)}>
        <BaseCombobox.Trigger
          nativeButton={false}
          render={<div ref={props.triggerRef} />}
          aria-label={placeholder || undefined}
          data-slot="combobox-trigger"
          className={cn(
            // `flex-wrap` only matters for multi-select where chips can spill
            // onto a new line; in single-select mode it lets the X/chevron
            // wrap below a too-narrow label on a narrow container, which
            // looks broken. Keep the trigger on a single line in that case
            // and let the label truncate inside `renderTrigger`.
            "flex items-center w-full rounded-xs border border-control-border bg-background cursor-pointer focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-accent",
            triggerStylexProps.className,
            multiple && "flex-wrap gap-y-1 py-1",
            disabled && "opacity-50 cursor-not-allowed",
            open && "border-accent"
          )}
          style={triggerStylexProps.style}
        >
          {renderTrigger()}
          <div className="flex items-center gap-1 shrink-0 ml-auto">
            {clearable && hasValue && !disabled && (
              <button
                type="button"
                aria-label={t("common.clear")}
                title={t("common.clear")}
                onMouseDown={(event) => event.stopPropagation()}
                onKeyDown={(event) => event.stopPropagation()}
                className="rounded-full p-0.5 hover:bg-control-bg focus-visible:ring-2 focus-visible:ring-accent transition-colors"
                onClick={handleClear}
              >
                <X className="size-3 text-control-light" />
              </button>
            )}
            <ChevronDown
              size={controlSize[size].iconSize}
              className="text-control-light"
            />
          </div>
        </BaseCombobox.Trigger>
        {dropdownContent}
      </div>
    </BaseCombobox.Root>
  );
}

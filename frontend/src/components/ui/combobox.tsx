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

export interface ComboboxOption {
  value: string;
  label: string;
  /** Resolved outside the current page, for display in the trigger only. */
  selectedOnly?: boolean;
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
  id?: string;
  triggerRef?: React.Ref<HTMLDivElement>;
  /** Flat options list OR grouped options. */
  options: ComboboxOption[] | ComboboxGroup[];
  placeholder?: string;
  /** Custom render for a selected value in the trigger or chip. */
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
  loading?: boolean;
  loadError?: "search" | "more" | null;
  loadingMore?: boolean;
  onLoadMore?: () => void | Promise<void>;
  className?: string;
  disabled?: boolean;
  readOnly?: boolean;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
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
    loading,
    loadError,
    loadingMore,
    onLoadMore,
    className,
    disabled,
    readOnly,
    clearable = true,
    size = "md",
  } = props;
  const { t } = useTranslation();
  const multiple = props.multiple === true;

  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  const locked = disabled || readOnly;
  const fieldName = props["aria-label"] ?? (placeholder || t("common.select"));
  const [requestedSearch, setRequestedSearch] = useState("");
  const pending = loading || (onSearch && search !== requestedSearch);
  const selectedValues = props.multiple
    ? props.value
    : props.value
      ? [props.value]
      : [];

  // Remote results replace the page. Keep only committed labels, never old rows.
  const selectedCache = useRef(new Map<string, ComboboxOption>());
  const byValue = useMemo(
    () =>
      new Map(flattenOptions(options).map((option) => [option.value, option])),
    [options]
  );
  const selectedOptions = selectedValues.map(
    (value) =>
      byValue.get(value) ??
      selectedCache.current.get(value) ?? { value, label: value }
  );
  useEffect(() => {
    selectedCache.current = new Map(
      selectedOptions.map((option) => [option.value, option])
    );
  }, [selectedOptions]);

  useEffect(() => {
    if (!onSearch || !open) return;
    if (!search) {
      setRequestedSearch("");
      void onSearch("");
      return;
    }
    const timer = window.setTimeout(() => {
      setRequestedSearch(search);
      void onSearch(search);
    }, DEBOUNCE_SEARCH_DELAY);
    return () => window.clearTimeout(timer);
  }, [search, onSearch, open]);

  // Filter options
  const filteredGroups: ComboboxGroup[] = useMemo(() => {
    const groups = isGrouped(options)
      ? options
      : [{ label: "", options: options as ComboboxOption[] }];

    const q = search.toLowerCase();
    return groups
      .map((g) => ({
        ...g,
        options: g.options.filter(
          (o) =>
            !o.selectedOnly &&
            (onSearch ||
              !q ||
              o.label.toLowerCase().includes(q) ||
              o.description?.toLowerCase().includes(q) ||
              o.value.toLowerCase().includes(q))
        ),
      }))
      .filter((g) => g.options.length > 0);
  }, [options, search, onSearch]);

  const handleClear = useCallback(
    (e: React.MouseEvent<HTMLButtonElement>) => {
      e.stopPropagation();
      e.currentTarget
        .closest<HTMLElement>('[data-slot="combobox-trigger"]')
        ?.focus();
      if (props.multiple) props.onChange([]);
      else void props.onChange("");
      setSearch("");
    },
    [props]
  );

  const hasValue = selectedValues.length > 0;
  const clearLabel = multiple ? t("common.clear-all") : t("common.clear");

  // ---- Render trigger ----
  const renderTrigger = () => {
    if (props.multiple) {
      return (
        <span className="flex min-w-0 flex-1 flex-wrap gap-1">
          {selectedOptions.map((opt) => (
            <SelectionChip
              key={opt.value}
              name={opt.label}
              onRemove={
                locked
                  ? undefined
                  : () =>
                      props.onChange(
                        props.value.filter((value) => value !== opt.value)
                      )
              }
            >
              {renderValue ? renderValue(opt) : opt.label}
            </SelectionChip>
          ))}
          {!hasValue && (
            <span className="truncate text-control-placeholder">
              {placeholder}
            </span>
          )}
        </span>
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
          multiple && multiSelectRowClassName,
          "group/option data-highlighted:inset-ring data-highlighted:inset-ring-indicator",
          option.disabled && "cursor-not-allowed"
        )}
        style={stylexProps.style}
      >
        {multiple && <MultiSelectIndicator />}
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
              aria-label={fieldName}
              aria-labelledby={props["aria-labelledby"]}
              aria-busy={pending || loadingMore}
              aria-multiselectable={multiple || undefined}
            >
              {!pending &&
                loadError !== "search" &&
                filteredGroups.map((group) => (
                  <div
                    key={group.label}
                    role={group.label ? "group" : undefined}
                    aria-label={group.label || undefined}
                  >
                    {group.label && (
                      <div
                        role="presentation"
                        className="px-3 py-1.5 text-xs font-medium text-control-light uppercase bg-control-bg"
                      >
                        {group.label}
                      </div>
                    )}
                    {group.options.map(renderOptionRow)}
                  </div>
                ))}
            </BaseCombobox.List>
            {pending ? (
              <div
                role="status"
                className="p-3 text-sm text-control-light text-center"
              >
                {t("common.loading")}
              </div>
            ) : loadError ? (
              <div className="flex items-center justify-center gap-2 p-2">
                <span role="alert" className="text-sm text-error">
                  {t("common.load-options-failed")}
                </span>
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  onClick={() =>
                    loadError === "more" ? onLoadMore?.() : onSearch?.(search)
                  }
                >
                  {t("common.retry")}
                </Button>
              </div>
            ) : !filteredGroups.length && !hasMore ? (
              !search && noResultsContent !== undefined ? (
                <div className="p-3">{noResultsContent}</div>
              ) : (
                <div
                  role="status"
                  className="px-3 py-6 text-sm text-control-light text-center"
                >
                  {search
                    ? t("common.search-no-result")
                    : (noResultsText ?? t("common.no-data"))}
                </div>
              )
            ) : (
              hasMore &&
              onLoadMore && (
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
              )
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
      readOnly={readOnly}
      filter={null}
      open={open && !locked}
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
          id={props.id}
          nativeButton={false}
          render={<div ref={props.triggerRef} />}
          aria-label={fieldName}
          aria-labelledby={props["aria-labelledby"]}
          aria-describedby={props["aria-describedby"]}
          aria-readonly={readOnly}
          data-slot="combobox-trigger"
          className={cn(
            "flex items-center w-full rounded-xs border border-control-outline bg-background cursor-pointer field-focus",
            triggerStylexProps.className,
            multiple && "py-1",
            readOnly && "cursor-default",
            disabled && "opacity-50 cursor-not-allowed",
            open && "border-indicator"
          )}
          style={triggerStylexProps.style}
        >
          {renderTrigger()}
          <div className="flex items-center gap-1 shrink-0 ml-auto">
            {clearable && hasValue && !locked && (
              <button
                type="button"
                aria-label={clearLabel}
                title={clearLabel}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onKeyDown={(event) => event.stopPropagation()}
                className="rounded-full p-0.5 hover:bg-control-bg focus-visible:ring-2 focus-visible:ring-indicator transition-colors"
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

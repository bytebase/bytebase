import type { TFunction } from "i18next";
import { HelpCircle, Plus, Trash2, X } from "lucide-react";
import type { ReactNode } from "react";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { EnvironmentLabel } from "@/components/EnvironmentLabel";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "@/components/ui/layer";
import { SearchInput } from "@/components/ui/search-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { DraftHandoffBlockedError } from "@/modules/agent/logic/draftHandoffError";
import {
  type AgentExpressionDraftMode,
  registerAgentExpressionTarget,
} from "@/modules/agent/logic/expressionDraft";
import { openAgentWithPrompt } from "@/modules/agent/logic/instanceConnectionHelp";
import type {
  ConditionExpr,
  ConditionGroupExpr,
  ConditionOperator,
  Factor,
  LogicalOperator,
  Operator,
  RawStringExpr,
} from "@/modules/cel";
import {
  buildCELExpr,
  ExprType,
  getOperatorListByFactor as getRawOperatorListByFactor,
  isBooleanFactor,
  isCollectionOperator,
  isConditionExpr,
  isConditionGroupExpr,
  isNumberFactor,
  isPresenceOperator,
  isRawStringExpr,
  isStringFactor,
  isStringOperator,
  isTimestampFactor,
  LogicalOperatorList,
  operatorDisplayLabel,
  resolveCELExpr,
  wrapAsGroup,
} from "@/modules/cel";
import { buildSelectorCapabilities } from "@/modules/cel/logic/agentPrompt";
import { canRenderAsSelector } from "@/modules/cel/logic/selector";
import { environmentNamePrefix } from "@/stores/modules/v1/common";
import { getDefaultPagination } from "@/utils";
import { CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID } from "@/utils/cel-attributes";
import type { OptionConfig } from "@/utils/expr";
import {
  batchConvertCELStringToParsedExpr,
  batchConvertParsedExprToCELString,
} from "@/utils/v1/cel";

export type { OptionConfig } from "@/utils/expr";

// ============================================================
// Helpers
// ============================================================

function getOperatorListByFactor(
  factor: Factor,
  overrideMap?: Map<Factor, Operator[]>
): Operator[] {
  return overrideMap?.get(factor) ?? getRawOperatorListByFactor(factor);
}

function getDefaultValue(
  factor: Factor,
  operator?: ConditionOperator
): string | number | boolean | Date | string[] | number[] {
  if (operator && isCollectionOperator(operator)) return [];
  if (isNumberFactor(factor)) return 0;
  if (isBooleanFactor(factor)) return true;
  if (isStringFactor(factor)) return "";
  if (isTimestampFactor(factor)) return new Date();
  return "";
}

const VALUE_MULTI_FIELD_CLASS =
  "field-focus min-h-8 px-3 py-1 text-compact leading-5 rounded-xs border border-control-border bg-background";
const VALUE_TAG_CLASS =
  "inline-flex min-w-0 max-w-full items-center gap-1 rounded-xs bg-control-bg px-1.5 py-0.5 text-xs";

function buildConditionArgs(
  factor: Factor,
  operator: ConditionOperator
): unknown[] {
  if (isPresenceOperator(operator)) return [factor];
  return [factor, getDefaultValue(factor, operator)];
}
// Clone root, apply a mutation to the clone, return the clone.
function updateExpr(
  root: ConditionGroupExpr,
  mutate: (clone: ConditionGroupExpr) => void
): ConditionGroupExpr {
  const clone = structuredClone(root);
  mutate(clone);
  return clone;
}

// ============================================================
// Context
// ============================================================

interface ExprEditorContextValue {
  readonly: boolean;
  enableRawExpression: boolean;
  factorList: Factor[];
  optionConfigMap: Map<Factor, OptionConfig>;
  factorOperatorOverrideMap: Map<Factor, Operator[]> | undefined;
  root: ConditionGroupExpr;
  onUpdate: (expr: ConditionGroupExpr) => void;
  askAgent: () => void;
}

const ExprEditorContext = createContext<ExprEditorContextValue>({
  readonly: false,
  enableRawExpression: true,
  factorList: [],
  optionConfigMap: new Map(),
  factorOperatorOverrideMap: undefined,
  root: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  onUpdate: () => {},
  askAgent: () => {},
});

function useExprEditorCtx() {
  return useContext(ExprEditorContext);
}

// ============================================================
// Path-based immutable update helpers
// ============================================================

// A "path" is a list of indices into the tree, used to locate an operand.
// e.g. [0, 2] means root.args[0].args[2] (where root.args[0] is a ConditionGroup).

type Path = number[];

function getGroupAtPath(
  root: ConditionGroupExpr,
  path: Path
): ConditionGroupExpr {
  let node: ConditionGroupExpr = root;
  for (const idx of path) {
    const child = node.args[idx];
    if (!child || child.type !== ExprType.ConditionGroup) {
      throw new Error("Invalid path");
    }
    node = child;
  }
  return node;
}

function useImmutableUpdate(groupPath: Path) {
  const { root, onUpdate } = useExprEditorCtx();

  return useCallback(
    (mutate: (group: ConditionGroupExpr) => void) => {
      onUpdate(
        updateExpr(root, (clone) => {
          const group = getGroupAtPath(clone, groupPath);
          mutate(group);
        })
      );
    },
    [root, onUpdate, groupPath]
  );
}

// ============================================================
// PortaledDropdown
// ============================================================

function useClickOutside(
  refs: React.RefObject<HTMLElement | null>[],
  open: boolean,
  onClose: () => void
) {
  const refsRef = useRef(refs);
  refsRef.current = refs;
  useEffect(() => {
    if (!open) return;
    const handler = (e: MouseEvent) => {
      const target = e.target as Node;
      if (refsRef.current.every((r) => !r.current?.contains(target))) {
        onClose();
      }
    };
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, [open, onClose]);
}

function PortaledDropdown({
  anchorRef,
  dropdownRef,
  matchAnchorWidth,
  className,
  children,
}: {
  anchorRef: React.RefObject<HTMLElement | null>;
  dropdownRef?: React.RefObject<HTMLDivElement | null>;
  matchAnchorWidth?: boolean;
  className?: string;
  children: ReactNode;
}) {
  const [style, setStyle] = useState<React.CSSProperties>({});

  const updatePosition = useCallback(() => {
    if (!anchorRef.current) return;
    const rect = anchorRef.current.getBoundingClientRect();
    setStyle({
      position: "fixed",
      top: rect.bottom + 4,
      left: rect.left,
      ...(matchAnchorWidth ? { width: rect.width } : {}),
    });
  }, [anchorRef, matchAnchorWidth]);

  useLayoutEffect(() => {
    updatePosition();
    window.addEventListener("scroll", updatePosition, true);
    window.addEventListener("resize", updatePosition);
    const anchor = anchorRef.current;
    let ro: ResizeObserver | undefined;
    if (anchor) {
      ro = new ResizeObserver(updatePosition);
      ro.observe(anchor);
    }
    return () => {
      window.removeEventListener("scroll", updatePosition, true);
      window.removeEventListener("resize", updatePosition);
      ro?.disconnect();
    };
  }, [updatePosition, anchorRef]);

  return createPortal(
    <div
      ref={dropdownRef}
      style={style}
      className={cn(className, LAYER_SURFACE_CLASS)}
    >
      {children}
    </div>,
    getLayerRoot("overlay")
  );
}

// ============================================================
// SearchableSelect
// ============================================================

interface SearchableSelectOption {
  label: string;
  value: string;
}

function SearchableSelect({
  value,
  optionConfig,
  disabled,
  placeholder,
  onChange,
}: {
  value: string;
  optionConfig: OptionConfig;
  disabled?: boolean;
  placeholder?: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [options, setOptions] = useState<SearchableSelectOption[]>([]);
  const [loading, setLoading] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);

  const selectedLabel = useMemo(() => {
    const found = options.find((o) => o.value === value);
    if (found) return found.label;
    if (optionConfig.fallback)
      return optionConfig.fallback(value)?.label ?? value;
    return value || "";
  }, [options, value, optionConfig]);

  const searchControllerRef = useRef<AbortController | null>(null);
  useEffect(() => () => searchControllerRef.current?.abort(), []);
  const doSearch = useCallback(
    async (q: string) => {
      if (!optionConfig.search) return;
      searchControllerRef.current?.abort();
      const controller = new AbortController();
      searchControllerRef.current = controller;
      setLoading(true);
      try {
        const resp = await optionConfig.search({
          signal: controller.signal,
          search: q,
          pageToken: "",
          pageSize: getDefaultPagination(),
        });
        if (!controller.signal.aborted)
          setOptions(resp.options as SearchableSelectOption[]);
      } catch (error) {
        if (!controller.signal.aborted) throw error;
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    },
    [optionConfig]
  );

  const initializedRef = useRef(false);
  useEffect(() => {
    if (initializedRef.current && !searchControllerRef.current?.signal.aborted)
      return;
    initializedRef.current = true;
    if (!value) return;
    if (optionConfig.fetch) {
      optionConfig.fetch([value]).then((opts) => {
        setOptions(opts as SearchableSelectOption[]);
      });
    } else if (optionConfig.search) {
      doSearch(value);
    }
  }, [value, optionConfig, doSearch]);

  const handleOpen = () => {
    setOpen(true);
    doSearch("");
  };

  const handleSelect = (v: string) => {
    onChange(v);
    setOpen(false);
  };

  const close = useCallback(() => setOpen(false), []);
  useClickOutside([triggerRef, dropdownRef], open, close);

  if (!optionConfig.search) {
    return (
      <Select
        value={value}
        disabled={disabled}
        onValueChange={(val) => {
          if (val != null) onChange(val);
        }}
      >
        <SelectTrigger className="min-w-28">
          <SelectValue placeholder={placeholder}>
            {(value: string | null) => {
              if (!value) return null;
              const found = optionConfig.options.find((o) => o.value === value);
              return found?.label ?? value;
            }}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {optionConfig.options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  }

  return (
    <div className="min-w-28">
      <Button
        ref={triggerRef}
        type="button"
        appearance="outline"
        size="md"
        className="field-focus w-full justify-start bg-background text-left text-control"
        aria-expanded={open}
        disabled={disabled}
        onClick={handleOpen}
      >
        <span className="min-w-0 flex-1 truncate">
          {selectedLabel || (
            <span className="text-control-placeholder">
              {placeholder ?? ""}
            </span>
          )}
        </span>
      </Button>
      {open && (
        <PortaledDropdown
          anchorRef={triggerRef}
          dropdownRef={dropdownRef}
          matchAnchorWidth
          className="bg-background border border-control-border rounded-sm shadow-md"
        >
          <div className="p-1 border-b border-control-border">
            <SearchInput
              autoFocus
              size="sm"
              placeholder={t("common.filter-by-name")}
              onChange={(e) => void doSearch(e.target.value)}
            />
          </div>
          <ul className="max-h-48 overflow-y-auto py-1">
            {loading && (
              <li className="px-3 py-1 text-sm text-control-placeholder">
                {t("common.loading")}
              </li>
            )}
            {!loading && options.length === 0 && (
              <li className="px-3 py-1 text-sm text-control-placeholder">
                {t("common.no-data")}
              </li>
            )}
            {options.map((o) => (
              <li
                key={o.value}
                className={`px-3 py-1 text-sm cursor-pointer hover:bg-control-bg ${
                  o.value === value ? "font-medium text-accent" : ""
                }`}
                onMouseDown={() => handleSelect(o.value)}
              >
                {o.label}
              </li>
            ))}
          </ul>
        </PortaledDropdown>
      )}
    </div>
  );
}

// ============================================================
// MultiSearchableSelect
// ============================================================

function MultiSearchableSelect({
  value,
  optionConfig,
  disabled,
  placeholder,
  onChange,
}: {
  value: string[];
  optionConfig: OptionConfig;
  disabled?: boolean;
  placeholder?: string;
  onChange: (value: string[]) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [searchOptions, setSearchOptions] = useState<SearchableSelectOption[]>(
    []
  );
  const [loading, setLoading] = useState(false);
  const triggerRef = useRef<HTMLDivElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);
  const [knownOptions, setKnownOptions] = useState<SearchableSelectOption[]>(
    []
  );

  const allOptions = useMemo(() => {
    if (optionConfig.search) {
      const merged = new Map<string, SearchableSelectOption>();
      for (const o of knownOptions) merged.set(o.value, o);
      for (const o of searchOptions) merged.set(o.value, o);
      return Array.from(merged.values());
    }
    return optionConfig.options as SearchableSelectOption[];
  }, [optionConfig, knownOptions, searchOptions]);

  const getLabelForValue = useCallback(
    (v: string) => {
      const found = allOptions.find((o) => o.value === v);
      if (found) return found.label;
      if (optionConfig.fallback) return optionConfig.fallback(v)?.label ?? v;
      return v;
    },
    [allOptions, optionConfig]
  );

  const searchControllerRef = useRef<AbortController | null>(null);
  useEffect(() => () => searchControllerRef.current?.abort(), []);
  const doSearch = useCallback(
    async (q: string) => {
      if (!optionConfig.search) return;
      searchControllerRef.current?.abort();
      const controller = new AbortController();
      searchControllerRef.current = controller;
      setLoading(true);
      try {
        const resp = await optionConfig.search({
          signal: controller.signal,
          search: q,
          pageToken: "",
          pageSize: getDefaultPagination(),
        });
        if (!controller.signal.aborted)
          setSearchOptions(resp.options as SearchableSelectOption[]);
      } catch (error) {
        if (!controller.signal.aborted) throw error;
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    },
    [optionConfig]
  );

  const multiInitRef = useRef(false);
  useEffect(() => {
    if (multiInitRef.current && !searchControllerRef.current?.signal.aborted)
      return;
    multiInitRef.current = true;
    if (value.length === 0) return;
    if (optionConfig.fetch) {
      optionConfig.fetch(value).then((opts) => {
        setKnownOptions(opts as SearchableSelectOption[]);
      });
    } else if (optionConfig.search) {
      doSearch("");
    }
  }, [value, optionConfig, doSearch]);

  const handleOpen = () => {
    setOpen(true);
    doSearch("");
  };

  const toggleValue = (v: string) => {
    if (value.includes(v)) {
      onChange(value.filter((x) => x !== v));
    } else {
      onChange([...value, v]);
    }
  };

  const removeValue = (v: string) => {
    onChange(value.filter((x) => x !== v));
  };

  const close = useCallback(() => setOpen(false), []);
  useClickOutside([triggerRef, dropdownRef], open, close);

  if (!optionConfig.search) {
    return (
      <MultiCheckSelect
        value={value}
        options={optionConfig.options as { label: string; value: string }[]}
        disabled={disabled}
        placeholder={placeholder}
        onChange={onChange}
      />
    );
  }

  return (
    <div className="min-w-32 max-w-xs">
      <div
        ref={triggerRef}
        role="button"
        tabIndex={disabled ? -1 : 0}
        aria-expanded={open}
        aria-disabled={disabled}
        onKeyDown={(event) => {
          if (disabled || event.target !== event.currentTarget) return;
          if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            handleOpen();
          }
        }}
        className={cn(
          VALUE_MULTI_FIELD_CLASS,
          "flex flex-wrap items-center gap-1 cursor-pointer"
        )}
        onClick={disabled ? undefined : handleOpen}
      >
        {value.length === 0 && (
          <span className="text-control-placeholder">{placeholder ?? ""}</span>
        )}
        {value.map((v) => (
          <span key={v} className={VALUE_TAG_CLASS}>
            <span className="min-w-0 truncate">{getLabelForValue(v)}</span>
            {!disabled && (
              <Button
                type="button"
                appearance="secondary"
                size="xs"
                className="text-control-placeholder hover:text-control-light"
                onMouseDown={(e) => {
                  e.stopPropagation();
                  removeValue(v);
                }}
              >
                <X className="size-3" />
              </Button>
            )}
          </span>
        ))}
      </div>
      {open && (
        <PortaledDropdown
          anchorRef={triggerRef}
          dropdownRef={dropdownRef}
          className="w-80 max-w-[calc(100vw-2rem)] bg-background border border-control-border rounded-sm shadow-md"
        >
          <div className="p-1 border-b border-control-border">
            <SearchInput
              autoFocus
              size="sm"
              placeholder={t("common.filter-by-name")}
              onChange={(e) => void doSearch(e.target.value)}
            />
          </div>
          <ul className="max-h-48 overflow-y-auto py-1">
            {loading && (
              <li className="px-3 py-1 text-sm text-control-placeholder">
                {t("common.loading")}
              </li>
            )}
            {!loading && allOptions.length === 0 && (
              <li className="px-3 py-1 text-sm text-control-placeholder">
                {t("common.no-data")}
              </li>
            )}
            {allOptions.map((o) => (
              <li
                key={o.value}
                className={`px-3 py-1 text-sm cursor-pointer hover:bg-control-bg flex items-center gap-2 ${
                  value.includes(o.value) ? "font-medium" : ""
                }`}
                onMouseDown={() => toggleValue(o.value)}
              >
                <Checkbox
                  checked={value.includes(o.value)}
                  className="pointer-events-none"
                  onCheckedChange={() => {}}
                />
                {o.label}
              </li>
            ))}
          </ul>
        </PortaledDropdown>
      )}
    </div>
  );
}

// ============================================================
// TagInput
// ============================================================

function TagInput({
  value,
  disabled,
  placeholder,
  onChange,
}: {
  value: string[];
  disabled?: boolean;
  placeholder?: string;
  onChange: (value: string[]) => void;
}) {
  const [inputValue, setInputValue] = useState("");

  const addTag = (raw: string) => {
    const tags = raw
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    if (tags.length === 0) return;
    const next = Array.from(new Set([...value, ...tags]));
    onChange(next);
    setInputValue("");
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      addTag(inputValue);
    } else if (e.key === "Backspace" && inputValue === "" && value.length > 0) {
      onChange(value.slice(0, -1));
    }
  };

  const removeTag = (tag: string) => {
    onChange(value.filter((v) => v !== tag));
  };

  return (
    <div
      className={cn(
        VALUE_MULTI_FIELD_CLASS,
        "field-group flex w-full min-w-0 flex-wrap items-center gap-1"
      )}
    >
      {value.map((tag) => (
        <span key={tag} className={VALUE_TAG_CLASS}>
          <span className="min-w-0 truncate">{tag}</span>
          {!disabled && (
            <Button
              type="button"
              appearance="secondary"
              size="xs"
              className="text-control-placeholder hover:text-control-light"
              onClick={() => removeTag(tag)}
            >
              <X className="size-3" />
            </Button>
          )}
        </span>
      ))}
      {!disabled && (
        <Input
          size="xs"
          className="flex-1 min-w-16 h-5 border-0 bg-transparent p-0 text-compact leading-5 shadow-none outline-none placeholder:text-control-placeholder focus:border-0 focus:ring-0"
          placeholder={value.length === 0 ? (placeholder ?? "") : ""}
          value={inputValue}
          disabled={disabled}
          onChange={(e) => setInputValue(e.target.value)}
          onKeyDown={handleKeyDown}
          onBlur={() => {
            if (inputValue) addTag(inputValue);
          }}
        />
      )}
    </div>
  );
}

// ============================================================
// MultiCheckSelect
// ============================================================

function MultiCheckSelect({
  value,
  options,
  renderValue,
  disabled,
  placeholder,
  onChange,
}: {
  value: string[];
  options: { label: string; value: string }[];
  renderValue?: (value: string, fallbackLabel?: string) => ReactNode;
  disabled?: boolean;
  placeholder?: string;
  onChange: (value: string[]) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);

  const allValues = options.map((o) => o.value);
  const allSelected =
    allValues.length > 0 && allValues.every((v) => value.includes(v));
  const anySelected = value.length > 0;

  const getLabelForValue = (v: string) =>
    options.find((o) => o.value === v)?.label ?? v;

  const toggleValue = (v: string) => {
    if (value.includes(v)) {
      onChange(value.filter((x) => x !== v));
    } else {
      onChange([...value, v]);
    }
  };

  const close = useCallback(() => setOpen(false), []);
  useClickOutside([triggerRef, dropdownRef], open, close);

  return (
    <div className="min-w-32">
      <Button
        ref={triggerRef}
        type="button"
        appearance="secondary"
        size="xs"
        className={cn(
          VALUE_MULTI_FIELD_CLASS,
          "h-auto w-full flex-wrap justify-start text-left whitespace-normal hover:bg-control-bg disabled:pointer-events-none"
        )}
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen(!open)}
      >
        {value.length === 0 && (
          <span className="text-control-placeholder">{placeholder}</span>
        )}
        {value.map((v) => (
          <span key={v} className={VALUE_TAG_CLASS}>
            <span className="min-w-0 truncate">
              {renderValue
                ? renderValue(v, getLabelForValue(v))
                : getLabelForValue(v)}
            </span>
            {!disabled && (
              <span
                role="button"
                className="text-control-placeholder hover:text-control-light"
                onMouseDown={(e) => {
                  e.stopPropagation();
                  e.preventDefault();
                  onChange(value.filter((x) => x !== v));
                }}
              >
                <X className="size-3" />
              </span>
            )}
          </span>
        ))}
      </Button>
      {open && (
        <PortaledDropdown
          anchorRef={triggerRef}
          dropdownRef={dropdownRef}
          matchAnchorWidth
          className="bg-background border border-control-border rounded-sm shadow-md py-1 max-h-48 overflow-y-auto"
        >
          <label className="flex items-center gap-2 px-3 py-1.5 text-sm cursor-pointer border-b border-control-border hover:bg-control-bg">
            <Checkbox
              checked={
                allSelected ? true : anySelected ? "indeterminate" : false
              }
              onCheckedChange={(checked) => {
                if (checked) {
                  onChange(allValues);
                } else {
                  onChange([]);
                }
              }}
            />
            {t("common.all")}
          </label>
          {options.map((o) => (
            <label
              key={o.value}
              className="flex items-center gap-2 px-3 py-1.5 text-sm cursor-pointer hover:bg-control-bg"
            >
              <Checkbox
                checked={value.includes(o.value)}
                onCheckedChange={() => toggleValue(o.value)}
              />
              {renderValue ? renderValue(o.value, o.label) : o.label}
            </label>
          ))}
        </PortaledDropdown>
      )}
    </div>
  );
}

// ============================================================
// FactorSelect
// ============================================================

function FactorSelect({
  expr,
  groupPath,
  operandIndex,
}: {
  expr: ConditionExpr;
  groupPath: Path;
  operandIndex: number;
}) {
  const {
    readonly,
    factorList,
    factorOperatorOverrideMap: overrideMap,
  } = useExprEditorCtx();
  const doUpdate = useImmutableUpdate(groupPath);
  const factor = expr.args[0] as Factor;

  useEffect(() => {
    if (factorList.length === 0) return;
    if (!factorList.includes(factor)) {
      doUpdate((group) => {
        const cond = group.args[operandIndex] as ConditionExpr;
        const newFactor = factorList[0];
        (cond.args as unknown[])[0] = newFactor;
        const operators = getOperatorListByFactor(newFactor, overrideMap);
        if (operators.length > 0 && !operators.includes(cond.operator)) {
          cond.operator = operators[0] as ConditionOperator;
        }
        cond.args = buildConditionArgs(
          newFactor,
          cond.operator
        ) as ConditionExpr["args"];
      });
    }
  }, [factor, factorList]);

  return (
    <Select
      value={factor}
      disabled={readonly}
      onValueChange={(val) => {
        doUpdate((group) => {
          const cond = group.args[operandIndex] as ConditionExpr;
          // Reset operator when factor changes
          const newFactor = val as Factor;
          const operators = getOperatorListByFactor(newFactor, overrideMap);
          if (operators.length > 0 && !operators.includes(cond.operator)) {
            cond.operator = operators[0] as ConditionOperator;
          }
          cond.args = buildConditionArgs(
            newFactor,
            cond.operator
          ) as ConditionExpr["args"];
        });
      }}
    >
      <SelectTrigger className="min-w-0 max-w-xs flex-1 basis-32">
        <SelectValue className="truncate">
          {(value: string | null) => value}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        {factorList.map((f) => (
          <SelectItem key={f} value={f}>
            {f}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

// ============================================================
// OperatorSelect
// ============================================================

function OperatorSelect({
  expr,
  groupPath,
  operandIndex,
}: {
  expr: ConditionExpr;
  groupPath: Path;
  operandIndex: number;
}) {
  const { readonly, factorOperatorOverrideMap: overrideMap } =
    useExprEditorCtx();
  const doUpdate = useImmutableUpdate(groupPath);
  const factor = expr.args[0] as Factor;

  const operators = useMemo(
    () => getOperatorListByFactor(factor, overrideMap),
    [factor, overrideMap]
  );

  useEffect(() => {
    if (operators.length === 0) return;
    if (!operators.includes(expr.operator)) {
      doUpdate((group) => {
        const cond = group.args[operandIndex] as ConditionExpr;
        cond.operator = operators[0] as ConditionOperator;
        cond.args = buildConditionArgs(
          cond.args[0] as Factor,
          cond.operator
        ) as ConditionExpr["args"];
      });
    }
  }, [operators, expr.operator]);

  return (
    <Select
      value={expr.operator}
      disabled={readonly}
      onValueChange={(val) => {
        if (val === expr.operator) return;
        doUpdate((group) => {
          const cond = group.args[operandIndex] as ConditionExpr;
          cond.operator = val as ConditionOperator;
          cond.args = buildConditionArgs(
            cond.args[0] as Factor,
            cond.operator
          ) as ConditionExpr["args"];
        });
      }}
    >
      <SelectTrigger className="shrink-0">
        <SelectValue>
          {(value: string | null) =>
            value ? operatorDisplayLabel(value) : null
          }
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        {operators.map((op) => (
          <SelectItem key={op} value={op}>
            {operatorDisplayLabel(op)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

// ============================================================
// ValueInput
// ============================================================

function ValueInput({
  expr,
  groupPath,
  operandIndex,
}: {
  expr: ConditionExpr;
  groupPath: Path;
  operandIndex: number;
}) {
  const { t } = useTranslation();
  const { readonly, optionConfigMap } = useExprEditorCtx();
  const doUpdate = useImmutableUpdate(groupPath);
  const factor = expr.args[0] as Factor;
  const operator = expr.operator;

  const optionConfig = useMemo(
    () => optionConfigMap.get(factor) ?? { options: [] },
    [optionConfigMap, factor]
  );

  const isEnvironment = factor === CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID;
  const renderOptionValue = (value: string, fallbackLabel?: string) => {
    if (isEnvironment) {
      return (
        <EnvironmentLabel
          environmentName={`${environmentNamePrefix}${value}`}
        />
      );
    }
    return fallbackLabel ?? value;
  };

  const hasOption = optionConfig.options.length > 0 || !!optionConfig.search;
  const hasMultiOption = hasOption && optionConfig.supportMultiple !== false;

  type InputType = "INPUT" | "SINGLE-SELECT" | "MULTI-SELECT" | "MULTI-INPUT";

  const isArrayValue = isCollectionOperator(operator);

  let inputType: InputType;
  if (isArrayValue) {
    inputType = hasMultiOption ? "MULTI-SELECT" : "MULTI-INPUT";
  } else if (isStringOperator(operator)) {
    inputType = "INPUT";
  } else if (hasOption) {
    inputType = "SINGLE-SELECT";
  } else {
    inputType = "INPUT";
  }

  const isNumberValue = isNumberFactor(factor);
  const isBooleanValue = isBooleanFactor(factor);

  const getBooleanValue = (): boolean =>
    typeof expr.args[1] === "boolean" ? (expr.args[1] as boolean) : true;
  const setBooleanValue = (v: boolean) => {
    doUpdate((group) => {
      const cond = group.args[operandIndex] as ConditionExpr;
      (cond.args as unknown[])[1] = v;
    });
  };

  const getStringValue = () => {
    const v = expr.args[1];
    if (typeof v === "string") return v;
    if (typeof v === "number") return String(v);
    return "";
  };
  const getNumberValue = () =>
    typeof expr.args[1] === "number" ? expr.args[1] : 0;
  const getArrayValue = (): string[] => {
    if (!Array.isArray(expr.args[1])) return [];
    return (expr.args[1] as unknown[]).map(String);
  };

  const setStringValue = (v: string) => {
    doUpdate((group) => {
      const cond = group.args[operandIndex] as ConditionExpr;
      (cond.args as unknown[])[1] = isNumberFactor(cond.args[0] as Factor)
        ? Number(v)
        : v;
    });
  };
  const setNumberValue = (v: number) => {
    doUpdate((group) => {
      const cond = group.args[operandIndex] as ConditionExpr;
      (cond.args as unknown[])[1] = v;
    });
  };
  const setArrayValue = (v: string[]) => {
    doUpdate((group) => {
      const cond = group.args[operandIndex] as ConditionExpr;
      if (isNumberFactor(cond.args[0] as Factor)) {
        (cond.args as unknown[])[1] = v.map(Number);
      } else {
        (cond.args as unknown[])[1] = v;
      }
    });
  };

  if (inputType === "INPUT") {
    if (isNumberValue) {
      return (
        <Input
          type="number"
          className="w-full"
          value={getNumberValue()}
          disabled={readonly}
          onChange={(e) => setNumberValue(Number(e.target.value))}
          placeholder={t("cel.condition.input-value")}
        />
      );
    }
    if (isBooleanValue) {
      // BooleanFactors (e.g. `request.unmask`) need a boolean value;
      // the default text input would store a string and trip
      // `validateSimpleExpr`'s `typeof value === "boolean"` check,
      // leaving the parent form's submit button permanently disabled.
      return (
        <Select
          value={String(getBooleanValue())}
          disabled={readonly}
          onValueChange={(val) => {
            if (val != null) setBooleanValue(val === "true");
          }}
        >
          <SelectTrigger className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="true">true</SelectItem>
            <SelectItem value="false">false</SelectItem>
          </SelectContent>
        </Select>
      );
    }
    return (
      <Input
        className="w-full"
        value={getStringValue()}
        disabled={readonly}
        onChange={(e) => setStringValue(e.target.value)}
        placeholder={t("cel.condition.input-value")}
      />
    );
  }

  if (inputType === "SINGLE-SELECT") {
    if (optionConfig.search) {
      return (
        <SearchableSelect
          value={getStringValue()}
          optionConfig={optionConfig}
          disabled={readonly}
          placeholder={t("cel.condition.select-value")}
          onChange={setStringValue}
        />
      );
    }
    // BooleanFactors (e.g. `request.unmask`) ship a [true,false] options
    // list with string-typed values. The Select stores whatever the user
    // picks via `setStringValue`, but `validateSimpleExpr` requires
    // `typeof value === "boolean"` for the equality arm — so without
    // this conversion the parent form's submit button stays disabled.
    return (
      <Select
        value={isBooleanValue ? String(getBooleanValue()) : getStringValue()}
        disabled={readonly}
        onValueChange={(val) => {
          if (val == null) return;
          if (isBooleanValue) setBooleanValue(val === "true");
          else setStringValue(val);
        }}
      >
        <SelectTrigger className="w-full">
          <SelectValue placeholder={t("cel.condition.select-value")}>
            {(value: string | null) => {
              if (!value) {
                return (
                  <span className="text-control-placeholder">
                    {t("cel.condition.select-value")}
                  </span>
                );
              }
              const found = optionConfig.options.find((o) => o.value === value);
              return renderOptionValue(value, found?.label);
            }}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {optionConfig.options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {renderOptionValue(o.value, o.label)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  }

  if (inputType === "MULTI-SELECT") {
    if (optionConfig.search) {
      return (
        <MultiSearchableSelect
          value={getArrayValue()}
          optionConfig={optionConfig}
          disabled={readonly}
          placeholder={t("cel.condition.select-value")}
          onChange={setArrayValue}
        />
      );
    }
    return (
      <MultiCheckSelect
        value={getArrayValue()}
        options={optionConfig.options as { label: string; value: string }[]}
        renderValue={isEnvironment ? renderOptionValue : undefined}
        disabled={readonly}
        placeholder={t("cel.condition.select-value")}
        onChange={setArrayValue}
      />
    );
  }

  return (
    <TagInput
      value={getArrayValue()}
      disabled={readonly}
      placeholder={t("cel.condition.input-value-press-enter")}
      onChange={setArrayValue}
    />
  );
}

// ============================================================
// ConditionRow
// ============================================================

function ConditionRow({
  expr,
  groupPath,
  operandIndex,
}: {
  expr: ConditionExpr;
  groupPath: Path;
  operandIndex: number;
}) {
  const { t } = useTranslation();
  const { readonly } = useExprEditorCtx();
  const doUpdate = useImmutableUpdate(groupPath);
  const deleteButton = !readonly && (
    <Button
      type="button"
      appearance="secondary"
      size="sm"
      aria-label={t("common.delete")}
      className="shrink-0 text-control-placeholder hover:text-control hover:bg-control-bg"
      onClick={() =>
        doUpdate((group) => {
          group.args.splice(operandIndex, 1);
        })
      }
    >
      <Trash2 className="size-4" />
    </Button>
  );
  const isValueless = isPresenceOperator(expr.operator);
  const valueInput = isValueless ? null : (
    <ValueInput expr={expr} groupPath={groupPath} operandIndex={operandIndex} />
  );

  return (
    <div className="flex w-full min-w-0 flex-wrap items-center gap-2">
      <FactorSelect
        expr={expr}
        groupPath={groupPath}
        operandIndex={operandIndex}
      />
      <OperatorSelect
        expr={expr}
        groupPath={groupPath}
        operandIndex={operandIndex}
      />
      {isValueless ? (
        deleteButton
      ) : (
        <div className="flex min-w-0 max-w-sm flex-1 basis-48 items-center gap-2">
          <div className="min-w-0 flex-1">{valueInput}</div>
          {deleteButton}
        </div>
      )}
    </div>
  );
}

// ============================================================
// RawStringEditor
// ============================================================

function RawStringEditor({
  expr,
  groupPath,
  operandIndex,
}: {
  expr: RawStringExpr;
  groupPath: Path;
  operandIndex: number;
}) {
  const { readonly } = useExprEditorCtx();
  const doUpdate = useImmutableUpdate(groupPath);

  return (
    <div className="flex w-full min-w-0 items-start gap-x-1">
      <Textarea
        size="xs"
        className="min-w-0 flex-1 min-h-16 max-h-24 px-2 py-1 text-sm rounded-xs border border-control-border bg-background resize-y disabled:opacity-50"
        placeholder="Enter raw CEL expression"
        value={expr.content}
        disabled={readonly}
        rows={2}
        onChange={(e) => {
          const newContent = e.target.value;
          doUpdate((group) => {
            const raw = group.args[operandIndex] as RawStringExpr;
            raw.content = newContent;
          });
        }}
      />
      {!readonly && (
        <Button
          type="button"
          appearance="secondary"
          size="sm"
          className="shrink-0 text-control-placeholder hover:text-control hover:bg-control-bg"
          onClick={() =>
            doUpdate((group) => {
              group.args.splice(operandIndex, 1);
            })
          }
        >
          <Trash2 className="size-3.5" />
        </Button>
      )}
    </div>
  );
}

// ============================================================
// ConditionGroup (recursive)
// ============================================================

function ConditionGroup({
  expr,
  root = false,
  groupPath,
  operandIndex,
}: {
  expr: ConditionGroupExpr;
  root?: boolean;
  groupPath: Path;
  operandIndex?: number;
}) {
  const { t } = useTranslation();
  const {
    readonly,
    factorList,
    enableRawExpression,
    factorOperatorOverrideMap: overrideMap,
    askAgent,
  } = useExprEditorCtx();

  // For root, groupPath is []; for nested groups, it includes the operandIndex
  const selfPath = root ? groupPath : [...groupPath, operandIndex!];
  const doUpdate = useImmutableUpdate(selfPath);
  const parentDoUpdate = useImmutableUpdate(groupPath);

  const operator = expr.operator;
  const args = expr.args;

  const logicalLabel = (op: string) => {
    if (op === "_&&_") return "and";
    if (op === "_||_") return "or";
    return op;
  };

  const addCondition = () => {
    const factor = factorList[0];
    if (!factor) return;
    const operators = getOperatorListByFactor(factor, overrideMap);
    const op = operators[0] as ConditionOperator | undefined;
    if (!op) return;
    doUpdate((group) => {
      group.args.push({
        type: ExprType.Condition,
        operator: op,
        args: buildConditionArgs(factor, op),
      } as ConditionExpr);
    });
  };

  const addConditionGroup = () => {
    doUpdate((group) => {
      group.args.push({
        type: ExprType.ConditionGroup,
        operator: LogicalOperatorList[0],
        args: [],
      });
    });
  };

  const addRawString = () => {
    doUpdate((group) => {
      group.args.push({
        type: ExprType.RawString,
        content: "",
      });
    });
  };

  return (
    <div
      className={cn(
        "flex w-full min-w-0 flex-col gap-y-2 py-0.5",
        !root && "border rounded-xs bg-control-bg"
      )}
    >
      {!root && (
        <div className="pl-2.5 pr-1 text-control-light flex items-center">
          <div className="min-w-0 flex-1">
            {args.length > 0 ? (
              <>
                {operator === "_||_" && (
                  <span>{t("cel.condition.group.or.description")}</span>
                )}
                {operator === "_&&_" && (
                  <span>{t("cel.condition.group.and.description")}</span>
                )}
              </>
            ) : (
              <span className="inline-flex items-center">
                {t("cel.condition.add-condition-in-group-placeholder", {
                  plus: "+",
                })}
              </span>
            )}
          </div>
          {!readonly && (
            <div className="flex items-center justify-end">
              <Button
                type="button"
                appearance="secondary"
                size="xs"
                className="hover:bg-control-bg"
                onClick={() =>
                  parentDoUpdate((group) => {
                    group.args.splice(operandIndex!, 1);
                  })
                }
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          )}
        </div>
      )}

      {root && args.length === 0 && (
        <div className="text-control-light text-sm">
          {t("cel.condition.add-root-condition-placeholder")}
        </div>
      )}

      {args.map((operand, i) => (
        <div
          key={i}
          className={cn(
            "flex w-full min-w-0 flex-col items-start gap-2",
            !root && "px-1"
          )}
        >
          {(!root || i > 0) && (
            <div className="w-14 shrink-0">
              {i === 0 ? (
                <div className="pl-1.5 h-8 flex items-center text-control text-sm">
                  Where
                </div>
              ) : i === 1 ? (
                <Select
                  value={operator}
                  disabled={readonly}
                  onValueChange={(val) => {
                    doUpdate((group) => {
                      group.operator = val as LogicalOperator;
                    });
                  }}
                >
                  <SelectTrigger size="sm" className="shrink-0">
                    <SelectValue>
                      {(value: string | null) =>
                        value ? logicalLabel(value) : null
                      }
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="_&&_">{logicalLabel("_&&_")}</SelectItem>
                    <SelectItem value="_||_">{logicalLabel("_||_")}</SelectItem>
                  </SelectContent>
                </Select>
              ) : (
                <div className="pl-2 h-8 flex items-center text-control text-sm lowercase">
                  {logicalLabel(operator)}
                </div>
              )}
            </div>
          )}
          <div className="flex w-full min-w-0 flex-1 flex-col gap-y-1">
            {isConditionGroupExpr(operand) && (
              <ConditionGroup
                key={i}
                expr={operand}
                groupPath={selfPath}
                operandIndex={i}
              />
            )}
            {isConditionExpr(operand) && (
              <ConditionRow
                expr={operand}
                groupPath={selfPath}
                operandIndex={i}
              />
            )}
            {isRawStringExpr(operand) && (
              <RawStringEditor
                expr={operand}
                groupPath={selfPath}
                operandIndex={i}
              />
            )}
          </div>
        </div>
      ))}

      {!root && !readonly && (
        <div className="flex flex-wrap gap-2 pl-1.5 pb-1">
          <Button
            type="button"
            appearance="secondary"
            size="md"
            className="h-auto gap-1 px-1.5 py-0.5 text-sm text-control-light hover:bg-control-bg"
            disabled={readonly}
            onClick={addCondition}
          >
            <Plus className="size-4" />
            {t("cel.condition.add")}
          </Button>
          <Button
            type="button"
            appearance="secondary"
            size="md"
            className="h-auto gap-1 px-1.5 py-0.5 text-sm text-control-light hover:bg-control-bg"
            disabled={readonly}
            onClick={addRawString}
          >
            <Plus className="size-4" />
            {t("cel.condition.add-raw-expression")}
          </Button>
        </div>
      )}

      {root && !readonly && (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            appearance="secondary"
            size="md"
            className="h-auto gap-1 px-1.5 py-0.5 text-sm hover:bg-control-bg"
            disabled={readonly}
            onClick={addCondition}
          >
            <Plus className="size-4" />
            {t("cel.condition.add")}
          </Button>
          <Button
            type="button"
            appearance="secondary"
            size="md"
            className="h-auto gap-1 px-1.5 py-0.5 text-sm hover:bg-control-bg"
            disabled={readonly}
            onClick={addConditionGroup}
          >
            <Plus className="size-4" />
            {t("cel.condition.add-group")}
            <Tooltip content={t("cel.condition.group.tooltip")}>
              <HelpCircle className="ml-1 size-3 text-control-placeholder" />
            </Tooltip>
          </Button>
          {enableRawExpression && (
            <Button
              type="button"
              appearance="secondary"
              size="md"
              className="h-auto gap-1 px-1.5 py-0.5 text-sm hover:bg-control-bg"
              disabled={readonly}
              onClick={addRawString}
            >
              <Plus className="size-4" />
              {t("cel.condition.add-raw-expression")}
            </Button>
          )}
          <AgentExpressionHelpButton onClick={askAgent} />
        </div>
      )}
    </div>
  );
}

// ============================================================
// ExprEditor (public API)
// ============================================================

export interface ExprEditorProps {
  expr: ConditionGroupExpr;
  readonly?: boolean;
  bordered?: boolean;
  enableRawExpression?: boolean;
  guardClassificationUpperBound?: boolean;
  factorList: Factor[];
  optionConfigMap?: Map<Factor, OptionConfig>;
  factorOperatorOverrideMap?: Map<Factor, Operator[]>;
  onUpdate: (expr: ConditionGroupExpr) => void;
}

function buildAgentExpressionPrompt(
  factorList: Factor[],
  rawMode: boolean,
  t: TFunction,
  overrideMap: Map<Factor, Operator[]> | undefined,
  allowRaw: boolean
) {
  const availableFactors =
    factorList.length > 0
      ? factorList.join(", ")
      : t("cel.agent-help.no-attributes");
  const mode = rawMode
    ? t("cel.agent-help.mode-raw")
    : t("cel.agent-help.mode-selector");
  return [
    t("cel.agent-help.starter", { mode, attributes: availableFactors }),
    t("cel.agent-help.selector-instructions", {
      capabilities: buildSelectorCapabilities(factorList, overrideMap),
      allowRaw,
    }),
  ].join("\n\n");
}

function AgentExpressionHelpButton({ onClick }: { onClick: () => void }) {
  const { t } = useTranslation();
  const label = t("cel.agent-help.ask-tooltip", {
    defaultValue: "Ask Agent to help build this expression",
  });

  return (
    <Tooltip content={label}>
      <AgentHelpButton iconOnly size="sm" onClick={onClick}>
        {label}
      </AgentHelpButton>
    </Tooltip>
  );
}

export function ExprEditor({
  expr,
  readonly = false,
  bordered = true,
  enableRawExpression = true,
  guardClassificationUpperBound = false,
  factorList,
  optionConfigMap = new Map(),
  factorOperatorOverrideMap: overrideMap,
  onUpdate,
}: ExprEditorProps) {
  const { t } = useTranslation();
  const onUpdateRef = useRef(onUpdate);
  onUpdateRef.current = onUpdate;
  const selectorConfigRef = useRef({
    factorList,
    overrideMap,
    guardClassificationUpperBound,
  });
  selectorConfigRef.current = {
    factorList,
    overrideMap,
    guardClassificationUpperBound,
  };
  const unregisterExpressionTargetsRef = useRef(new Map<string, () => void>());
  const editSessionRef = useRef({ readonly });

  // Changing editability revokes registered handoffs and in-flight validations.
  useLayoutEffect(() => {
    editSessionRef.current = { readonly };
    return () => {
      editSessionRef.current = { readonly: true };
      for (const unregister of unregisterExpressionTargetsRef.current.values()) {
        unregister();
      }
      unregisterExpressionTargetsRef.current.clear();
    };
  }, [readonly]);

  const applyAgentExpression = useCallback(
    async (expression: string, mode: AgentExpressionDraftMode) => {
      const editSession = editSessionRef.current;
      const isEditable = () =>
        !editSession.readonly && editSessionRef.current === editSession;
      const isSupportedSelector = (selector: ConditionGroupExpr) => {
        const config = selectorConfigRef.current;
        return canRenderAsSelector(
          selector,
          config.factorList,
          config.overrideMap
        );
      };
      if (!isEditable()) return false;
      try {
        const [parsed] = await batchConvertCELStringToParsedExpr([expression]);
        if (!parsed?.exprKind?.case || !isEditable()) return false;
        if (mode === "raw") {
          onUpdateRef.current({
            type: ExprType.ConditionGroup,
            operator: "_&&_",
            args: [{ type: ExprType.RawString, content: expression }],
          });
        } else {
          const guardUpperBound =
            selectorConfigRef.current.guardClassificationUpperBound;
          const selector = wrapAsGroup(
            resolveCELExpr(parsed, {
              collapseClassificationUpperBoundGuard: guardUpperBound,
            })
          );
          if (!isSupportedSelector(selector)) {
            throw new DraftHandoffBlockedError(
              "The expression cannot be represented safely by this selector."
            );
          }
          const rebuilt = await buildCELExpr(selector, {
            guardClassificationUpperBound: guardUpperBound,
          });
          if (!rebuilt?.exprKind?.case || !isEditable()) return false;
          const [originalCEL, rebuiltCEL] =
            await batchConvertParsedExprToCELString([parsed, rebuilt]);
          if (!originalCEL || !rebuiltCEL || !isEditable()) {
            return false;
          }
          if (originalCEL !== rebuiltCEL || !isSupportedSelector(selector)) {
            throw new DraftHandoffBlockedError(
              "The expression cannot be represented safely by this selector."
            );
          }
          onUpdateRef.current(selector);
        }
        return true;
      } catch (error) {
        if (error instanceof DraftHandoffBlockedError) throw error;
        return false;
      }
    },
    []
  );

  const askAgent = useCallback(() => {
    const editSession = editSessionRef.current;
    if (editSession.readonly) return;
    const rawMode = expr.args.length === 1 && isRawStringExpr(expr.args[0]);
    openAgentWithPrompt(
      buildAgentExpressionPrompt(
        factorList,
        rawMode,
        t,
        overrideMap,
        enableRawExpression
      ),
      undefined,
      (chatId) => {
        if (editSessionRef.current !== editSession) return;
        unregisterExpressionTargetsRef.current.get(chatId)?.();
        unregisterExpressionTargetsRef.current.set(
          chatId,
          registerAgentExpressionTarget(chatId, applyAgentExpression, {
            allowRaw: enableRawExpression,
          })
        );
      }
    );
  }, [
    applyAgentExpression,
    enableRawExpression,
    expr,
    factorList,
    overrideMap,
    t,
  ]);

  const ctxValue: ExprEditorContextValue = useMemo(
    () => ({
      readonly,
      enableRawExpression,
      factorList,
      optionConfigMap,
      factorOperatorOverrideMap: overrideMap,
      root: expr,
      onUpdate,
      askAgent,
    }),
    [
      readonly,
      enableRawExpression,
      factorList,
      optionConfigMap,
      overrideMap,
      expr,
      onUpdate,
      askAgent,
    ]
  );

  return (
    <ExprEditorContext.Provider value={ctxValue}>
      <div
        className={cn(
          "bb-risk-expr-editor w-full min-w-0 text-sm",
          bordered && "rounded-sm border border-control-border p-3"
        )}
      >
        <ConditionGroup expr={expr} root groupPath={[]} />
      </div>
    </ExprEditorContext.Provider>
  );
}

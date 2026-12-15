import { create } from "@bufbuild/protobuf";
import { Trash2 } from "lucide-react";
import { useEffect, useId, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Separator } from "@/components/ui/separator";
import {
  getMaskingType,
  type MaskingType,
} from "@/lib/sensitive-data/components-utils";
import { cn } from "@/lib/utils";
import type { Algorithm } from "@/types/proto-es/v1/setting_service_pb";
import {
  Algorithm_FullMaskSchema,
  Algorithm_InnerOuterMask_MaskType,
  Algorithm_InnerOuterMaskSchema,
  Algorithm_MD5MaskSchema,
  Algorithm_RangeMask_SliceSchema,
  Algorithm_RangeMaskSchema,
  Algorithm_SHA256MaskSchema,
  AlgorithmSchema,
} from "@/types/proto-es/v1/setting_service_pb";

export interface RangeMaskSlice {
  start: number;
  end: number;
  substitution: string;
}

interface RangeMaskSliceDraft extends RangeMaskSlice {
  startText: string;
  endText: string;
}

function toSliceDraft(slice: RangeMaskSlice): RangeMaskSliceDraft {
  return {
    ...slice,
    startText: String(slice.start),
    endText: String(slice.end),
  };
}

function parseSliceBound(raw: string): number {
  const trimmed = raw.trim();
  if (!/^-?\d+(\.\d+)?$/.test(trimmed)) return Number.NaN;
  return Number(trimmed);
}

export const DEFAULT_FULL_MASK_SUBSTITUTION = "******";
const MAX_SUBSTITUTION_BYTES = 16;
const INT32_MIN = -(2 ** 31);
const INT32_MAX = 2 ** 31 - 1;
const utf8Encoder = new TextEncoder();

function utf8ByteLength(value: string): number {
  return utf8Encoder.encode(value).length;
}

function isInt32(value: number): boolean {
  return Number.isInteger(value) && value >= INT32_MIN && value <= INT32_MAX;
}

/**
 * Mirrors the backend's ValidateRangeSliceBounds. A negative bound counts from
 * the end of the value, so `start >= 0, end < 0` and `start < end < 0` are valid.
 */
export function isValidRangeSliceBounds(start: number, end: number): boolean {
  if (!isInt32(start) || !isInt32(end)) return false;
  if (start >= 0 === end >= 0) return start < end;
  return start >= 0;
}

// Slices can only be compared when both bounds of both slices are anchored to
// the same end of the value; otherwise overlap depends on the value's length.
function rangeSlicesOverlap(a: RangeMaskSlice, b: RangeMaskSlice): boolean {
  const anchor = (s: RangeMaskSlice) =>
    s.start >= 0 && s.end >= 0
      ? "head"
      : s.start < 0 && s.end < 0
        ? "tail"
        : "";
  const anchorA = anchor(a);
  if (!anchorA || anchorA !== anchor(b)) return false;
  return a.start < b.end && b.start < a.end;
}

export type RangeMaskSliceError =
  | ""
  | "slice-required"
  | "slice-invalid-number"
  | "slice-overlap"
  | "substitution-required"
  | "substitution-length";

export function validateRangeMaskSlices(
  slices: RangeMaskSlice[]
): RangeMaskSliceError {
  if (slices.length === 0) return "slice-required";
  for (let i = 0; i < slices.length; i++) {
    const slice = slices[i];
    if (!isValidRangeSliceBounds(slice.start, slice.end)) {
      return "slice-invalid-number";
    }
    for (let j = 0; j < i; j++) {
      if (rangeSlicesOverlap(slice, slices[j])) return "slice-overlap";
    }
    if (!slice.substitution) return "substitution-required";
    if (utf8ByteLength(slice.substitution) > MAX_SUBSTITUTION_BYTES) {
      return "substitution-length";
    }
  }
  return "";
}

/** Appends a one-character slice right after the furthest head-anchored slice. */
export function nextRangeMaskSlice(slices: RangeMaskSlice[]): RangeMaskSlice {
  const start = Math.max(
    0,
    ...slices.filter((s) => s.end >= 0).map((s) => s.end)
  );
  return { start, end: start + 1, substitution: "*" };
}

export function createDefaultFullMaskAlgorithm(): Algorithm {
  return create(AlgorithmSchema, {
    mask: {
      case: "fullMask",
      value: create(Algorithm_FullMaskSchema, {
        substitution: DEFAULT_FULL_MASK_SUBSTITUTION,
      }),
    },
  });
}

export interface MaskingAlgorithmChange {
  algorithm: Algorithm;
  errorMessage: string;
  maskingType: MaskingType;
  /**
   * True when the displayed draft has an edit that serializes identically to
   * the stored algorithm (e.g. clearing an empty stored full-mask default, or
   * typing a non-integer range bound that falls back to 0 in proto serialization).
   */
  hasUnserializedDraft?: boolean;
}

export interface MaskingAlgorithmFieldsProps {
  initialAlgorithm?: Algorithm;
  /**
   * Offer MD5 only when editing an existing legacy MD5 algorithm.
   * Defaults to true iff `initialAlgorithm` is already an `md5Mask`.
   */
  allowMd5?: boolean;
  disabled?: boolean;
  submitted?: boolean;
  onMaskingTypeChange?: (type: MaskingType) => void;
  onChange: (next: MaskingAlgorithmChange) => void;
}

export function MaskingAlgorithmFields({
  initialAlgorithm,
  allowMd5,
  disabled = false,
  submitted = false,
  onMaskingTypeChange: onMaskingTypeChangeProp,
  onChange,
}: MaskingAlgorithmFieldsProps) {
  const { t } = useTranslation();
  const idPrefix = useId();
  const isEditingMd5 = initialAlgorithm?.mask?.case === "md5Mask";
  const showMd5Option = allowMd5 ?? isEditingMd5;

  const initialType = getMaskingType(initialAlgorithm) ?? "full-mask";

  const [maskingType, setMaskingType] = useState<MaskingType>(initialType);
  const storedFullMaskSubstitution =
    initialAlgorithm?.mask?.case === "fullMask"
      ? initialAlgorithm.mask.value.substitution
      : undefined;
  // An empty stored substitution means the backend default, so show the
  // effective value without treating the unedited form as changed.
  const [fullMaskSubstitution, setFullMaskSubstitution] = useState(
    storedFullMaskSubstitution || DEFAULT_FULL_MASK_SUBSTITUTION
  );
  const [rangeMaskSlices, setRangeMaskSlices] = useState<RangeMaskSliceDraft[]>(
    initialAlgorithm?.mask?.case === "rangeMask"
      ? initialAlgorithm.mask.value.slices.map((s) =>
          toSliceDraft({
            start: s.start,
            end: s.end,
            substitution: s.substitution,
          })
        )
      : [toSliceDraft({ start: 0, end: 1, substitution: "*" })]
  );
  const [md5Salt, setMd5Salt] = useState(
    initialAlgorithm?.mask?.case === "md5Mask"
      ? (initialAlgorithm.mask.value.salt ?? "")
      : ""
  );
  const [innerOuterType, setInnerOuterType] = useState(
    initialAlgorithm?.mask?.case === "innerOuterMask"
      ? initialAlgorithm.mask.value.type
      : Algorithm_InnerOuterMask_MaskType.INNER
  );
  const [innerOuterPrefix, setInnerOuterPrefix] = useState<number | null>(
    initialAlgorithm?.mask?.case === "innerOuterMask"
      ? initialAlgorithm.mask.value.prefixLen
      : 0
  );
  const [innerOuterSuffix, setInnerOuterSuffix] = useState<number | null>(
    initialAlgorithm?.mask?.case === "innerOuterMask"
      ? initialAlgorithm.mask.value.suffixLen
      : 0
  );
  const [innerOuterSubstitution, setInnerOuterSubstitution] = useState(
    initialAlgorithm?.mask?.case === "innerOuterMask"
      ? (initialAlgorithm.mask.value.substitution ?? "*")
      : "*"
  );

  // Validation errors only appear after the user blurs a field or attempts to submit.
  const [touched, setTouched] = useState<Record<string, boolean>>({});

  const markTouched = (field: string) => {
    setTouched((prev) => (prev[field] ? prev : { ...prev, [field]: true }));
  };

  const maskingTypeOptions = useMemo(() => {
    const options: { value: MaskingType; label: string; legacy?: boolean }[] = [
      {
        value: "full-mask",
        label: t("settings.sensitive-data.algorithms.full-mask.self"),
      },
      {
        value: "range-mask",
        label: t("settings.sensitive-data.algorithms.range-mask.self"),
      },
      {
        value: "inner-outer-mask",
        label: t("settings.sensitive-data.algorithms.inner-outer-mask.self"),
      },
      {
        value: "sha256-mask",
        label: t("settings.sensitive-data.algorithms.sha256-mask.self"),
      },
    ];
    if (showMd5Option) {
      options.push({
        value: "md5-mask",
        label: t("settings.sensitive-data.algorithms.md5-mask.self"),
        legacy: true,
      });
    }
    return options;
  }, [showMd5Option, t]);

  const handleMaskingTypeChange = (type: MaskingType) => {
    if (disabled) return;
    setMaskingType(type);
    onMaskingTypeChangeProp?.(type);
  };

  const rangeMaskErrorMessage = useMemo(() => {
    switch (validateRangeMaskSlices(rangeMaskSlices)) {
      case "slice-required":
        return t("settings.sensitive-data.algorithms.error.slice-required");
      case "slice-invalid-number":
        return t(
          "settings.sensitive-data.algorithms.error.slice-invalid-number"
        );
      case "slice-overlap":
        return t("settings.sensitive-data.algorithms.error.slice-overlap");
      case "substitution-required":
        return t(
          "settings.sensitive-data.algorithms.error.substitution-required"
        );
      case "substitution-length":
        return t(
          "settings.sensitive-data.algorithms.error.substitution-length"
        );
      case "":
        return "";
    }
  }, [rangeMaskSlices, t]);

  const errorMessage = useMemo(() => {
    switch (maskingType) {
      case "full-mask":
        if (!fullMaskSubstitution)
          return t(
            "settings.sensitive-data.algorithms.error.substitution-required"
          );
        if (utf8ByteLength(fullMaskSubstitution) > MAX_SUBSTITUTION_BYTES)
          return t(
            "settings.sensitive-data.algorithms.error.substitution-length"
          );
        return "";
      case "md5-mask":
        if (!md5Salt)
          return t("settings.sensitive-data.algorithms.error.salt-required");
        return "";
      case "range-mask":
        return rangeMaskErrorMessage;
      case "inner-outer-mask": {
        const prefix = Math.floor(innerOuterPrefix ?? 0);
        const suffix = Math.floor(innerOuterSuffix ?? 0);
        if (
          innerOuterType === Algorithm_InnerOuterMask_MaskType.OUTER &&
          prefix <= 0 &&
          suffix <= 0
        ) {
          return t(
            "settings.sensitive-data.algorithms.error.outer-margin-required"
          );
        }
        if (!innerOuterSubstitution)
          return t(
            "settings.sensitive-data.algorithms.error.substitution-required"
          );
        if (utf8ByteLength(innerOuterSubstitution) > MAX_SUBSTITUTION_BYTES)
          return t(
            "settings.sensitive-data.algorithms.error.substitution-length"
          );
        return "";
      }
      case "sha256-mask":
        return "";
    }
  }, [
    maskingType,
    fullMaskSubstitution,
    md5Salt,
    rangeMaskErrorMessage,
    innerOuterType,
    innerOuterPrefix,
    innerOuterSuffix,
    innerOuterSubstitution,
    t,
  ]);

  const builtAlgorithm = useMemo((): Algorithm => {
    switch (maskingType) {
      case "full-mask":
        return create(AlgorithmSchema, {
          mask: {
            case: "fullMask",
            value: create(Algorithm_FullMaskSchema, {
              substitution:
                storedFullMaskSubstitution === "" &&
                fullMaskSubstitution === DEFAULT_FULL_MASK_SUBSTITUTION
                  ? ""
                  : fullMaskSubstitution,
            }),
          },
        });
      case "range-mask":
        return create(AlgorithmSchema, {
          mask: {
            case: "rangeMask",
            value: create(Algorithm_RangeMaskSchema, {
              slices: rangeMaskSlices.map((s) =>
                create(Algorithm_RangeMask_SliceSchema, {
                  start: Number.isSafeInteger(s.start) ? s.start : 0,
                  end: Number.isSafeInteger(s.end) ? s.end : 0,
                  substitution: s.substitution,
                })
              ),
            }),
          },
        });
      case "md5-mask":
        return create(AlgorithmSchema, {
          mask: {
            case: "md5Mask",
            value: create(Algorithm_MD5MaskSchema, { salt: md5Salt }),
          },
        });
      case "inner-outer-mask":
        return create(AlgorithmSchema, {
          mask: {
            case: "innerOuterMask",
            value: create(Algorithm_InnerOuterMaskSchema, {
              type: innerOuterType,
              // Proto field is int32 — floor any fractional input defensively.
              prefixLen: Math.floor(innerOuterPrefix ?? 0),
              suffixLen: Math.floor(innerOuterSuffix ?? 0),
              substitution: innerOuterSubstitution,
            }),
          },
        });
      case "sha256-mask":
        return create(AlgorithmSchema, {
          mask: {
            case: "sha256Mask",
            value: create(Algorithm_SHA256MaskSchema, {}),
          },
        });
    }
  }, [
    maskingType,
    storedFullMaskSubstitution,
    fullMaskSubstitution,
    rangeMaskSlices,
    md5Salt,
    innerOuterType,
    innerOuterPrefix,
    innerOuterSuffix,
    innerOuterSubstitution,
  ]);

  const hasUnserializedDraft =
    (maskingType === "full-mask" &&
      storedFullMaskSubstitution === "" &&
      fullMaskSubstitution === "") ||
    (maskingType === "range-mask" &&
      rangeMaskSlices.some(
        (s) => !Number.isSafeInteger(s.start) || !Number.isSafeInteger(s.end)
      ));

  useEffect(() => {
    onChange({
      algorithm: builtAlgorithm,
      errorMessage,
      maskingType,
      hasUnserializedDraft,
    });
  }, [
    builtAlgorithm,
    errorMessage,
    maskingType,
    hasUnserializedDraft,
    onChange,
  ]);

  const updateSlice = (index: number, patch: Partial<RangeMaskSliceDraft>) => {
    setRangeMaskSlices((prev) => {
      const next = [...prev];
      next[index] = { ...next[index], ...patch };
      return next;
    });
  };

  const fullMaskInputId = `${idPrefix}-full-substitution`;
  const fullMaskErrorId = `${idPrefix}-full-error`;
  const rangeMaskErrorId = `${idPrefix}-range-error`;
  const md5SaltInputId = `${idPrefix}-md5-salt`;
  const md5ErrorId = `${idPrefix}-md5-error`;
  const innerOuterPrefixId = `${idPrefix}-io-prefix`;
  const innerOuterSuffixId = `${idPrefix}-io-suffix`;
  const innerOuterSubId = `${idPrefix}-io-substitution`;
  const innerOuterErrorId = `${idPrefix}-io-error`;

  const showFullMaskError =
    maskingType === "full-mask" &&
    (submitted || touched.fullMaskSubstitution) &&
    !!errorMessage;
  const showMd5Error =
    maskingType === "md5-mask" &&
    (submitted || touched.md5Salt) &&
    !!errorMessage;
  const showRangeError =
    maskingType === "range-mask" &&
    (submitted || touched.rangeMask) &&
    !!rangeMaskErrorMessage;
  const showInnerOuterError =
    maskingType === "inner-outer-mask" &&
    (submitted ||
      touched.innerOuterSubstitution ||
      touched.innerOuterMargins) &&
    !!errorMessage;

  return (
    <FormFieldGroup density="compact">
      <FormField
        title={
          <>
            {t("settings.sensitive-data.algorithms.table.masking-type")}
            <span className="ml-0.5 text-error">*</span>
          </>
        }
        spacing="section"
      >
        <RadioGroup
          aria-label={t(
            "settings.sensitive-data.algorithms.table.masking-type"
          )}
          className="grid grid-cols-2 items-stretch gap-2"
          disabled={disabled}
          value={maskingType}
          onValueChange={(value) =>
            handleMaskingTypeChange(value as MaskingType)
          }
        >
          {maskingTypeOptions.map((opt) => (
            <RadioGroupItem
              key={opt.value}
              value={opt.value}
              disabled={disabled}
              className={cn(
                "rounded-sm border border-control-border px-3 py-2.5 select-none transition-colors",
                "has-[>[role=radio]:not([data-checked])]:hover:bg-control-bg",
                "has-[[data-checked]]:border-accent has-[[data-checked]]:bg-accent/10"
              )}
              contentClassName="flex min-w-0 flex-1 items-center gap-2"
            >
              <span className="truncate font-medium text-main">
                {opt.label}
              </span>
              {opt.legacy && (
                <Badge variant="attention" className="ml-auto shrink-0">
                  {t("settings.sensitive-data.algorithms.legacy")}
                </Badge>
              )}
            </RadioGroupItem>
          ))}
        </RadioGroup>
      </FormField>

      <Separator />

      {maskingType === "full-mask" && (
        <FormField
          title={
            <FormLabel htmlFor={fullMaskInputId}>
              {t("settings.sensitive-data.algorithms.full-mask.substitution")}
              <span className="ml-0.5 text-error">*</span>
            </FormLabel>
          }
          description={t(
            "settings.sensitive-data.algorithms.full-mask.substitution-label"
          )}
        >
          <Input
            id={fullMaskInputId}
            value={fullMaskSubstitution}
            disabled={disabled}
            aria-invalid={showFullMaskError || undefined}
            aria-describedby={showFullMaskError ? fullMaskErrorId : undefined}
            placeholder={t(
              "settings.sensitive-data.algorithms.full-mask.substitution"
            )}
            onChange={(e) => setFullMaskSubstitution(e.target.value)}
            onBlur={() => markTouched("fullMaskSubstitution")}
          />
          {showFullMaskError && (
            <FormError id={fullMaskErrorId}>{errorMessage}</FormError>
          )}
        </FormField>
      )}

      {maskingType === "range-mask" && (
        <div className="flex flex-col gap-4">
          <p className="text-sm text-control-light">
            {t("settings.sensitive-data.algorithms.range-mask.label")}
          </p>
          {rangeMaskSlices.map((slice, i) => {
            const startId = `${idPrefix}-slice-start-${i}`;
            const endId = `${idPrefix}-slice-end-${i}`;
            const subId = `${idPrefix}-slice-sub-${i}`;
            return (
              <div key={i} className="flex items-end gap-2">
                <div className="flex flex-col gap-1.5">
                  <FormLabel htmlFor={startId}>
                    {t(
                      "settings.sensitive-data.algorithms.range-mask.slice-start"
                    )}
                    <span className="ml-0.5 text-error">*</span>
                  </FormLabel>
                  <Input
                    id={startId}
                    type="text"
                    inputMode="numeric"
                    value={slice.startText}
                    disabled={disabled}
                    className="w-20"
                    aria-invalid={showRangeError || undefined}
                    aria-describedby={
                      showRangeError ? rangeMaskErrorId : undefined
                    }
                    onChange={(e) => {
                      const startText = e.target.value;
                      const start = parseSliceBound(startText);
                      // Keep a head-anchored slice non-empty while typing;
                      // tail-anchored ends are left as the user set them.
                      const bumpEnd =
                        Number.isInteger(start) &&
                        start >= 0 &&
                        Number.isInteger(slice.end) &&
                        slice.end >= 0 &&
                        slice.end <= start;
                      updateSlice(i, {
                        start,
                        startText,
                        ...(bumpEnd
                          ? { end: start + 1, endText: String(start + 1) }
                          : {}),
                      });
                    }}
                    onBlur={() => markTouched("rangeMask")}
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <FormLabel htmlFor={endId}>
                    {t(
                      "settings.sensitive-data.algorithms.range-mask.slice-end"
                    )}
                    <span className="ml-0.5 text-error">*</span>
                  </FormLabel>
                  <Input
                    id={endId}
                    type="text"
                    inputMode="numeric"
                    value={slice.endText}
                    disabled={disabled}
                    className="w-20"
                    aria-invalid={showRangeError || undefined}
                    aria-describedby={
                      showRangeError ? rangeMaskErrorId : undefined
                    }
                    onChange={(e) => {
                      const endText = e.target.value;
                      updateSlice(i, {
                        end: parseSliceBound(endText),
                        endText,
                      });
                    }}
                    onBlur={() => markTouched("rangeMask")}
                  />
                </div>
                <div className="flex flex-1 flex-col gap-1.5">
                  <FormLabel htmlFor={subId}>
                    {t(
                      "settings.sensitive-data.algorithms.range-mask.substitution"
                    )}
                    <span className="ml-0.5 text-error">*</span>
                  </FormLabel>
                  <Input
                    id={subId}
                    value={slice.substitution}
                    disabled={disabled}
                    aria-invalid={showRangeError || undefined}
                    aria-describedby={
                      showRangeError ? rangeMaskErrorId : undefined
                    }
                    onChange={(e) =>
                      updateSlice(i, { substitution: e.target.value })
                    }
                    onBlur={() => markTouched("rangeMask")}
                  />
                </div>
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  disabled={disabled}
                  aria-label={t("common.delete")}
                  className="shrink-0 text-error hover:bg-error/10"
                  onClick={() => {
                    markTouched("rangeMask");
                    setRangeMaskSlices((prev) =>
                      prev.filter((_, idx) => idx !== i)
                    );
                  }}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            );
          })}
          {showRangeError && (
            <FormError id={rangeMaskErrorId}>{rangeMaskErrorMessage}</FormError>
          )}
          <Button
            type="button"
            appearance="outline"
            disabled={disabled}
            className="ml-auto"
            onClick={() =>
              setRangeMaskSlices((prev) => [
                ...prev,
                toSliceDraft(nextRangeMaskSlice(prev)),
              ])
            }
          >
            {t("common.add")}
          </Button>
        </div>
      )}

      {maskingType === "md5-mask" && (
        <FormField
          title={
            <FormLabel htmlFor={md5SaltInputId}>
              {t("settings.sensitive-data.algorithms.md5-mask.salt")}
              <span className="ml-0.5 text-error">*</span>
            </FormLabel>
          }
          description={t(
            "settings.sensitive-data.algorithms.md5-mask.salt-label"
          )}
        >
          <Input
            id={md5SaltInputId}
            data-agent-sensitive
            value={md5Salt}
            disabled={disabled}
            aria-invalid={showMd5Error || undefined}
            aria-describedby={showMd5Error ? md5ErrorId : undefined}
            placeholder={t("settings.sensitive-data.algorithms.md5-mask.salt")}
            onChange={(e) => setMd5Salt(e.target.value)}
            onBlur={() => markTouched("md5Salt")}
          />
          {showMd5Error && (
            <FormError id={md5ErrorId}>{errorMessage}</FormError>
          )}
        </FormField>
      )}

      {maskingType === "sha256-mask" && (
        <p className="text-sm text-control-light">
          {t("settings.sensitive-data.algorithms.sha256-mask.description")}
        </p>
      )}

      {maskingType === "inner-outer-mask" && (
        <>
          <FormField
            title={
              <>
                {t("settings.sensitive-data.algorithms.inner-outer-mask.type")}
                <span className="ml-0.5 text-error">*</span>
              </>
            }
            description={
              innerOuterType === Algorithm_InnerOuterMask_MaskType.INNER
                ? t(
                    "settings.sensitive-data.algorithms.inner-outer-mask.inner-label"
                  )
                : t(
                    "settings.sensitive-data.algorithms.inner-outer-mask.outer-label"
                  )
            }
          >
            <RadioGroup
              className="gap-x-4"
              disabled={disabled}
              value={String(innerOuterType)}
              onValueChange={(value) =>
                setInnerOuterType(
                  Number(value) as Algorithm_InnerOuterMask_MaskType
                )
              }
            >
              <RadioGroupItem
                value={String(Algorithm_InnerOuterMask_MaskType.INNER)}
                disabled={disabled}
              >
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.inner-mask"
                )}
              </RadioGroupItem>
              <RadioGroupItem
                value={String(Algorithm_InnerOuterMask_MaskType.OUTER)}
                disabled={disabled}
              >
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.outer-mask"
                )}
              </RadioGroupItem>
            </RadioGroup>
          </FormField>
          <div className="flex flex-col gap-2">
            <div className="flex items-end gap-2">
              <div className="flex flex-col gap-1.5">
                <FormLabel htmlFor={innerOuterPrefixId}>
                  {t(
                    "settings.sensitive-data.algorithms.inner-outer-mask.prefix-length"
                  )}
                  <span className="ml-0.5 text-error">*</span>
                </FormLabel>
                <NumberInput
                  id={innerOuterPrefixId}
                  value={innerOuterPrefix}
                  disabled={disabled}
                  className="w-24"
                  min={0}
                  step={1}
                  onValueChange={setInnerOuterPrefix}
                  onBlur={() => markTouched("innerOuterMargins")}
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <FormLabel htmlFor={innerOuterSuffixId}>
                  {t(
                    "settings.sensitive-data.algorithms.inner-outer-mask.suffix-length"
                  )}
                  <span className="ml-0.5 text-error">*</span>
                </FormLabel>
                <NumberInput
                  id={innerOuterSuffixId}
                  value={innerOuterSuffix}
                  disabled={disabled}
                  className="w-24"
                  min={0}
                  step={1}
                  onValueChange={setInnerOuterSuffix}
                  onBlur={() => markTouched("innerOuterMargins")}
                />
              </div>
              <div className="flex flex-1 flex-col gap-1.5">
                <FormLabel htmlFor={innerOuterSubId}>
                  {t(
                    "settings.sensitive-data.algorithms.range-mask.substitution"
                  )}
                  <span className="ml-0.5 text-error">*</span>
                </FormLabel>
                <Input
                  id={innerOuterSubId}
                  value={innerOuterSubstitution}
                  disabled={disabled}
                  aria-invalid={showInnerOuterError || undefined}
                  aria-describedby={
                    showInnerOuterError ? innerOuterErrorId : undefined
                  }
                  onChange={(e) => setInnerOuterSubstitution(e.target.value)}
                  onBlur={() => markTouched("innerOuterSubstitution")}
                />
              </div>
            </div>
            {showInnerOuterError && (
              <FormError id={innerOuterErrorId}>{errorMessage}</FormError>
            )}
          </div>
        </>
      )}
    </FormFieldGroup>
  );
}

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import type { TFunction } from "i18next";
import { Plus, Trash2 } from "lucide-react";
import { useId } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  FormControlGroup,
  FormControlRow,
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import {
  createMaskingAlgorithm,
  findMaskingAlgorithmProblem,
  getMaskingAlgorithmKind,
  MASKING_ALGORITHM_KINDS,
  type MaskingAlgorithmKind,
  maskingAlgorithmTitleKey,
} from "@/lib/sensitive-data/maskingAlgorithm";
import {
  type MaskingAlgorithm,
  MaskingAlgorithm_InnerOuterMask_MaskType,
  type MaskingAlgorithm_RangeMask_Slice,
  MaskingAlgorithm_RangeMask_SliceSchema,
  MaskingAlgorithmSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";

// A one-line summary of an algorithm and its parameters. SHA-256 salts are never
// shown.
export function describeMaskingAlgorithm(
  algorithm: MaskingAlgorithm | undefined,
  t: TFunction
): string {
  const kind = getMaskingAlgorithmKind(algorithm);
  if (!kind || !algorithm) {
    return t("settings.sensitive-data.algorithms.error.algorithm-required");
  }
  const title = t(maskingAlgorithmTitleKey(kind));
  const mask = algorithm.mask;
  switch (mask.case) {
    case "fullMask":
      return `${title}: "${mask.value.substitution || "******"}"`;
    case "rangeMask":
      return `${title}: ${mask.value.slices
        .map(
          (slice) => `[${slice.start}, ${slice.end}) → "${slice.substitution}"`
        )
        .join(", ")}`;
    case "innerOuterMask":
      return `${title}: ${t(
        mask.value.type === MaskingAlgorithm_InnerOuterMask_MaskType.OUTER
          ? "settings.sensitive-data.algorithms.inner-outer-mask.outer-mask"
          : "settings.sensitive-data.algorithms.inner-outer-mask.inner-mask"
      )}, ${mask.value.prefixLen} / ${mask.value.suffixLen}, "${mask.value.substitution}"`;
    default:
      return title;
  }
}

// A cleared number input holds NaN until it is filled again, so the field
// stays empty and the algorithm stays invalid instead of snapping to 0.
const numberValue = (value: number) => (Number.isNaN(value) ? null : value);
const parsedNumber = (value: number | null) => value ?? Number.NaN;

// Identifier-like inputs: no spellcheck, autofill, or password-manager overlay.
const literalInputProps = {
  spellCheck: false,
  autoComplete: "off",
} as const;

export function MaskingAlgorithmField({
  id,
  algorithm,
  disabled,
  showError,
  onChange,
}: {
  // The ID of the algorithm select, for the caller's label.
  id: string;
  algorithm: MaskingAlgorithm | undefined;
  disabled: boolean;
  // Hides validation until the caller decides the field has been visited.
  showError: boolean;
  onChange: (algorithm: MaskingAlgorithm) => void;
}) {
  const { t } = useTranslation();
  const fieldId = useId();
  const errorId = `${fieldId}-error`;
  const typeTitleId = `${fieldId}-type-title`;
  const kind = getMaskingAlgorithmKind(algorithm);
  const problem = findMaskingAlgorithmProblem(algorithm);
  const mask = algorithm?.mask;
  const invalid = (field: string) =>
    showError && problem?.fields.includes(field) === true;
  const invalidProps = (field: string) =>
    invalid(field)
      ? { "aria-invalid": true, "aria-describedby": errorId }
      : { "aria-invalid": undefined, "aria-describedby": undefined };

  const update = (
    next: MessageInitShape<typeof MaskingAlgorithmSchema>["mask"]
  ) => onChange(create(MaskingAlgorithmSchema, { mask: next }));
  const updateSlices = (slices: MaskingAlgorithm_RangeMask_Slice[]) =>
    update({ case: "rangeMask", value: { slices } });

  return (
    <FormFieldGroup density="compact">
      <FormField>
        <Select
          value={kind ?? ""}
          disabled={disabled}
          onValueChange={(value) => {
            if (value && value !== kind) {
              onChange(createMaskingAlgorithm(value as MaskingAlgorithmKind));
            }
          }}
        >
          <SelectTrigger
            id={id}
            className="w-full max-w-sm"
            {...invalidProps("kind")}
          >
            <SelectValue
              placeholder={t("settings.sensitive-data.algorithms.select")}
            >
              {(value: string | null) =>
                value
                  ? t(maskingAlgorithmTitleKey(value as MaskingAlgorithmKind))
                  : t("settings.sensitive-data.algorithms.select")
              }
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {MASKING_ALGORITHM_KINDS.map((option) => (
              <SelectItem key={option} value={option}>
                {t(maskingAlgorithmTitleKey(option))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {mask?.case === "defaultPartialMask" && (
          <p className="text-xs text-control-light">
            {t(
              "settings.sensitive-data.algorithms.default-partial-mask.description"
            )}
          </p>
        )}
        {mask?.case === "reveal" && (
          <p className="text-xs text-control-light">
            {t("settings.sensitive-data.algorithms.reveal.description")}
          </p>
        )}
      </FormField>

      {mask?.case === "fullMask" && (
        <FormField
          title={
            <FormLabel htmlFor={`${fieldId}-full-substitution`}>
              {t("settings.sensitive-data.algorithms.full-mask.substitution")}
            </FormLabel>
          }
          description={t(
            "settings.sensitive-data.algorithms.full-mask.substitution-label"
          )}
        >
          <Input
            id={`${fieldId}-full-substitution`}
            className="max-w-sm"
            value={mask.value.substitution}
            disabled={disabled}
            placeholder="******"
            {...literalInputProps}
            {...invalidProps("substitution")}
            onChange={(event) =>
              update({
                case: "fullMask",
                value: { substitution: event.target.value },
              })
            }
          />
        </FormField>
      )}

      {mask?.case === "rangeMask" && (
        <FormField
          title={t("settings.sensitive-data.algorithms.range-mask.self")}
          description={t("settings.sensitive-data.algorithms.range-mask.label")}
        >
          <FormControlGroup>
            {mask.value.slices.map((slice, index) => {
              const sliceId = `${fieldId}-slice-${index}`;
              const field = (name: string) => `slices.${index}.${name}`;
              const removeLabel = t(
                "settings.sensitive-data.algorithms.range-mask.remove-slice",
                { index: index + 1 }
              );
              const setSlice = (
                patch: Partial<MaskingAlgorithm_RangeMask_Slice>
              ) =>
                updateSlices(
                  mask.value.slices.map((item, i) =>
                    i === index ? { ...item, ...patch } : item
                  )
                );
              return (
                <FormControlRow
                  key={index}
                  className="flex-wrap items-end gap-y-2"
                >
                  <FormField>
                    <FormLabel htmlFor={`${sliceId}-start`}>
                      {t(
                        "settings.sensitive-data.algorithms.range-mask.slice-start"
                      )}
                    </FormLabel>
                    <NumberInput
                      id={`${sliceId}-start`}
                      className="w-24"
                      value={numberValue(slice.start)}
                      min={0}
                      step={1}
                      disabled={disabled}
                      {...invalidProps(field("start"))}
                      onValueChange={(value) =>
                        setSlice({ start: parsedNumber(value) })
                      }
                    />
                  </FormField>
                  <FormField>
                    <FormLabel htmlFor={`${sliceId}-end`}>
                      {t(
                        "settings.sensitive-data.algorithms.range-mask.slice-end"
                      )}
                    </FormLabel>
                    <NumberInput
                      id={`${sliceId}-end`}
                      className="w-24"
                      value={numberValue(slice.end)}
                      min={1}
                      step={1}
                      disabled={disabled}
                      {...invalidProps(field("end"))}
                      onValueChange={(value) =>
                        setSlice({ end: parsedNumber(value) })
                      }
                    />
                  </FormField>
                  <FormField className="min-w-0 flex-1 basis-32">
                    <FormLabel htmlFor={`${sliceId}-substitution`}>
                      {t(
                        "settings.sensitive-data.algorithms.range-mask.substitution"
                      )}
                    </FormLabel>
                    <Input
                      id={`${sliceId}-substitution`}
                      value={slice.substitution}
                      disabled={disabled}
                      {...literalInputProps}
                      {...invalidProps(field("substitution"))}
                      onChange={(event) =>
                        setSlice({ substitution: event.target.value })
                      }
                    />
                  </FormField>
                  <Tooltip
                    content={removeLabel}
                    render={
                      <Button
                        appearance="secondary"
                        size="sm"
                        className="relative after:absolute after:-inset-1"
                        aria-label={removeLabel}
                        disabled={disabled || mask.value.slices.length === 1}
                        onClick={() =>
                          updateSlices(
                            mask.value.slices.filter((_, i) => i !== index)
                          )
                        }
                      />
                    }
                  >
                    <Trash2 className="size-4" />
                  </Tooltip>
                </FormControlRow>
              );
            })}
            <Button
              type="button"
              appearance="outline"
              size="sm"
              className="self-start"
              disabled={disabled}
              onClick={() => {
                const last = mask.value.slices.at(-1);
                const start = last && Number.isInteger(last.end) ? last.end : 0;
                updateSlices([
                  ...mask.value.slices,
                  create(MaskingAlgorithm_RangeMask_SliceSchema, {
                    start,
                    end: start + 1,
                    substitution: "*",
                  }),
                ]);
              }}
            >
              <Plus className="size-4" />
              {t("common.add")}
            </Button>
          </FormControlGroup>
        </FormField>
      )}

      {mask?.case === "sha256Mask" && (
        <FormField
          title={
            <FormLabel htmlFor={`${fieldId}-salt`}>
              {t("settings.sensitive-data.algorithms.sha256-mask.salt")}
            </FormLabel>
          }
          description={t(
            "settings.sensitive-data.algorithms.sha256-mask.salt-label"
          )}
        >
          <Input
            id={`${fieldId}-salt`}
            data-agent-sensitive
            data-1p-ignore
            className="max-w-sm"
            value={mask.value.salt}
            disabled={disabled}
            {...literalInputProps}
            onChange={(event) =>
              update({
                case: "sha256Mask",
                value: { salt: event.target.value },
              })
            }
          />
        </FormField>
      )}

      {mask?.case === "innerOuterMask" && (
        <>
          <FormField
            title={
              <span id={typeTitleId}>
                {t("settings.sensitive-data.algorithms.inner-outer-mask.type")}
              </span>
            }
            description={t(
              mask.value.type === MaskingAlgorithm_InnerOuterMask_MaskType.OUTER
                ? "settings.sensitive-data.algorithms.inner-outer-mask.outer-label"
                : "settings.sensitive-data.algorithms.inner-outer-mask.inner-label"
            )}
          >
            <RadioGroup
              className="gap-x-4"
              aria-labelledby={typeTitleId}
              value={String(mask.value.type)}
              disabled={disabled}
              onValueChange={(value) =>
                update({
                  case: "innerOuterMask",
                  value: {
                    ...mask.value,
                    type: Number(
                      value
                    ) as MaskingAlgorithm_InnerOuterMask_MaskType,
                  },
                })
              }
            >
              <RadioGroupItem
                value={String(MaskingAlgorithm_InnerOuterMask_MaskType.INNER)}
              >
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.inner-mask"
                )}
              </RadioGroupItem>
              <RadioGroupItem
                value={String(MaskingAlgorithm_InnerOuterMask_MaskType.OUTER)}
              >
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.outer-mask"
                )}
              </RadioGroupItem>
            </RadioGroup>
          </FormField>
          <FormControlRow className="flex-wrap items-start gap-y-2">
            <FormField>
              <FormLabel htmlFor={`${fieldId}-prefix`}>
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.prefix-length"
                )}
              </FormLabel>
              <NumberInput
                id={`${fieldId}-prefix`}
                className="w-32"
                value={numberValue(mask.value.prefixLen)}
                min={0}
                step={1}
                disabled={disabled}
                {...invalidProps("prefixLen")}
                onValueChange={(value) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, prefixLen: parsedNumber(value) },
                  })
                }
              />
            </FormField>
            <FormField>
              <FormLabel htmlFor={`${fieldId}-suffix`}>
                {t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.suffix-length"
                )}
              </FormLabel>
              <NumberInput
                id={`${fieldId}-suffix`}
                className="w-32"
                value={numberValue(mask.value.suffixLen)}
                min={0}
                step={1}
                disabled={disabled}
                {...invalidProps("suffixLen")}
                onValueChange={(value) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, suffixLen: parsedNumber(value) },
                  })
                }
              />
            </FormField>
            <FormField className="min-w-0 flex-1 basis-32">
              <FormLabel htmlFor={`${fieldId}-substitution`}>
                {t(
                  "settings.sensitive-data.algorithms.range-mask.substitution"
                )}
              </FormLabel>
              <Input
                id={`${fieldId}-substitution`}
                value={mask.value.substitution}
                disabled={disabled}
                {...literalInputProps}
                {...invalidProps("substitution")}
                onChange={(event) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, substitution: event.target.value },
                  })
                }
              />
            </FormField>
          </FormControlRow>
        </>
      )}

      {showError && problem && (
        <FormError id={errorId}>{t(problem.message)}</FormError>
      )}
    </FormFieldGroup>
  );
}

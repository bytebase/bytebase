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
import {
  createMaskingAlgorithm,
  getMaskingAlgorithmKind,
  MASKING_ALGORITHM_KINDS,
  type MaskingAlgorithmKind,
  maskingAlgorithmTitleKey,
  validateMaskingAlgorithm,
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

export function MaskingAlgorithmField({
  algorithm,
  disabled,
  showError,
  onChange,
}: {
  algorithm: MaskingAlgorithm | undefined;
  disabled: boolean;
  // Hides the validation message until the form has loaded.
  showError: boolean;
  onChange: (algorithm: MaskingAlgorithm) => void;
}) {
  const { t } = useTranslation();
  const kindId = useId();
  const errorId = useId();
  const kind = getMaskingAlgorithmKind(algorithm);
  const error = validateMaskingAlgorithm(algorithm);
  const mask = algorithm?.mask;

  const update = (
    next: MessageInitShape<typeof MaskingAlgorithmSchema>["mask"]
  ) => onChange(create(MaskingAlgorithmSchema, { mask: next }));
  const updateSlices = (slices: MaskingAlgorithm_RangeMask_Slice[]) =>
    update({ case: "rangeMask", value: { slices } });

  return (
    <FormFieldGroup density="compact">
      <FormField>
        <FormLabel htmlFor={kindId}>
          {t("settings.sensitive-data.algorithms.table.masking-type")}
        </FormLabel>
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
            id={kindId}
            className="w-full max-w-sm"
            aria-invalid={(showError && !kind) || undefined}
            aria-describedby={showError && error ? errorId : undefined}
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
          title={t("settings.sensitive-data.algorithms.full-mask.substitution")}
          description={t(
            "settings.sensitive-data.algorithms.full-mask.substitution-label"
          )}
        >
          <Input
            className="max-w-sm"
            aria-label={t(
              "settings.sensitive-data.algorithms.full-mask.substitution"
            )}
            value={mask.value.substitution}
            disabled={disabled}
            placeholder="******"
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
            {mask.value.slices.map((slice, index) => (
              <FormControlRow key={index} className="flex-wrap">
                <NumberInput
                  className="w-24"
                  aria-label={t(
                    "settings.sensitive-data.algorithms.range-mask.slice-start"
                  )}
                  placeholder={t(
                    "settings.sensitive-data.algorithms.range-mask.slice-start"
                  )}
                  value={slice.start}
                  min={0}
                  step={1}
                  disabled={disabled}
                  onValueChange={(value) =>
                    updateSlices(
                      mask.value.slices.map((item, i) =>
                        i === index ? { ...item, start: value ?? 0 } : item
                      )
                    )
                  }
                />
                <NumberInput
                  className="w-24"
                  aria-label={t(
                    "settings.sensitive-data.algorithms.range-mask.slice-end"
                  )}
                  placeholder={t(
                    "settings.sensitive-data.algorithms.range-mask.slice-end"
                  )}
                  value={slice.end}
                  min={1}
                  step={1}
                  disabled={disabled}
                  onValueChange={(value) =>
                    updateSlices(
                      mask.value.slices.map((item, i) =>
                        i === index ? { ...item, end: value ?? 0 } : item
                      )
                    )
                  }
                />
                <Input
                  className="min-w-0 flex-1 basis-32"
                  aria-label={t(
                    "settings.sensitive-data.algorithms.range-mask.substitution"
                  )}
                  placeholder={t(
                    "settings.sensitive-data.algorithms.range-mask.substitution"
                  )}
                  value={slice.substitution}
                  disabled={disabled}
                  onChange={(event) =>
                    updateSlices(
                      mask.value.slices.map((item, i) =>
                        i === index
                          ? { ...item, substitution: event.target.value }
                          : item
                      )
                    )
                  }
                />
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  aria-label={t("common.delete")}
                  disabled={disabled || mask.value.slices.length === 1}
                  onClick={() =>
                    updateSlices(
                      mask.value.slices.filter((_, i) => i !== index)
                    )
                  }
                >
                  <Trash2 className="size-4" />
                </Button>
              </FormControlRow>
            ))}
            <Button
              type="button"
              appearance="outline"
              size="sm"
              className="self-start"
              disabled={disabled}
              onClick={() => {
                const last = mask.value.slices.at(-1);
                const start = last?.end ?? 0;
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
          title={t("settings.sensitive-data.algorithms.sha256-mask.salt")}
          description={t(
            "settings.sensitive-data.algorithms.sha256-mask.salt-label"
          )}
        >
          <Input
            data-agent-sensitive
            className="max-w-sm"
            aria-label={t(
              "settings.sensitive-data.algorithms.sha256-mask.salt"
            )}
            value={mask.value.salt}
            disabled={disabled}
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
            title={t(
              "settings.sensitive-data.algorithms.inner-outer-mask.type"
            )}
            description={t(
              mask.value.type === MaskingAlgorithm_InnerOuterMask_MaskType.OUTER
                ? "settings.sensitive-data.algorithms.inner-outer-mask.outer-label"
                : "settings.sensitive-data.algorithms.inner-outer-mask.inner-label"
            )}
          >
            <RadioGroup
              className="gap-x-4"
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
          <FormField>
            <FormControlRow className="flex-wrap">
              <NumberInput
                className="w-32"
                aria-label={t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.prefix-length"
                )}
                placeholder={t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.prefix-length"
                )}
                value={mask.value.prefixLen}
                min={0}
                step={1}
                disabled={disabled}
                onValueChange={(value) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, prefixLen: value ?? 0 },
                  })
                }
              />
              <NumberInput
                className="w-32"
                aria-label={t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.suffix-length"
                )}
                placeholder={t(
                  "settings.sensitive-data.algorithms.inner-outer-mask.suffix-length"
                )}
                value={mask.value.suffixLen}
                min={0}
                step={1}
                disabled={disabled}
                onValueChange={(value) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, suffixLen: value ?? 0 },
                  })
                }
              />
              <Input
                className="min-w-0 flex-1 basis-32"
                aria-label={t(
                  "settings.sensitive-data.algorithms.range-mask.substitution"
                )}
                placeholder={t(
                  "settings.sensitive-data.algorithms.range-mask.substitution"
                )}
                value={mask.value.substitution}
                disabled={disabled}
                onChange={(event) =>
                  update({
                    case: "innerOuterMask",
                    value: { ...mask.value, substitution: event.target.value },
                  })
                }
              />
            </FormControlRow>
          </FormField>
        </>
      )}

      {showError && error && <FormError id={errorId}>{t(error)}</FormError>}
    </FormFieldGroup>
  );
}

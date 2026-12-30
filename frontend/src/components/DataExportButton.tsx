import dayjs from "dayjs";
import saveAs from "file-saver";
import JSZip from "jszip";
import { ChevronDown, Copy, Download, Wand2 } from "lucide-react";
import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button, type ButtonProps } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  FormControlGroup,
  FormControlRow,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Progress } from "@/components/ui/progress";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { copyControlIconSize } from "@/components/ui/styles.stylex";
import { Tooltip } from "@/components/ui/tooltip";
import { useElapsedSeconds } from "@/hooks/useElapsed";
import { writeTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { ExportDestination, ExportFormat } from "@/types/proto-es/v1/common_pb";
import { MaxRowCountSelect } from "./MaxRowCountSelect";
import {
  formatSharePointUrl,
  mergeSharePointResults,
  type SharePointExportResult,
  SharePointExportResultDialog,
  toFailedSharePointExport,
} from "./SharePointExportResultDialog";

export type DownloadContent = {
  content: Uint8Array;
  filename: string;
};

export interface ExportOption {
  limit: number;
  format: ExportFormat;
  // Applies only to DOWNLOAD.
  password: string;
  destination: ExportDestination;
}

// Downloads resolve with the files to save; SharePoint exports resolve with
// each database's export result.
export type ExportOutcome =
  DownloadContent[] | { sharepoint: SharePointExportResult[] };

export type DataExportRequest = {
  options: ExportOption;
  // Database resource names to export instead of the caller's own selection.
  // Set when retrying failed SharePoint exports.
  databases?: string[];
  resolve: (outcome: ExportOutcome) => void;
  reject: (reason?: unknown) => void;
  // Aborted when the user cancels the export. A canceled SharePoint export
  // still resolves, reporting what each database did.
  signal: AbortSignal;
  // Reports progress of an export that covers several databases.
  onProgress?: (done: number, total: number) => void;
};

type Size = "tiny" | "sm" | "md" | "lg";
type ViewMode = "DRAWER" | "DROPDOWN";

interface DataExportButtonProps {
  size?: Size;
  disabled?: boolean;
  supportFormats: ExportFormat[];
  supportPassword?: boolean;
  viewMode: ViewMode;
  tooltip?: ReactNode;
  text?: string;
  validate?: (option: ExportOption) => boolean;
  maximumExportCount?: number;
  /** Custom form content rendered above the row-count / format / password fields in DRAWER mode. */
  formContent?: ReactNode;
  /** Offered destinations in DRAWER mode; the first is the default. Empty disables export. */
  destinations?: ExportDestination[];
  /** The project's SharePoint destination URL, shown beside that destination. */
  sharepointUrl?: string;
  onExport: (req: DataExportRequest) => void;
  className?: string;
}

const DOWNLOAD_ONLY = [ExportDestination.DOWNLOAD];

const SIZE_TO_BUTTON: Record<Size, ButtonProps["size"]> = {
  tiny: "xs",
  sm: "sm",
  md: "default",
  lg: "lg",
};

const ROW_COUNT_PRESET = [1, 100, 500, 1000, 5000, 10000, 100000];
const DOWNLOAD_MAX_ROW_COUNT = 100_000;
const INT32_MAX = 2_147_483_647;

const GENERATED_PASSWORD_LENGTH = 8;
const GENERATED_PASSWORD_CHARSET =
  "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";

// A SharePoint export can wait minutes on server-side retries with no visible
// change, so its progress shows the elapsed time and explains a long wait.
const SLOW_HINT_AFTER_SECONDS = 60;

const generateRandomPassword = (length = GENERATED_PASSWORD_LENGTH) => {
  const values = new Uint32Array(length);
  crypto.getRandomValues(values);
  let out = "";
  for (let i = 0; i < length; i++) {
    out +=
      GENERATED_PASSWORD_CHARSET[values[i] % GENERATED_PASSWORD_CHARSET.length];
  }
  return out;
};

const getDestinationMaxCount = (
  destination: ExportDestination,
  maximumExportCount: number
) => {
  if (destination !== ExportDestination.SHAREPOINT) {
    return Math.min(maximumExportCount, DOWNLOAD_MAX_ROW_COUNT);
  }
  return maximumExportCount === Number.MAX_VALUE
    ? Number.MAX_VALUE
    : Math.min(maximumExportCount, INT32_MAX);
};

const computeMaximumPreset = (maximum: number) => {
  const list = ROW_COUNT_PRESET.filter((n) => n <= maximum);
  if (maximum !== Number.MAX_VALUE && !list.includes(maximum)) {
    list.push(maximum);
  }
  return list[list.length - 1] ?? 1000;
};

const getExportFileType = (format: ExportFormat) => {
  switch (format) {
    case ExportFormat.CSV:
      return "text/csv";
    case ExportFormat.JSON:
      return "application/json";
    case ExportFormat.SQL:
      return "application/sql";
    case ExportFormat.XLSX:
      return "application/vnd.ms-excel";
    default:
      return "application/octet-stream";
  }
};

const toBlob = (
  { content, filename }: DownloadContent,
  format: ExportFormat
) => {
  const isZip = filename.endsWith(".zip");
  const fileType = isZip ? "application/zip" : getExportFileType(format);
  const buffer = content.buffer.slice(
    content.byteOffset,
    content.byteOffset + content.byteLength
  ) as ArrayBuffer;
  return new Blob([buffer], { type: fileType });
};

const downloadSingle = (entry: DownloadContent, format: ExportFormat) => {
  const blob = toBlob(entry, format);
  const url = window.URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.download = entry.filename;
  link.href = url;
  link.click();
  window.URL.revokeObjectURL(url);
};

const downloadZip = async (
  contents: DownloadContent[],
  format: ExportFormat,
  signal: AbortSignal
) => {
  const zip = new JSZip();
  for (const entry of contents) {
    zip.file(entry.filename, toBlob(entry, format));
  }
  const zipFile = await zip.generateAsync({ type: "blob" });
  if (signal.aborted) return;
  saveAs(zipFile, `download_${dayjs().format("YYYY-MM-DDTHH-mm-ss")}.zip`);
};

const downloadAll = async (
  contents: DownloadContent[],
  format: ExportFormat,
  signal: AbortSignal
) => {
  if (contents.length === 0) return;
  if (contents.length === 1) {
    downloadSingle(contents[0], format);
    return;
  }
  await downloadZip(contents, format, signal);
};

/**
 * - DRAWER view: opens a Sheet with row-count / format / optional password
 *   fields, plus a `formContent` slot for caller-provided fields (e.g. the
 *   batch-export database picker).
 * - DROPDOWN view: a hover dropdown of formats; if `supportPassword` is set,
 *   selecting a format opens a small Dialog to capture an optional password.
 */
export function DataExportButton({
  size = "sm",
  disabled = false,
  supportFormats,
  supportPassword = false,
  viewMode,
  tooltip,
  text,
  validate,
  maximumExportCount = Number.MAX_VALUE,
  formContent,
  destinations = DOWNLOAD_ONLY,
  sharepointUrl,
  onExport,
  className,
}: DataExportButtonProps) {
  const { t } = useTranslation();

  const [isRequesting, setIsRequesting] = useState(false);
  const [showDrawer, setShowDrawer] = useState(false);
  const [showPasswordDialog, setShowPasswordDialog] = useState(false);
  const [progress, setProgress] = useState<{ done: number; total: number }>();
  const exportAbortRef = useRef<AbortController | undefined>(undefined);
  const [sharePointStartedAt, setSharePointStartedAt] = useState<number>();
  const sharePointElapsed = useElapsedSeconds(sharePointStartedAt);
  const [sharePointResults, setSharePointResults] = useState<
    SharePointExportResult[]
  >([]);
  // The options of the last SharePoint export, which a retry reuses.
  const sharePointOptionsRef = useRef<ExportOption | undefined>(undefined);
  const retryAbortRef = useRef<AbortController | undefined>(undefined);
  const [retryingNames, setRetryingNames] = useState<ReadonlySet<string>>();
  const [retryStartedAt, setRetryStartedAt] = useState<number>();
  const retryElapsed = useElapsedSeconds(retryStartedAt);
  const exportUnavailable = destinations.length === 0;
  const triggerTooltip = exportUnavailable
    ? t("export-data.no-destination")
    : tooltip;

  const [destination, setDestination] = useState<ExportDestination>(
    destinations[0] ?? ExportDestination.DOWNLOAD
  );
  const isDownload = destination !== ExportDestination.SHAREPOINT;
  const allowUnlimitedRows =
    !isDownload && maximumExportCount === Number.MAX_VALUE;

  const destinationMaxCount = useMemo(
    () => getDestinationMaxCount(destination, maximumExportCount),
    [destination, maximumExportCount]
  );
  const presetMax = useMemo(
    () => computeMaximumPreset(destinationMaxCount),
    [destinationMaxCount]
  );
  const maxAllowedLimit = allowUnlimitedRows ? INT32_MAX : presetMax;

  const [limit, setLimit] = useState<number>(() => Math.min(presetMax, 1000));
  const [format, setFormat] = useState<ExportFormat>(supportFormats[0]);
  const [password, setPassword] = useState("");

  useEffect(() => {
    if (destinations.length > 0 && !destinations.includes(destination)) {
      setDestination(destinations[0]);
    }
  }, [destinations, destination]);

  useEffect(() => {
    if ((!allowUnlimitedRows && limit === 0) || limit > maxAllowedLimit) {
      setLimit(presetMax);
    }
  }, [allowUnlimitedRows, limit, maxAllowedLimit, presetMax]);

  const handleDestinationChange = (nextDestination: ExportDestination) => {
    setDestination(nextDestination);
    const nextAllowUnlimited =
      nextDestination === ExportDestination.SHAREPOINT &&
      maximumExportCount === Number.MAX_VALUE;
    const nextPresetMax = computeMaximumPreset(
      getDestinationMaxCount(nextDestination, maximumExportCount)
    );
    const nextMaxAllowed = nextAllowUnlimited ? INT32_MAX : nextPresetMax;
    if ((!nextAllowUnlimited && limit === 0) || limit > nextMaxAllowed) {
      setLimit(nextPresetMax);
    }
  };

  const resetForm = useCallback(() => {
    const initialDestination = destinations[0] ?? ExportDestination.DOWNLOAD;
    const initialPresetMax = computeMaximumPreset(
      getDestinationMaxCount(initialDestination, maximumExportCount)
    );
    setLimit(Math.min(initialPresetMax, 1000));
    setFormat(supportFormats[0]);
    setPassword("");
    setDestination(initialDestination);
  }, [maximumExportCount, supportFormats, destinations]);

  // Reset form whenever the drawer transitions to OPEN. Depending on
  // `resetForm` here would re-fire the reset on every parent re-render
  // because `supportFormats` typically arrives as a fresh inline array
  // (e.g. `supportFormats={[CSV, JSON, SQL, XLSX]}` from
  // `SingleResultView`), which churns `resetForm`'s identity and would
  // clobber the user's just-changed `limit` / `format` / `password`.
  // Drive the reset off `showDrawer` alone via a ref to the latest
  // `resetForm`.
  const resetFormRef = useRef(resetForm);
  resetFormRef.current = resetForm;
  useEffect(() => {
    if (showDrawer) {
      resetFormRef.current();
    }
  }, [showDrawer]);

  // Clear password each time the password dialog opens.
  useEffect(() => {
    if (showPasswordDialog) {
      setPassword("");
    }
  }, [showPasswordDialog]);

  const buttonText = text ?? t("common.export");

  const currentOption: ExportOption = useMemo(
    () => ({
      limit,
      format,
      password: isDownload ? password : "",
      destination,
    }),
    [limit, format, password, destination, isDownload]
  );

  const validateOption = validate ?? (() => true);
  const limitIsValid =
    (limit >= 1 && limit <= maxAllowedLimit) ||
    (allowUnlimitedRows && limit === 0);
  const formIsValid =
    limitIsValid &&
    destinations.includes(destination) &&
    validateOption(currentOption);

  const doExport = useCallback(() => {
    if (isRequesting) return;
    const controller = new AbortController();
    exportAbortRef.current = controller;
    setIsRequesting(true);
    setProgress(undefined);
    const options: ExportOption = { ...currentOption };
    const toSharePoint = options.destination === ExportDestination.SHAREPOINT;
    setSharePointStartedAt(toSharePoint ? Date.now() : undefined);
    if (toSharePoint) {
      sharePointOptionsRef.current = options;
    }

    new Promise<ExportOutcome>((resolve, reject) => {
      onExport({
        options,
        resolve,
        reject,
        signal: controller.signal,
        onProgress: (done, total) => setProgress({ done, total }),
      });
    })
      .then(async (outcome) => {
        if (!Array.isArray(outcome)) {
          setSharePointResults(outcome.sharepoint);
          return;
        }
        if (controller.signal.aborted) return;
        await downloadAll(outcome, options.format, controller.signal);
        if (controller.signal.aborted) return;
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.succeed"),
          description: t("audit-log.export-finished"),
        });
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return;
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: "Failed to export data",
          description: JSON.stringify(error),
        });
      })
      .finally(() => {
        if (exportAbortRef.current === controller) {
          exportAbortRef.current = undefined;
        }
        setIsRequesting(false);
        setProgress(undefined);
        setSharePointStartedAt(undefined);
        setShowDrawer(false);
        setShowPasswordDialog(false);
      });
  }, [currentOption, isRequesting, onExport, t]);

  const cancelExport = () => {
    exportAbortRef.current?.abort();
    setShowDrawer(false);
    setShowPasswordDialog(false);
  };

  const retrySharePointExport = (names: string[]) => {
    const options = sharePointOptionsRef.current;
    if (!options || retryingNames || names.length === 0) return;
    const controller = new AbortController();
    retryAbortRef.current = controller;
    setRetryingNames(new Set(names));
    setRetryStartedAt(Date.now());
    new Promise<ExportOutcome>((resolve, reject) => {
      onExport({
        options,
        databases: names,
        resolve,
        reject,
        signal: controller.signal,
      });
    })
      .then((outcome) => {
        if (Array.isArray(outcome)) return;
        setSharePointResults((results) =>
          mergeSharePointResults(results, outcome.sharepoint)
        );
      })
      .catch((error: unknown) => {
        setSharePointResults((results) =>
          mergeSharePointResults(
            results,
            results
              .filter((result) => names.includes(result.name))
              .map((result) =>
                toFailedSharePointExport(
                  { name: result.name, label: result.database },
                  error
                )
              )
          )
        );
      })
      .finally(() => {
        if (retryAbortRef.current === controller) {
          retryAbortRef.current = undefined;
        }
        setRetryingNames(undefined);
        setRetryStartedAt(undefined);
      });
  };

  // While an export runs, Escape and an outside click are ignored so a stray
  // dismissal cannot cancel or orphan it; any other close, such as the close
  // button, cancels the export.
  const handleOpenChange =
    (setOpen: (open: boolean) => void) =>
    (
      open: boolean,
      eventDetails?: { reason?: string; cancel?: () => void }
    ) => {
      if (open || !isRequesting) {
        setOpen(open);
        return;
      }
      if (
        eventDetails?.reason === "escape-key" ||
        eventDetails?.reason === "outside-press"
      ) {
        eventDetails.cancel?.();
        return;
      }
      cancelExport();
    };

  // Returns true when the clipboard write succeeded — Generate callers
  // gate the password commit on that so the masked input doesn't end up
  // holding a value the user can never read back. PR #20491 bot review
  // #3349557577.
  const copyPasswordToClipboard = useCallback(
    async (value: string): Promise<boolean> => {
      if (!value) return false;
      try {
        if (!(await writeTextToClipboard(value))) {
          throw new Error("clipboard unavailable");
        }
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.copied"),
        });
        return true;
      } catch {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.failed"),
        });
        return false;
      }
    },
    [t]
  );

  const handleGeneratePassword = useCallback(async () => {
    const next = generateRandomPassword();
    // Only commit the generated password to state after the user has it
    // on their clipboard. If the copy fails (insecure context, denied
    // permission) the input stays empty so the user isn't left signing
    // an export ZIP with a password they can't read back from the masked
    // input.
    const copied = await copyPasswordToClipboard(next);
    if (copied) {
      setPassword(next);
    }
  }, [copyPasswordToClipboard]);

  const handleSelectDropdownFormat = (selected: ExportFormat) => {
    setFormat(selected);
    if (supportPassword && isDownload) {
      setShowPasswordDialog(true);
    } else {
      // Run after state batched.
      queueMicrotask(doExport);
    }
  };

  const triggerButton = (
    <Button
      appearance="outline"
      size={SIZE_TO_BUTTON[size]}
      disabled={disabled || isRequesting || exportUnavailable}
      onClick={(e) => {
        e.preventDefault();
        if (viewMode === "DRAWER") setShowDrawer(true);
      }}
      className={cn("gap-x-1", className)}
      aria-label={buttonText}
    >
      <Download className="size-4" />
      {size !== "tiny" && <span>{buttonText}</span>}
    </Button>
  );

  const dropdownTrigger = (
    <DropdownMenu>
      <Tooltip content={triggerTooltip} side="bottom">
        <DropdownMenuTrigger
          render={
            <Button
              appearance="outline"
              size={SIZE_TO_BUTTON[size]}
              disabled={disabled || isRequesting || exportUnavailable}
              className={cn("gap-x-1", className)}
              aria-label={buttonText}
            >
              <Download className="size-4" />
              {size !== "tiny" && <span>{buttonText}</span>}
              <ChevronDown className="size-3" />
            </Button>
          }
        />
      </Tooltip>
      <DropdownMenuContent align="end">
        {supportFormats.map((fmt) => (
          <DropdownMenuItem
            key={fmt}
            onClick={() => handleSelectDropdownFormat(fmt)}
          >
            {t("sql-editor.download-as-file", {
              file: ExportFormat[fmt],
            })}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );

  return (
    <>
      {viewMode === "DROPDOWN" ? (
        dropdownTrigger
      ) : (
        <Tooltip content={triggerTooltip} side="bottom">
          {triggerButton}
        </Tooltip>
      )}

      {viewMode === "DRAWER" && (
        <Sheet open={showDrawer} onOpenChange={handleOpenChange(setShowDrawer)}>
          <SheetContent width="medium">
            <SheetHeader>
              <SheetTitle>
                {t("custom-approval.risk-rule.risk.namespace.data_export")}
              </SheetTitle>
            </SheetHeader>
            <SheetBody>
              <FormFieldGroup>
                {formContent}

                {destinations.length > 1 ? (
                  <FormField title={t("export-data.destination.self")}>
                    <RadioGroup
                      aria-label={t("export-data.destination.self")}
                      className="flex-col items-start gap-y-2"
                      value={String(destination)}
                      onValueChange={(value) =>
                        handleDestinationChange(
                          Number(value) as ExportDestination
                        )
                      }
                    >
                      {destinations.map((option) => (
                        <RadioGroupItem key={option} value={String(option)}>
                          <DestinationLabel
                            destination={option}
                            sharepointUrl={sharepointUrl}
                          />
                        </RadioGroupItem>
                      ))}
                    </RadioGroup>
                  </FormField>
                ) : (
                  destination === ExportDestination.SHAREPOINT && (
                    <FormField title={t("export-data.destination.self")}>
                      <DestinationLabel
                        destination={destination}
                        sharepointUrl={sharepointUrl}
                      />
                    </FormField>
                  )
                )}

                <FormField title={t("export-data.export-rows")}>
                  <MaxRowCountSelect
                    value={limit}
                    onChange={setLimit}
                    maximum={presetMax}
                    allowUnlimited={allowUnlimitedRows}
                    size="md"
                  />
                </FormField>

                <FormField title={t("export-data.export-format")}>
                  <Select
                    value={String(format)}
                    onValueChange={(value) => {
                      if (value) setFormat(Number(value) as ExportFormat);
                    }}
                  >
                    <SelectTrigger
                      className="w-full"
                      aria-label={t("export-data.export-format")}
                    >
                      <SelectValue>{ExportFormat[format]}</SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      {supportFormats.map((fmt) => (
                        <SelectItem key={fmt} value={String(fmt)}>
                          {ExportFormat[fmt]}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormField>

                {supportPassword && isDownload && (
                  <FormField
                    title={
                      <FormLabel htmlFor="data-export-password">
                        {t("export-data.password-optional")}
                      </FormLabel>
                    }
                  >
                    <Input
                      id="data-export-password"
                      type="password"
                      autoComplete="new-password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                    />
                    <FormControlGroup>
                      <FormControlRow>
                        <Button
                          type="button"
                          appearance="outline"
                          size="sm"
                          onClick={handleGeneratePassword}
                        >
                          <Wand2 size={copyControlIconSize.compactLabel} />
                          {t("export-data.generate-password")}
                        </Button>
                        <Button
                          type="button"
                          appearance="outline"
                          size="sm"
                          disabled={!password}
                          aria-label={t("common.copy-password")}
                          onClick={() => void copyPasswordToClipboard(password)}
                        >
                          <Copy size={copyControlIconSize.compactLabel} />
                          {t("common.copy")}
                        </Button>
                      </FormControlRow>
                    </FormControlGroup>
                  </FormField>
                )}
              </FormFieldGroup>
            </SheetBody>
            <SheetFooter>
              {isRequesting && (
                <div className="flex min-w-0 flex-1 flex-col gap-y-1.5">
                  <Progress
                    className="max-w-80"
                    value={
                      progress && progress.total > 1 ? progress.done : null
                    }
                    max={progress?.total}
                    label={
                      <>
                        {progress && progress.total > 1
                          ? t("export-data.progress.databases", progress)
                          : isDownload
                            ? t("export-data.progress.download")
                            : t("export-data.progress.sharepoint")}
                        {sharePointElapsed !== undefined && (
                          <>
                            {" "}
                            <span className="tabular-nums">
                              {`${sharePointElapsed}s`}
                            </span>
                          </>
                        )}
                      </>
                    }
                  />
                  {sharePointElapsed !== undefined &&
                    sharePointElapsed >= SLOW_HINT_AFTER_SECONDS && (
                      <p className="max-w-80 text-xs text-control-light">
                        {t("export-data.progress.sharepoint-slow")}
                      </p>
                    )}
                </div>
              )}
              <Button
                appearance="outline"
                onClick={
                  isRequesting ? cancelExport : () => setShowDrawer(false)
                }
              >
                {t("common.cancel")}
              </Button>
              <Button
                variant="default"
                disabled={!formIsValid || isRequesting}
                onClick={doExport}
              >
                {t("common.confirm")}
              </Button>
            </SheetFooter>
          </SheetContent>
        </Sheet>
      )}

      {viewMode === "DROPDOWN" && supportPassword && (
        <Dialog
          open={showPasswordDialog}
          onOpenChange={handleOpenChange(setShowPasswordDialog)}
        >
          <DialogContent className="w-[26rem] max-w-[calc(100vw-4rem)]">
            <div className="flex flex-col gap-y-3">
              <DialogTitle>{t("export-data.password-optional")}</DialogTitle>
              <p className="text-sm text-control-light">
                {t("export-data.password-info")}
              </p>
              <Input
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoFocus
              />
              <div className="flex items-center justify-end gap-x-2 pt-2">
                <Button
                  appearance="outline"
                  size="sm"
                  onClick={
                    isRequesting
                      ? cancelExport
                      : () => setShowPasswordDialog(false)
                  }
                >
                  {t("common.cancel")}
                </Button>
                <Button
                  variant="default"
                  size="sm"
                  disabled={isRequesting}
                  onClick={doExport}
                >
                  {t("common.export")}
                </Button>
              </div>
            </div>
          </DialogContent>
        </Dialog>
      )}

      <SharePointExportResultDialog
        results={sharePointResults}
        retry={
          retryingNames && {
            names: retryingNames,
            elapsedSeconds: retryElapsed,
          }
        }
        onRetry={retrySharePointExport}
        onCancelRetry={() => retryAbortRef.current?.abort()}
        onClose={() => setSharePointResults([])}
      />
    </>
  );
}

function DestinationLabel({
  destination,
  sharepointUrl,
}: {
  destination: ExportDestination;
  sharepointUrl?: string;
}) {
  const { t } = useTranslation();
  if (destination !== ExportDestination.SHAREPOINT) {
    return <span>{t("export-data.destination.download")}</span>;
  }
  return (
    <span className="flex flex-col">
      <span>{t("export-data.destination.sharepoint")}</span>
      {sharepointUrl && (
        <span className="break-all text-xs text-control-light">
          {formatSharePointUrl(sharepointUrl)}
        </span>
      )}
    </span>
  );
}

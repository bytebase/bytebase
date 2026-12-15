import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseTableView } from "@/components/database";
import { ProjectSelect } from "@/components/ProjectSelect";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { getErrorDetail } from "@/utils/connect";

export function TransferProjectSheet({
  open,
  databases,
  initialProjectName,
  onClose,
  onTransfer,
}: {
  open: boolean;
  databases: Database[];
  initialProjectName?: string;
  onClose: () => void;
  onTransfer: (projectName: string, databases: Database[]) => Promise<void>;
}) {
  const { t } = useTranslation();
  const defaultProjectName = useAppStore(
    (s) => s.serverInfo?.defaultProject ?? ""
  );
  const [mode, setMode] = useState<"project" | "unassign">("project");
  const [selectedProject, setSelectedProject] = useState(
    initialProjectName ?? ""
  );
  const [transferring, setTransferring] = useState(false);
  const [error, setError] = useState<string>();
  const errorRef = useRef<HTMLDivElement>(null);
  const [reviewedDatabases, setReviewedDatabases] = useState<Database[]>([]);
  const transferringRef = useRef(false);
  const wasOpenRef = useRef(false);

  useEffect(() => {
    if (open && !wasOpenRef.current && !transferringRef.current) {
      setMode("project");
      setSelectedProject(initialProjectName ?? "");
      setReviewedDatabases(databases.map((database) => ({ ...database })));
      setError(undefined);
    }
    wasOpenRef.current = open;
  }, [databases, initialProjectName, open]);

  useLayoutEffect(() => {
    if (error) errorRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [error]);

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next && !transferringRef.current) onClose();
      }}
    >
      <SheetContent width="standard">
        <SheetHeader closeDisabled={transferring}>
          <SheetTitle>{t("database.transfer-project")}</SheetTitle>
        </SheetHeader>
        <SheetBody className="gap-y-4">
          <p className="shrink-0 text-sm text-control-light">
            {t("common.n-selected", { n: reviewedDatabases.length })}
          </p>

          {/* A failure must not collapse the reviewed list to zero height. */}
          <div
            className={cn("overflow-y-auto", error ? "min-h-20" : "min-h-0")}
          >
            <DatabaseTableView databases={reviewedDatabases} />
          </div>

          <RadioGroup
            className="shrink-0 gap-x-6"
            value={mode}
            disabled={transferring}
            onValueChange={(value) => setMode(value as "project" | "unassign")}
          >
            <RadioGroupItem value="project" contentClassName="font-medium">
              {t("common.project")}
            </RadioGroupItem>
            <RadioGroupItem value="unassign" contentClassName="font-medium">
              {t("database.unassign")}
            </RadioGroupItem>
          </RadioGroup>

          {mode === "project" && (
            <div className="shrink-0">
              <ProjectSelect
                value={selectedProject}
                disabled={transferring}
                onChange={(name) => setSelectedProject(name)}
              />
            </div>
          )}
          {error && (
            <Alert
              ref={errorRef}
              variant="error"
              className="shrink-0 scroll-mb-4"
            >
              {error}
            </Alert>
          )}
        </SheetBody>
        <SheetFooter>
          <Button
            appearance="secondary"
            disabled={transferring}
            onClick={onClose}
          >
            {t("common.cancel")}
          </Button>
          <Button
            disabled={(mode === "project" && !selectedProject) || transferring}
            onClick={async () => {
              if (transferringRef.current) return;
              transferringRef.current = true;
              setTransferring(true);
              setError(undefined);
              try {
                const target =
                  mode === "unassign" ? defaultProjectName : selectedProject;
                await onTransfer(target, reviewedDatabases);
                onClose();
              } catch (cause) {
                setError(getErrorDetail(cause) || t("common.failed"));
              } finally {
                transferringRef.current = false;
                setTransferring(false);
              }
            }}
          >
            {t("common.transfer")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

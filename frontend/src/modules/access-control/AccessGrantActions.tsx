import { Code, ConnectError } from "@connectrpc/connect";
import { Ban, CircleCheck, Ellipsis, ExternalLink } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { RouterLink } from "@/components/RouterLink";
import { Alert } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Tooltip } from "@/components/ui/tooltip";
import { useTimeReading } from "@/hooks/useTimeReading";
import { pushNotification } from "@/lib/toast";
import {
  type AccessGrantDisplayStatus,
  accessGrantExpirationReading,
  isAccessGrantExpired,
} from "@/utils/accessGrant";

type GrantAction = "activate" | "revoke";

export function AccessGrantActions({
  issue,
  status,
  expireTimeMs,
  canActivate,
  canRevoke,
  onActivate,
  onRevoke,
}: {
  issue?: string;
  status: AccessGrantDisplayStatus;
  expireTimeMs?: number;
  canActivate: boolean;
  canRevoke: boolean;
  onActivate: () => void | Promise<void>;
  onRevoke: () => void | Promise<void>;
}) {
  const { t } = useTranslation();
  const [menuOpen, setMenuOpen] = useState(false);
  const [confirmAction, setConfirmAction] = useState<GrantAction | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [unconfirmed, setUnconfirmed] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const skipMenuFinalFocusRef = useRef(false);
  const expired = useTimeReading(accessGrantExpirationReading, expireTimeMs);
  const action: GrantAction | null = expired
    ? null
    : status === "ACTIVE" && canRevoke
      ? "revoke"
      : status === "REVOKED" && canActivate
        ? "activate"
        : null;
  const label =
    action === "revoke"
      ? t("sql-editor.revoke-access")
      : t("sql-editor.activate-access");
  const ActionIcon = action === "revoke" ? Ban : CircleCheck;

  // A passive effect could run after the first click and close the menu it opened.
  useLayoutEffect(() => {
    setMenuOpen(false);
    setConfirmAction(null);
    setUnconfirmed(false);
  }, [action]);

  const handleConfirm = async () => {
    if (!action || confirmAction !== action || unconfirmed) return;
    if (expireTimeMs !== undefined && isAccessGrantExpired(expireTimeMs))
      return;
    setIsSubmitting(true);
    try {
      await (action === "activate" ? onActivate() : onRevoke());
    } catch (error) {
      if (error instanceof ConnectError) {
        switch (error.code) {
          case Code.InvalidArgument:
          case Code.FailedPrecondition:
            pushNotification({
              module: "bytebase",
              style: "CRITICAL",
              title: t("common.failed"),
              description: error.rawMessage,
            });
            throw error;
          case Code.NotFound:
          case Code.PermissionDenied:
          case Code.Unauthenticated:
            throw error;
        }
      }
      setUnconfirmed(true);
      return "keep-open" as const;
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div className="flex items-center justify-end gap-2">
      {issue ? (
        <Tooltip content={t("sql-editor.view-issue")}>
          <RouterLink
            to={issue.startsWith("/") ? issue : `/${issue}`}
            target="_blank"
            rel="noreferrer"
            aria-label={t("sql-editor.view-issue")}
            className={buttonVariants({
              appearance: "secondary",
              size: "sm",
              className: "shrink-0",
            })}
            onClick={(event) => event.stopPropagation()}
          >
            <ExternalLink className="size-4" aria-hidden="true" />
          </RouterLink>
        </Tooltip>
      ) : (
        <span className="w-8 shrink-0" aria-hidden="true" />
      )}
      {action ? (
        <>
          <DropdownMenu
            open={menuOpen}
            onOpenChange={(open) => {
              if (open) skipMenuFinalFocusRef.current = false;
              setMenuOpen(open);
            }}
          >
            <Tooltip content={t("common.more")}>
              <DropdownMenuTrigger
                ref={triggerRef}
                render={
                  <Button
                    appearance="secondary"
                    size="sm"
                    aria-label={t("common.more")}
                    disabled={isSubmitting}
                    onClick={(event) => event.stopPropagation()}
                  />
                }
              >
                <Ellipsis className="size-4" aria-hidden="true" />
              </DropdownMenuTrigger>
            </Tooltip>
            <DropdownMenuContent
              finalFocus={() =>
                skipMenuFinalFocusRef.current ? false : triggerRef.current
              }
            >
              <DropdownMenuItem
                className={
                  action === "revoke"
                    ? "text-error data-highlighted:bg-error/10"
                    : undefined
                }
                onClick={(event) => {
                  event.stopPropagation();
                  skipMenuFinalFocusRef.current = true;
                  setMenuOpen(false);
                  setConfirmAction(action);
                }}
              >
                <ActionIcon className="size-4" aria-hidden="true" />
                {label}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <ConfirmationPopover
            open={confirmAction === action}
            onOpenChange={(open) => setConfirmAction(open ? action : null)}
            anchor={triggerRef}
            title={label}
            description={
              action === "revoke"
                ? t("sql-editor.revoke-confirm")
                : t("sql-editor.activate-confirm")
            }
            confirmLabel={label}
            variant={action === "revoke" ? "destructive" : "default"}
            failureTitle={t("common.failed")}
            disabled={unconfirmed}
            onConfirm={handleConfirm}
          >
            {unconfirmed && (
              <Alert variant="warning">
                {t("common.action-outcome-unknown")}
              </Alert>
            )}
          </ConfirmationPopover>
        </>
      ) : (
        <span className="w-8 shrink-0" aria-hidden="true" />
      )}
    </div>
  );
}

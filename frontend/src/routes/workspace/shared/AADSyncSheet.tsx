import { create } from "@bufbuild/protobuf";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { workspaceServiceClientConnect } from "@/api";
import { ExternalUrlAlert } from "@/components/ExternalUrlAlert";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { CopyButton } from "@/components/ui/copy-button";
import {
  FormControlGroup,
  FormControlRow,
  FormField,
  FormFieldGroup,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { callOptions } from "@/stores/app/utils";
import { RotateDirectorySyncTokenRequestSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";

// ============================================================
// AADSyncSheet
// ============================================================

export function AADSyncSheet({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();

  const externalUrl = useAppStore((s) => s.serverInfo?.externalUrl ?? "");
  const workspaceResourceName = useAppStore((s) => s.workspaceResourceName());
  const storedTokenConfigured = useAppStore(
    (s) => s.getWorkspaceProfile().directorySyncTokenConfigured
  );

  const scimUrl =
    externalUrl && workspaceResourceName
      ? `${externalUrl}/hook/scim/${workspaceResourceName}`
      : "";

  // The plaintext token is returned exactly once by the rotate RPC, so it lives
  // in local state only. The sheet stays mounted when closed, so this must be
  // cleared explicitly — otherwise reopening would redisplay a token that is
  // supposed to have been shown once.
  const [mintedToken, setMintedToken] = useState("");
  // Each rotation invalidates the previous token, so two in flight can resolve
  // out of order and leave the admin copying a token the server has already
  // replaced. One at a time.
  const [rotating, setRotating] = useState(false);
  const rotatingRef = useRef(false);
  const [confirmRotate, setConfirmRotate] = useState(false);
  // Set on a successful rotation and deliberately NOT cleared on close, unlike
  // the plaintext above. loadWorkspaceProfile swallows its error and resolves
  // undefined, so a failed refresh leaves the store reporting no token; without
  // a fallback that survives closing, reopening would offer "Generate" again
  // and the next click would skip the regeneration warning and invalidate the
  // token the admin just copied.
  const [rotatedSinceMount, setRotatedSinceMount] = useState(false);

  const tokenConfigured = storedTokenConfigured || rotatedSinceMount;

  const handleClose = () => {
    if (rotatingRef.current) return;
    setMintedToken("");
    onClose();
  };

  const handleRotateToken = async () => {
    if (rotatingRef.current) return false;
    rotatingRef.current = true;
    setRotating(true);
    try {
      const resp = await workspaceServiceClientConnect.rotateDirectorySyncToken(
        create(RotateDirectorySyncTokenRequestSchema, {
          name: workspaceResourceName,
        }),
        callOptions({ byCaller: true })
      );
      setMintedToken(resp.token);
      setRotatedSinceMount(true);
      await useAppStore.getState().loadWorkspaceProfile(true);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } catch {
      return false;
    } finally {
      rotatingRef.current = false;
      setRotating(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={(next) => !next && handleClose()}>
      <SheetContent width="standard">
        <SheetHeader>
          <SheetTitle>{t("settings.members.entra-sync.self")}</SheetTitle>
        </SheetHeader>

        <SheetBody className="gap-y-6 has-[>[role=alert]]:gap-y-4">
          <p className="text-sm text-control-light">
            {t("settings.members.entra-sync.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/administration/scim/overview?source=console" />
          </p>
          <ExternalUrlAlert variant="warning" actionAppearance="outline" />
          <FormFieldGroup>
            {/* SCIM Endpoint URL */}
            <FormField
              title={t("settings.members.entra-sync.endpoint")}
              description={t("settings.members.entra-sync.endpoint-tip")}
            >
              <FormControlRow>
                <Input readOnly value={scimUrl} className="flex-1 text-sm" />
                <CopyButton
                  content={scimUrl}
                  label={t("sql-editor.copy-url")}
                  appearance="outline"
                  size="md"
                  disabled={!scimUrl}
                />
              </FormControlRow>
            </FormField>

            {/* Secret Token */}
            <FormField
              title={t("settings.members.entra-sync.secret-token")}
              description={t("settings.members.entra-sync.secret-token-tip")}
            >
              <FormControlGroup>
                {mintedToken ? (
                  <>
                    <FormControlRow>
                      <Input
                        readOnly
                        value={mintedToken}
                        className="flex-1 text-sm font-mono"
                      />
                      <CopyButton
                        content={mintedToken}
                        label={t("common.copy-token")}
                        appearance="outline"
                        size="md"
                      />
                    </FormControlRow>
                    <Alert
                      variant="warning"
                      description={t(
                        "settings.members.entra-sync.token-shown-once"
                      )}
                    />
                  </>
                ) : (
                  <span className="textinfolabel text-sm">
                    {tokenConfigured
                      ? t("settings.members.entra-sync.token-configured")
                      : t("settings.members.entra-sync.token-not-configured")}
                  </span>
                )}
                {hasWorkspacePermissionV2(
                  "bb.workspaces.rotateDirectorySyncToken"
                ) &&
                  (tokenConfigured ? (
                    <ConfirmationPopover
                      open={confirmRotate}
                      onOpenChange={setConfirmRotate}
                      title={t("settings.members.entra-sync.regenerate-token")}
                      description={t(
                        "settings.members.entra-sync.regenerate-token-warning"
                      )}
                      confirmLabel={t(
                        "settings.members.entra-sync.regenerate-token"
                      )}
                      onConfirm={handleRotateToken}
                      disabled={rotating}
                      trigger={
                        <Button
                          appearance="outline"
                          size="sm"
                          className="self-start"
                          disabled={rotating}
                        >
                          {t("settings.members.entra-sync.regenerate-token")}
                        </Button>
                      }
                    />
                  ) : (
                    <Button
                      appearance="outline"
                      size="sm"
                      className="self-start"
                      disabled={rotating}
                      onClick={() => void handleRotateToken()}
                    >
                      {t("settings.members.entra-sync.generate-token")}
                    </Button>
                  ))}
              </FormControlGroup>
            </FormField>
          </FormFieldGroup>
        </SheetBody>

        <SheetFooter>
          <Button appearance="outline" onClick={handleClose}>
            {t("common.cancel")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

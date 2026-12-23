import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormLabel } from "@/components/ui/form";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { useSubscriptionState } from "@/hooks/useAppState";
import { isGuideTeamSize } from "@/modules/workspace-setup-guide/selection";
import {
  GUIDE_TEAM_SIZES,
  type GuideTeamSize,
} from "@/modules/workspace-setup-guide/types";
import { useAppStore } from "@/stores/app";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import type { SetupSource } from "./draft";
import { FinishStatus, type SetupFinishFailure } from "./FinishStatus";
import { InviteEmailsInput } from "./InviteEmailsInput";
import {
  describeInviteAddresses,
  inviteSeats,
  validInviteAddresses,
} from "./inviteEmails";
import { SetupNote, SetupScreenFrame } from "./SetupScreenFrame";

export function TeamScreen({
  teamSize,
  addresses,
  ownerEmail,
  projectTitle,
  source,
  isSaaS,
  finishing,
  failure,
  onTeamSizeChange,
  onAddressesChange,
  onBack,
  onFinish,
  onFinishWithoutInvites,
  onFinishWithoutSample,
}: {
  readonly teamSize: GuideTeamSize | undefined;
  readonly addresses: readonly string[];
  readonly ownerEmail: string;
  readonly projectTitle: string;
  readonly source: SetupSource;
  // An invitation is an email, and only Cloud can send one at first run.
  // Self-hosted lists no one: a member added there would have no password.
  readonly isSaaS: boolean;
  readonly finishing: boolean;
  readonly failure: SetupFinishFailure | undefined;
  readonly onTeamSizeChange: (size: GuideTeamSize) => void;
  readonly onAddressesChange: (addresses: string[]) => void;
  readonly onBack: () => void;
  readonly onFinish: () => void;
  readonly onFinishWithoutInvites: () => void;
  readonly onFinishWithoutSample: () => void;
}) {
  const { t } = useTranslation();
  // The list as it was when the button was pressed. Text left in the field is
  // entered as the press takes the focus; a press that makes it an entry that
  // is not an address stops there, so that entry is seen before Finish runs.
  const listAtPress = useRef<readonly string[] | undefined>(undefined);
  const pressed = () => {
    listAtPress.current = addresses;
  };
  const enteredNonAddress = () => {
    const before = listAtPress.current;
    listAtPress.current = undefined;
    return describeInviteAddresses(
      addresses.filter((address) => before && !before.includes(address)),
      ownerEmail
    ).some(({ problem }) => problem === "invalid");
  };
  const invites = isSaaS && !!teamSize && teamSize !== "just-me";
  const invitees = invites ? validInviteAddresses(addresses, ownerEmail) : [];
  const inviteeCount = invitees.length;
  const { subscription, userCountLimit } = useSubscriptionState();
  const used = useAppStore((state) => state.serverInfo?.userCountInIam);
  const seats =
    failure?.seats ??
    (subscription?.plan === PlanType.CLOUD && used !== undefined && inviteeCount
      ? inviteSeats(
          invitees,
          useAppStore.getState().workspaceUserMapToRoles(),
          used,
          userCountLimit
        )
      : undefined);
  const short = seats && seats.needed > seats.available;

  const sizeLabel = (size: GuideTeamSize) => {
    switch (size) {
      case "just-me":
        return t("workspace-setup.team.sizes.just-me");
      case "2-10":
        return t("workspace-setup.team.sizes.2-10");
      case "11-50":
        return t("workspace-setup.team.sizes.11-50");
      case "51-200":
        return t("workspace-setup.team.sizes.51-200");
      case "200+":
        return t("workspace-setup.team.sizes.200-plus");
    }
  };
  const finishLabel = finishing
    ? t("workspace-setup.team.finishing")
    : failure
      ? t("workspace-setup.team.try-again")
      : inviteeCount === 0
        ? t("workspace-setup.team.finish")
        : t("workspace-setup.team.finish-invite", { count: inviteeCount });

  return (
    <SetupScreenFrame
      screen="team"
      title={t("workspace-setup.team.size")}
      onSubmit={() => {
        if (enteredNonAddress()) return;
        if (teamSize && !finishing) onFinish();
      }}
      footer={
        <>
          <Button
            type="button"
            appearance="secondary"
            disabled={finishing}
            onClick={onBack}
          >
            {t("common.back")}
          </Button>
          <div className="flex flex-wrap items-center justify-end gap-2">
            {short && (
              <Button
                type="button"
                appearance="secondary"
                disabled={finishing}
                onClick={onFinishWithoutInvites}
              >
                {t("workspace-setup.team.finish-without-invites")}
              </Button>
            )}
            {failure?.stage === "sample" && (
              <Button
                type="button"
                appearance="secondary"
                onPointerDown={pressed}
                onClick={() => {
                  if (!enteredNonAddress()) onFinishWithoutSample();
                }}
              >
                {t("workspace-setup.team.finish-without-sample")}
              </Button>
            )}
            <Button
              type="submit"
              disabled={!teamSize || finishing}
              onPointerDown={pressed}
            >
              {finishLabel}
            </Button>
          </div>
        </>
      }
    >
      <FormFieldGroup>
        <FormField>
          <RadioGroup
            aria-label={t("workspace-setup.team.size")}
            value={teamSize ?? ""}
            disabled={finishing}
            onValueChange={(value) => {
              if (isGuideTeamSize(value)) onTeamSizeChange(value);
            }}
            className="flex-wrap gap-y-2"
          >
            {GUIDE_TEAM_SIZES.map((size) => (
              <RadioGroupItem key={size} value={size}>
                {sizeLabel(size)}
              </RadioGroupItem>
            ))}
          </RadioGroup>
        </FormField>
        {invites && (
          <FormField>
            <FormLabel htmlFor="workspace-setup-invitees">
              {t("workspace-setup.team.invite-teammates")}
              <span className="ml-1 font-normal text-control-light">
                {t("workspace-setup.optional")}
              </span>
            </FormLabel>
            <InviteEmailsInput
              id="workspace-setup-invitees"
              addresses={addresses}
              ownerEmail={ownerEmail}
              describedBy={
                seats
                  ? "workspace-setup-invitees-note workspace-setup-seats"
                  : "workspace-setup-invitees-note"
              }
              disabled={finishing}
              onChange={onAddressesChange}
            />
            <SetupNote id="workspace-setup-invitees-note">
              {[
                t("workspace-setup.team.members-enter"),
                t("workspace-setup.team.members-role", {
                  project: projectTitle,
                }),
                source === "own" && t("workspace-setup.team.members-own"),
                t("workspace-setup.team.members-roles-later"),
              ]
                .filter(Boolean)
                .join(" ")}
            </SetupNote>
            {seats && (
              <div id="workspace-setup-seats" aria-live="polite">
                {short ? (
                  <Alert
                    variant={failure?.seats ? "error" : "warning"}
                    title={t("workspace-setup.team.seats", seats)}
                    description={t("workspace-setup.team.seats-short")}
                  />
                ) : (
                  <SetupNote>
                    {t("workspace-setup.team.seats", seats)}
                  </SetupNote>
                )}
              </div>
            )}
          </FormField>
        )}
      </FormFieldGroup>
      <FinishStatus
        finishing={finishing}
        failure={failure?.seats ? undefined : failure}
        projectTitle={projectTitle}
        source={source}
      />
    </SetupScreenFrame>
  );
}

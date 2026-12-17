import { Code, ConnectError, type Interceptor } from "@connectrpc/connect";
import i18n from "@/lib/i18n";
import { pushNotification } from "@/stores";
import { capacityFromError } from "@/utils/capacity";
import { hasWorkspacePermissionV2 } from "@/utils/iam/permission";
import {
  ignoredCodesContextKey,
  silentContextKey,
  skipErrorNotificationContextKey,
} from "../context-key";

export const errorNotificationInterceptor: Interceptor =
  (next) => async (req) => {
    try {
      const resp = await next(req);
      return resp;
    } catch (error) {
      const maybePushNotification = (
        title: string,
        description?: string,
        reviewSeats = false
      ) => {
        if (
          req.contextValues.get(silentContextKey) ||
          req.contextValues.get(skipErrorNotificationContextKey)
        ) {
          return;
        }
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title,
          description,
          ...(reviewSeats && {
            link: "/setting/subscription",
            linkTitle: i18n.t("subscription.usage.review-seats"),
          }),
        });
      };
      if (error instanceof ConnectError) {
        const ignoredCodes = req.contextValues.get(ignoredCodesContextKey);
        if (
          (ignoredCodes.length === 0
            ? [Code.NotFound, Code.Unauthenticated]
            : ignoredCodes
          ).includes(error.code)
        ) {
          // ignored
        } else if (error.code === Code.PermissionDenied) {
          if (req.method.name === "Login") {
            maybePushNotification(
              i18n.t("auth.sign-in.failed"),
              error.rawMessage
            );
          }
          // Other permission failures navigate to /403, where the route-level
          // guard displays the missing permission details.
        } else {
          const capacity = capacityFromError(error);
          if (capacity) {
            const seats = capacity.resource === "seats";
            const manage =
              seats && hasWorkspacePermissionV2("bb.subscription.manage");
            const help = seats
              ? manage
                ? i18n.t("subscription.usage.manage-seats")
                : i18n.t("subscription.usage.free-seats")
              : capacity.resource === "activatedInstances"
                ? i18n.t("subscription.usage.free-activations")
                : i18n.t("instance.neon.import.failed.limit-help");
            maybePushNotification(
              seats
                ? i18n.t("subscription.usage.user-count.title")
                : i18n.t("subscription.usage.instance-count.title"),
              [i18n.t("subscription.usage.exceeded", capacity), help].join(" "),
              manage
            );
          } else {
            maybePushNotification(
              `Code ${error.code}: ${Code[error.code]}`,
              error.message
            );
          }
        }
      } else {
        // Other non-grpc errors.
        // E.g,. failed to encode protobuf for request data.
        // or other frontend exception.
        // Expect not to be here.
        maybePushNotification(
          `${i18n.t("common.error")}: ${req.service.name}/${req.method.name}`,
          String(error)
        );
      }
      throw error;
    }
  };

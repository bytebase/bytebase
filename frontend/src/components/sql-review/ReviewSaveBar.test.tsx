import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { ReviewSaveBar } from "./ReviewSaveBar";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, params?: Record<string, string>) =>
      params?.title ? `${key}:${params.title}` : key,
  }),
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

describe("ReviewSaveBar", () => {
  test("uses warning severity when all unresolved saves are unconfirmed", async () => {
    render(
      <ReviewSaveBar
        invalid={false}
        sections={[
          {
            title: "SQL Review",
            draft: {
              isDirty: true,
              saving: false,
              revert: vi.fn(),
              save: async (onError) => {
                onError?.(new ConnectError("timeout", Code.DeadlineExceeded));
                return false;
              },
            },
          },
        ]}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "common.update" }));

    await waitFor(() => {
      const alert = screen.getByRole("alert");
      expect(alert).toHaveClass("border-warning/40");
      expect(alert).not.toHaveClass("border-error/40");
      expect(alert).toHaveTextContent(
        "settings.general.workspace.save-unconfirmed:SQL Review"
      );
    });
  });

  test("uses error severity when a save fails with a confirmed error", async () => {
    render(
      <ReviewSaveBar
        invalid={false}
        sections={[
          {
            title: "SQL Review",
            draft: {
              isDirty: true,
              saving: false,
              revert: vi.fn(),
              save: async (onError) => {
                onError?.(new ConnectError("invalid", Code.InvalidArgument));
                return false;
              },
            },
          },
        ]}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "common.update" }));

    await waitFor(() => {
      const alert = screen.getByRole("alert");
      expect(alert).toHaveClass("border-error/40");
      expect(alert).toHaveTextContent(
        "settings.general.workspace.failed-to-update-setting:SQL Review"
      );
    });
  });

  test("uses error severity when confirmed and unconfirmed failures occur together", async () => {
    render(
      <ReviewSaveBar
        invalid={false}
        sections={[
          {
            title: "AI Review",
            draft: {
              isDirty: true,
              saving: false,
              revert: vi.fn(),
              save: async (onError) => {
                onError?.(new ConnectError("timeout", Code.DeadlineExceeded));
                return false;
              },
            },
          },
          {
            title: "Rules",
            draft: {
              isDirty: true,
              saving: false,
              revert: vi.fn(),
              save: async (onError) => {
                onError?.(new ConnectError("rejected", Code.InvalidArgument));
                return false;
              },
            },
          },
        ]}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "common.update" }));

    await waitFor(() => {
      const alert = screen.getByRole("alert");
      expect(alert).toHaveClass("border-error/40");
      expect(alert).toHaveTextContent(
        "settings.general.workspace.save-unconfirmed:AI Review"
      );
      expect(alert).toHaveTextContent(
        "settings.general.workspace.failed-to-update-setting:Rules"
      );
    });
  });
});

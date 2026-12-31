import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { createRef, type ReactNode } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  type AISetting,
  AISetting_Provider,
  AISettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import type { SectionHandle } from "./useSettingSection";

const mocks = vi.hoisted(() => ({
  getOrFetchSettingByName: vi.fn(),
  upsertSetting: vi.fn(),
  refreshServerInfo: vi.fn(),
  isSaaSMode: false,
  aiEnabled: false as boolean | undefined,
  aiSetting: undefined as AISetting | undefined,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/hooks/useAppState", () => ({
  useServerState: () => ({ isSaaSMode: mocks.isSaaSMode }),
}));
vi.mock("@/lib/productIntro", () => ({
  AI_ASSISTANT_PRODUCT_INTRO: "ai-assistant",
  useProductIntro: vi.fn(),
}));
vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => true,
}));
vi.mock("@/stores/app", () => {
  const state = {
    settingRequests: {} as Record<string, unknown>,
    getSettingByName: () =>
      mocks.aiSetting
        ? { value: { value: { case: "ai", value: mocks.aiSetting } } }
        : undefined,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    upsertSetting: mocks.upsertSetting,
    refreshServerInfo: mocks.refreshServerInfo,
    get serverInfo() {
      return { aiEnabled: mocks.aiEnabled };
    },
  };
  return {
    useAppStore: Object.assign(
      (selector: (value: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});
vi.mock("@/components/ComponentPermissionGuard", () => ({
  ComponentPermissionGuard: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/components/LearnMoreLink", () => ({
  LearnMoreLink: () => null,
}));
vi.mock("@/components/ui/alert", () => ({
  Alert: ({ description }: { description: ReactNode }) => <div>{description}</div>,
}));
vi.mock("@/components/ui/form", () => ({
  FormError: (props: React.HTMLAttributes<HTMLDivElement>) => <div {...props} />,
  FormLabel: (props: React.LabelHTMLAttributes<HTMLLabelElement>) => <label {...props} />,
  FormField: ({ children, title }: { children?: ReactNode; title: ReactNode }) => (
    <div>{title}{children}</div>
  ),
  FormFieldGroup: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  FormSection: ({ children, id }: { children: ReactNode; id?: string }) => (
    <section id={id}>{children}</section>
  ),
}));
vi.mock("@/components/ui/input", () => ({
  Input: (props: React.InputHTMLAttributes<HTMLInputElement>) => <input {...props} />,
}));
vi.mock("@/components/ui/select", () => ({
  Select: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SelectContent: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SelectItem: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SelectTrigger: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SelectValue: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock("@/components/ui/switch", () => ({
  Switch: ({ checked, onCheckedChange }: { checked: boolean; onCheckedChange: (checked: boolean) => void }) => (
    <input
      aria-label="enable-ai"
      type="checkbox"
      checked={checked}
      onChange={(event) => onCheckedChange(event.target.checked)}
    />
  ),
}));

import { AIAugmentationSection } from "./AIAugmentationSection";

describe("AIAugmentationSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.isSaaSMode = false;
    mocks.aiEnabled = false;
    mocks.aiSetting = undefined;
    mocks.upsertSetting.mockResolvedValue(undefined);
    mocks.refreshServerInfo.mockResolvedValue(undefined);
  });

  test.each([
    [true, "available-in-saas"],
    [false, "unavailable-in-saas"],
  ])(
    "shows actual SaaS AI availability when aiEnabled is %s",
    (aiEnabled, message) => {
      mocks.isSaaSMode = true;
      mocks.aiEnabled = aiEnabled;
      render(<AIAugmentationSection title="AI" onDirtyChange={vi.fn()} />);

      expect(
        screen.getByText(`settings.general.workspace.ai-assistant.${message}`)
      ).toBeTruthy();
      expect(
        screen.queryByText(
          "settings.general.workspace.ai-assistant.enabled-in-saas"
        )
      ).toBeNull();
      expect(screen.queryByRole("checkbox", { name: "enable-ai" })).toBeNull();
    }
  );

  test("does not report AI unavailable before server info loads", () => {
    mocks.isSaaSMode = true;
    mocks.aiEnabled = undefined;
    render(<AIAugmentationSection title="AI" onDirtyChange={vi.fn()} />);

    expect(
      screen.queryByText(
        "settings.general.workspace.ai-assistant.unavailable-in-saas"
      )
    ).toBeNull();
  });

  test("exposes the AI settings section as a hash target without scrolling itself", () => {
    const originalUrl = window.location.href;
    const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
    const scrollIntoView = vi.fn();
    HTMLElement.prototype.scrollIntoView = scrollIntoView;
    window.history.replaceState(null, "", "#ai-assistant");

    try {
      const { container } = render(
        <AIAugmentationSection title="AI" onDirtyChange={vi.fn()} />
      );
      expect(container.querySelector("#ai-assistant")).toBeTruthy();
      expect(scrollIntoView).not.toHaveBeenCalled();
    } finally {
      window.history.replaceState(null, "", originalUrl);
      HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
    }
  });

  test("keeps a new toggle and adopts the saved model after a delayed read", async () => {
    const ref = createRef<SectionHandle>();
    const section = () => <AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />;
    const view = render(section());
    const toggle = screen.getByRole("checkbox", { name: "enable-ai" });
    fireEvent.click(toggle);
    mocks.aiSetting = create(AISettingSchema, {
      enabled: false,
      provider: AISetting_Provider.GEMINI,
      endpoint: "https://api.example.com",
      model: "custom-model",
    });
    view.rerender(section());
    expect(toggle).toBeChecked();
    expect(ref.current!.isDirty()).toBe(true);
    await act(async () => ref.current!.update());
    expect(mocks.upsertSetting.mock.calls[0][0].updateMask.paths).toEqual(["value.ai.enabled"]);
  });

  test.each(["model", "endpoint"] as const)("validates a custom %s on blur", (field) => {
    mocks.aiSetting = create(AISettingSchema, {
      enabled: true,
      provider: AISetting_Provider.OPEN_AI,
      endpoint: "https://api.example.com",
      model: "example-model",
    });
    const ref = createRef<SectionHandle>();
    render(<AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />);
    const input = screen.getByLabelText(
      "settings.general.workspace.ai-assistant." + (field === "model" ? "model.name" : "endpoint.self")
    );
    fireEvent.change(input, { target: { value: "  " } });
    expect(ref.current!.isInvalid?.()).toBe(true);
    expect(input).not.toHaveAttribute("aria-describedby");
    fireEvent.blur(input);
    expect(input).toHaveAccessibleDescription("settings.general.workspace.ai-assistant." + field + ".required");
    fireEvent.change(input, { target: { value: mocks.aiSetting[field] } });
    expect(input).not.toHaveAttribute("aria-describedby");
    expect(ref.current!.isInvalid?.()).toBe(false);
    expect(ref.current!.isDirty()).toBe(false);
  });

  test("associates a missing key rejection with the input until corrected", async () => {
    const ref = createRef<SectionHandle>();
    render(<AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />);
    fireEvent.click(screen.getByRole("checkbox", { name: "enable-ai" }));
    mocks.upsertSetting.mockRejectedValueOnce(new ConnectError("API key is required", Code.InvalidArgument));
    await act(async () => {
      await expect(ref.current!.update()).rejects.toMatchObject({ inputId: "ai-api-key" });
    });
    const key = screen.getByLabelText("settings.general.workspace.ai-assistant.api-key.self");
    expect(key).toHaveAccessibleDescription("settings.general.workspace.ai-assistant.api-key.required");
    expect(ref.current!.isInvalid?.()).toBe(true);
    fireEvent.change(key, { target: { value: "example-key" } });
    expect(key).not.toHaveAttribute("aria-describedby");
    expect(ref.current!.isInvalid?.()).toBe(false);
    expect(mocks.upsertSetting).toHaveBeenCalledOnce();
  });

  test("saves AI without depending on a second actuator request", async () => {
    mocks.refreshServerInfo.mockRejectedValue(new Error("refresh failed"));
    const ref = createRef<SectionHandle>();
    render(
      <AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />
    );

    fireEvent.click(screen.getByRole("checkbox", { name: "enable-ai" }));
    await act(async () => ref.current?.update());

    expect(mocks.upsertSetting).toHaveBeenCalledOnce();
    expect(mocks.refreshServerInfo).not.toHaveBeenCalled();
  });

  test("includes the selected provider when creating the AI setting", async () => {
    const ref = createRef<SectionHandle>();
    render(
      <AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />
    );

    fireEvent.click(screen.getByRole("checkbox", { name: "enable-ai" }));
    await act(async () => ref.current?.update());

    const request = mocks.upsertSetting.mock.calls[0][0];
    expect(request.updateMask.paths).toContain("value.ai.provider");
  });

  test.each([
    ["OpenAI", AISetting_Provider.OPEN_AI],
    ["Azure OpenAI", AISetting_Provider.AZURE_OPENAI],
    ["Gemini", AISetting_Provider.GEMINI],
    ["Claude", AISetting_Provider.CLAUDE],
  ])("protects the %s API key while preserving updates", async (_name, provider) => {
    mocks.aiSetting = create(AISettingSchema, {
      enabled: true,
      provider,
      endpoint: "https://api.example.com",
      model: "example-model",
    });
    const ref = createRef<SectionHandle>();
    render(<AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />);

    const input = screen.getByPlaceholderText(
      "common.sensitive-placeholder"
    ) as HTMLInputElement;
    expect(input.type).toBe("password");
    expect(input.autocomplete).toBe("new-password");
    expect(input.closest("[data-agent-sensitive]")).not.toBeNull();
    expect(screen.getByLabelText(
      "settings.general.workspace.ai-assistant.api-key.self"
    )).toBe(input);

    fireEvent.change(input, { target: { value: "example-api-key" } });
    expect(input.type).toBe("password");
    fireEvent.click(screen.getByRole("button", {
      name: "common.toggle-password-visibility",
    }));
    expect(input.type).toBe("text");
    expect(input.value).toBe("example-api-key");

    await act(async () => ref.current?.update());
    const request = mocks.upsertSetting.mock.calls[0][0];
    expect(request.value.value.value.apiKey).toBe("example-api-key");
    expect(request.value.value.value.provider).toBe(provider);
    expect(request.updateMask.paths).toContain("value.ai.api_key");
  });

  test.each(["revert", "update"] as const)(
    "masks the next API key after %s resets a revealed draft",
    async (action) => {
      mocks.aiSetting = create(AISettingSchema, {
        enabled: true,
        provider: AISetting_Provider.GEMINI,
        endpoint: "https://api.example.com",
        model: "example-model",
      });
      const ref = createRef<SectionHandle>();
      render(<AIAugmentationSection ref={ref} title="AI" onDirtyChange={vi.fn()} />);
      const label = "settings.general.workspace.ai-assistant.api-key.self";
      fireEvent.change(screen.getByLabelText(label), {
        target: { value: "example-api-key" },
      });
      fireEvent.click(screen.getByRole("button", {
        name: "common.toggle-password-visibility",
      }));
      expect(screen.getByLabelText(label)).toHaveAttribute("type", "text");

      await act(async () => { await ref.current?.[action](); });

      fireEvent.change(screen.getByLabelText(label), {
        target: { value: "next-example-api-key" },
      });
      expect(screen.getByLabelText(label)).toHaveAttribute("type", "password");
    }
  );
});

import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { SshConnectionForm } from "./SshConnectionForm";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

type SshValue = {
  sshHost: string;
  sshPort: string;
  sshUser: string;
  sshPassword: string;
  sshPrivateKey: string;
  sshHostKey: string;
};

const emptySshValue = (): SshValue => ({
  sshHost: "",
  sshPort: "",
  sshUser: "",
  sshPassword: "",
  sshPrivateKey: "",
  sshHostKey: "",
});

function ControlledSshConnectionForm() {
  const [value, setValue] = useState<SshValue>(emptySshValue);
  return (
    <SshConnectionForm
      value={value}
      onChange={(partial) => setValue((prev) => ({ ...prev, ...partial }))}
    />
  );
}

function mount(node: React.ReactNode) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(node);
  });
  return { container, root };
}

function setInputValue(
  input: HTMLInputElement | HTMLTextAreaElement,
  value: string
) {
  const setter = Object.getOwnPropertyDescriptor(
    Object.getPrototypeOf(input),
    "value"
  )?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

describe("SshConnectionForm", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("renders an SSH tunnel switch", () => {
    const { container, root } = mount(<ControlledSshConnectionForm />);
    expect(container.querySelector('[role="switch"]')).toHaveAttribute(
      "aria-checked",
      "false"
    );

    act(() => {
      root.unmount();
    });
  });

  test("keeps tunnel selected after editing SSH fields before port is entered", () => {
    const { container, root } = mount(<ControlledSshConnectionForm />);
    const tunnelSwitch = container.querySelector(
      '[role="switch"]'
    ) as HTMLElement | null;
    expect(tunnelSwitch).not.toBeNull();

    act(() => {
      tunnelSwitch?.click();
    });

    let userInput = container.querySelector(
      "#sshUser"
    ) as HTMLInputElement | null;
    expect(userInput).not.toBeNull();

    act(() => {
      setInputValue(userInput!, "alice");
    });

    userInput = container.querySelector("#sshUser");
    expect(userInput).not.toBeNull();
    expect(container.querySelector('[role="switch"]')).toHaveAttribute(
      "aria-checked",
      "true"
    );

    act(() => {
      root.unmount();
    });
  });

  test("edits the host key and clears it when the tunnel is turned off", () => {
    const onChange = vi.fn();
    const { container, root } = mount(
      <SshConnectionForm
        value={{ ...emptySshValue(), sshHost: "bastion.example.com" }}
        onChange={onChange}
      />
    );

    act(() => {
      setInputValue(
        container.querySelector<HTMLTextAreaElement>("#sshHostKey")!,
        "ssh-ed25519 AAAA"
      );
    });
    expect(onChange).toHaveBeenLastCalledWith({
      sshHostKey: "ssh-ed25519 AAAA",
    });

    act(() => {
      container.querySelector<HTMLElement>('[role="switch"]')?.click();
    });
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ sshHostKey: "" })
    );

    act(() => {
      root.unmount();
    });
  });
});

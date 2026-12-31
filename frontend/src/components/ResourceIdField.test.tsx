import { act, cleanup, fireEvent, render, waitFor } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { ResourceIdField, type ResourceIdFieldRef } from "./ResourceIdField";

vi.mock("react-i18next", () => {
  // One function for every render, as the real hook returns: the field's
  // effects depend on it.
  const t = (key: string) => key;
  return {
    initReactI18next: { type: "3rdParty", init: () => {} },
    useTranslation: () => ({ t }),
  };
});

describe("ResourceIdField", () => {
  afterEach(cleanup);

  test("focuses the duplicate ID only after the submitted form unlocks", () => {
    const ref = createRef<ResourceIdFieldRef>();
    const onFocus = vi.fn((target: HTMLElement) => target.closest("[inert]"));
    const form = (pending: boolean) => (
      <div inert={pending} onFocus={(event) => onFocus(event.target)}>
        <ResourceIdField ref={ref} resourceName="Instance" value="orders" />
      </div>
    );
    const view = render(form(true));
    view.container.querySelector<HTMLElement>("[inert] > div")!.scrollIntoView = vi.fn();
    act(() => {
      ref.current!.addValidationError("ID already exists", { focus: true });
      view.rerender(form(false));
    });
    expect(view.getByRole("button", { name: "common.edit" })).toHaveFocus();
    expect(onFocus).toHaveReturnedWith(null);
  });

  test("leaves empty title feedback to the parent until the ID is edited", async () => {
    const onValidationChange = vi.fn();
    const view = render(
      <ResourceIdField
        resourceName="Role"
        resourceTitle=""
        value=""
        suffix
        onValidationChange={onValidationChange}
      />
    );
    await waitFor(() => expect(onValidationChange).toHaveBeenCalledWith(false));
    expect(view.queryByRole("alert")).toBeNull();
    expect(view.getByText("resource-id.generation-hint")).toBeVisible();
    expect(view.queryByText("resource-id.cannot-be-changed-later")).toBeNull();
    expect(view.queryByText(/resource-id\.self:/)).toBeNull();
    fireEvent.click(
      view.getByRole("button", { name: "resource-id.set-manually" })
    );
    const field = view.getByRole("textbox", { name: "resource-id.self" });
    expect(field).toBeRequired();
    expect(field).toHaveAccessibleDescription("resource-id.description resource-id.validation.empty");
    expect(field).toHaveAttribute("aria-invalid", "true");
    fireEvent.change(field, { target: { value: "reviewer" } });
    await waitFor(() => expect(onValidationChange).toHaveBeenLastCalledWith(true));
    expect(field).toHaveAccessibleDescription("resource-id.description");
    expect(field).not.toHaveAttribute("aria-invalid");
  });

  test("read-only IDs offer copy without editing or creation hints", () => {
    const view = render(
      <ResourceIdField resourceName="Project" value="payments" readonly />
    );
    expect(view.getByText("payments")).toBeVisible();
    expect(
      view.getByRole("button", { name: "common.copy-resource-id" })
    ).toBeVisible();
    expect(view.queryByRole("button", { name: "common.edit" })).toBeNull();
    expect(view.queryByText("resource-id.cannot-be-changed-later")).toBeNull();

    view.rerender(<ResourceIdField resourceName="Project" value="" readonly />);
    expect(view.container).toBeEmptyDOMElement();
  });

  test("forwards autocomplete to the editable input", () => {
    const { container } = render(
      <ResourceIdField
        value="project-id"
        resourceName="Project"
        autoComplete="off"
      />
    );
    expect(container).toHaveTextContent("resource-id.cannot-be-changed-later");
    expect(container).not.toHaveTextContent("resource-id.generation-hint");
    fireEvent.click(container.querySelector("button")!);

    expect(container.querySelector("input")).toHaveAttribute(
      "autocomplete",
      "off"
    );
  });

  test("regenerates the ID when it is mounted again, unless asked to keep it", async () => {
    const onChange = vi.fn();
    render(
      <ResourceIdField
        suffix
        value="payments-ab12"
        resourceName="Project"
        resourceTitle="Payments"
        onChange={onChange}
      />
    );

    await waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(onChange).not.toHaveBeenCalledWith("payments-ab12");
  });

  test("keeps the ID it is mounted with until the title changes", async () => {
    const onChange = vi.fn();
    const onValidationChange = vi.fn();
    const field = (title: string) => (
      <ResourceIdField
        suffix
        keepInitialValue
        value="payments-ab12"
        resourceName="Project"
        resourceTitle={title}
        onChange={onChange}
        onValidationChange={onValidationChange}
      />
    );
    const { rerender } = render(field("Payments"));

    await waitFor(() => expect(onValidationChange).toHaveBeenCalledWith(true));
    expect(onChange).not.toHaveBeenCalled();

    rerender(field("Billing"));

    await waitFor(() =>
      expect(onChange).toHaveBeenLastCalledWith(
        expect.stringMatching(/^billing-[a-z0-9]{4}$/)
      )
    );
  });

  test("checks the ID it kept, and reports one that is no longer valid", async () => {
    const onChange = vi.fn();
    const onValidationChange = vi.fn();
    const { findByText } = render(
      <ResourceIdField
        suffix
        keepInitialValue
        value="payments-ab12"
        resourceName="Project"
        resourceTitle="Payments"
        validate={async (id) => [
          { type: "error", message: `${id} is taken` },
        ]}
        onChange={onChange}
        onValidationChange={onValidationChange}
      />
    );

    expect(await findByText("payments-ab12 is taken")).toBeInTheDocument();
    expect(onValidationChange).toHaveBeenLastCalledWith(false);
    expect(onChange).not.toHaveBeenCalled();
  });

  test("generates an ID when there is none to keep", async () => {
    const onChange = vi.fn();
    render(
      <ResourceIdField
        suffix
        keepInitialValue
        value=""
        resourceName="Project"
        resourceTitle="Payments"
        onChange={onChange}
      />
    );

    await waitFor(() =>
      expect(onChange).toHaveBeenLastCalledWith(
        expect.stringMatching(/^payments-[a-z0-9]{4}$/)
      )
    );
  });
});

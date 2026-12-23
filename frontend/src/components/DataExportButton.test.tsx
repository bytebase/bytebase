import { Code, ConnectError } from "@connectrpc/connect";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { pushNotification } from "@/stores";
import { ExportDestination, ExportFormat } from "@/types/proto-es/v1/common_pb";
import { type DataExportRequest, DataExportButton } from "./DataExportButton";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { n?: number }) =>
      opts?.n !== undefined ? `${key}:${opts.n}` : key,
  }),
}));

vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));

// Zipping a multi-database download waits on the test, so it can cancel
// while the zip is being generated.
const zipMocks = vi.hoisted(() => ({
  finishZip: undefined as (() => void) | undefined,
  saveAs: vi.fn(),
}));

vi.mock("jszip", () => ({
  default: class {
    file() {}
    generateAsync() {
      return new Promise<Blob>((resolve) => {
        zipMocks.finishZip = () => resolve(new Blob());
      });
    }
  },
}));

vi.mock("file-saver", () => ({ default: zipMocks.saveAs }));

const sharepointUrl =
  "https://contoso.sharepoint.com/sites/Finance/Shared%20Documents/Exports";
const folderUri = `${sharepointUrl}/20261022-main`;

const onExport = vi.fn<(request: DataExportRequest) => void>();

const renderButton = (
  destinations: ExportDestination[],
  maximumExportCount?: number
) =>
  render(
    <DataExportButton
      viewMode="DRAWER"
      supportFormats={[ExportFormat.CSV]}
      supportPassword
      destinations={destinations}
      maximumExportCount={maximumExportCount}
      sharepointUrl={sharepointUrl}
      onExport={onExport}
    />
  );

const openRowLimitPopover = () =>
  fireEvent.click(
    screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
  );

const openDrawer = () =>
  fireEvent.click(screen.getByRole("button", { name: "common.export" }));

const confirmExport = () =>
  fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));

const cancel = () =>
  fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));

describe("DataExportButton destination", () => {
  beforeEach(() => {
    onExport.mockReset();
    vi.mocked(pushNotification).mockReset();
  });

  test("defaults to SharePoint and hides the zip password for it", () => {
    renderButton([ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD]);
    openDrawer();

    const radios = screen.getAllByRole("radio");
    expect(radios).toHaveLength(2);
    expect(radios[0]).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText(decodeURI(sharepointUrl))).toBeInTheDocument();
    expect(
      screen.queryByLabelText("export-data.password-optional")
    ).not.toBeInTheDocument();

    fireEvent.click(radios[1]);
    expect(
      screen.getByLabelText("export-data.password-optional")
    ).toBeInTheDocument();
  });

  test("shows the exported folder instead of downloading", async () => {
    onExport.mockImplementation(({ options, resolve }) => {
      expect(options.destination).toBe(ExportDestination.SHAREPOINT);
      expect(options.password).toBe("");
      resolve({
        sharepoint: [
          { name: "main", database: "main", status: "EXPORTED", uri: folderUri },
        ],
      });
    });
    renderButton([ExportDestination.SHAREPOINT]);
    openDrawer();

    expect(screen.queryAllByRole("radio")).toHaveLength(0);
    expect(
      screen.queryByLabelText("export-data.password-optional")
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));

    await waitFor(() => {
      expect(
        screen.getByText("export-data.sharepoint.exported-title")
      ).toBeInTheDocument();
    });
    expect(screen.getByText(decodeURI(folderUri))).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "export-data.sharepoint.open" })
    ).toHaveAttribute("href", folderUri);
  });

  test("offers download alone with the zip password", () => {
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();

    expect(screen.queryAllByRole("radio")).toHaveLength(0);
    expect(
      screen.queryByText("export-data.destination.self")
    ).not.toBeInTheDocument();
    expect(
      screen.getByLabelText("export-data.password-optional")
    ).toBeInTheDocument();
  });

  test("disables export when no destination is available", () => {
    renderButton([]);
    expect(
      screen.getByRole("button", { name: "common.export" })
    ).toBeDisabled();
  });

  test("shows progress while the export runs", async () => {
    let finish: (() => void) | undefined;
    let reportProgress: DataExportRequest["onProgress"];
    onExport.mockImplementation(({ resolve, onProgress }) => {
      reportProgress = onProgress;
      finish = () => resolve({ sharepoint: [] });
    });
    renderButton([ExportDestination.SHAREPOINT]);
    openDrawer();
    fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));

    expect(screen.getByRole("progressbar")).toHaveAccessibleName(
      /^export-data\.progress\.sharepoint \d+s$/
    );
    act(() => reportProgress?.(1, 3));
    expect(screen.getByRole("progressbar")).toHaveAttribute(
      "aria-valuenow",
      "1"
    );
    expect(screen.getByRole("progressbar")).toHaveAccessibleName(
      /^export-data\.progress\.databases \d+s$/
    );

    await act(async () => finish?.());
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });

  test("explains a long SharePoint export with the elapsed time", async () => {
    vi.useFakeTimers();
    try {
      let finish: (() => void) | undefined;
      onExport.mockImplementation(({ resolve }) => {
        finish = () => resolve({ sharepoint: [] });
      });
      renderButton([ExportDestination.SHAREPOINT]);
      openDrawer();
      fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));

      expect(screen.getByText("0s")).toBeInTheDocument();
      act(() => vi.advanceTimersByTime(10_000));
      expect(screen.getByText("10s")).toBeInTheDocument();
      expect(
        screen.queryByText("export-data.progress.sharepoint-slow")
      ).not.toBeInTheDocument();

      act(() => vi.advanceTimersByTime(65_000));
      expect(screen.getByText("75s")).toBeInTheDocument();
      expect(
        screen.getByText("export-data.progress.sharepoint-slow")
      ).toBeInTheDocument();

      await act(async () => finish?.());
      expect(
        screen.queryByText("export-data.progress.sharepoint-slow")
      ).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  test("keeps a long download's progress unchanged", () => {
    vi.useFakeTimers();
    try {
      onExport.mockImplementation(() => {});
      renderButton([ExportDestination.DOWNLOAD]);
      openDrawer();
      fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));

      act(() => vi.advanceTimersByTime(75_000));
      expect(screen.getByRole("progressbar")).toHaveAccessibleName(
        "export-data.progress.download"
      );
      expect(
        screen.queryByText("export-data.progress.sharepoint-slow")
      ).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("DataExportButton cancel", () => {
  beforeEach(() => {
    onExport.mockReset();
    vi.mocked(pushNotification).mockReset();
    window.URL.createObjectURL = vi.fn(() => "blob:export");
    window.URL.revokeObjectURL = vi.fn();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test("aborts a running download and reports nothing", async () => {
    let signal: AbortSignal | undefined;
    onExport.mockImplementation((request) => {
      signal = request.signal;
      request.signal.addEventListener("abort", () =>
        request.reject(new ConnectError("aborted", Code.Canceled))
      );
    });
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    confirmExport();
    expect(signal?.aborted).toBe(false);

    cancel();

    expect(signal?.aborted).toBe(true);
    await waitFor(() => {
      expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    });
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("saves nothing from a download canceled as it finished", async () => {
    onExport.mockImplementation((request) => {
      request.signal.addEventListener("abort", () =>
        request.resolve([{ content: new Uint8Array([1]), filename: "a.zip" }])
      );
    });
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    confirmExport();
    cancel();

    await waitFor(() => {
      expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    });
    expect(window.URL.createObjectURL).not.toHaveBeenCalled();
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("saves nothing from a multi-database download canceled while zipping", async () => {
    zipMocks.finishZip = undefined;
    zipMocks.saveAs.mockReset();
    onExport.mockImplementation(({ resolve }) =>
      resolve([
        { content: new Uint8Array([1]), filename: "a.zip" },
        { content: new Uint8Array([2]), filename: "b.zip" },
      ])
    );
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    confirmExport();
    await waitFor(() => expect(zipMocks.finishZip).toBeDefined());

    cancel();
    await act(async () => zipMocks.finishZip?.());

    await waitFor(() => {
      expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    });
    expect(zipMocks.saveAs).not.toHaveBeenCalled();
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("shows what a canceled SharePoint export left behind", async () => {
    onExport.mockImplementation((request) => {
      request.signal.addEventListener("abort", () =>
        request.resolve({
          sharepoint: [{ name: "main", database: "main", status: "CANCELED" }],
        })
      );
    });
    renderButton([ExportDestination.SHAREPOINT]);
    openDrawer();
    confirmExport();
    cancel();

    await waitFor(() => {
      expect(
        screen.getByText("export-data.sharepoint.canceled-description")
      ).toBeInTheDocument();
    });
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("retries failed SharePoint databases with the same options", async () => {
    onExport.mockImplementationOnce(({ resolve }) =>
      resolve({
        sharepoint: [
          { name: "a", database: "a", status: "EXPORTED", uri: folderUri },
          {
            name: "b",
            database: "b",
            status: "FAILED",
            failure: { message: "boom" },
          },
        ],
      })
    );
    renderButton([ExportDestination.SHAREPOINT]);
    openDrawer();
    confirmExport();
    const retry = await screen.findByRole("button", {
      name: "export-data.sharepoint.retry-failed",
    });

    onExport.mockImplementationOnce(({ resolve }) =>
      resolve({
        sharepoint: [
          { name: "b", database: "b", status: "EXPORTED", uri: folderUri },
        ],
      })
    );
    fireEvent.click(retry);

    await waitFor(() => {
      expect(
        screen.getByText("export-data.sharepoint.exported-title")
      ).toBeInTheDocument();
    });
    expect(onExport).toHaveBeenCalledTimes(2);
    const [first, second] = onExport.mock.calls.map(([request]) => request);
    expect(first.databases).toBeUndefined();
    expect(second.databases).toEqual(["b"]);
    expect(second.options).toEqual(first.options);
    expect(screen.getAllByRole("listitem")).toHaveLength(2);
    expect(
      screen.queryByRole("button", {
        name: "export-data.sharepoint.retry-failed",
      })
    ).not.toBeInTheDocument();
  });

  const pressEscape = () =>
    fireEvent.keyDown(document.activeElement ?? document.body, {
      key: "Escape",
    });

  const pressOutside = () => {
    fireEvent.pointerDown(document.body);
    fireEvent.mouseDown(document.body);
    fireEvent.pointerUp(document.body);
    fireEvent.mouseUp(document.body);
    fireEvent.click(document.body);
  };

  const startPendingExport = () => {
    let signal: AbortSignal | undefined;
    onExport.mockImplementation((request) => {
      signal = request.signal;
    });
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    confirmExport();
    return () => signal;
  };

  test("Escape and an outside click close the drawer when no export runs", async () => {
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    pressEscape();
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    openDrawer();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    pressOutside();
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
  });

  test("Escape and an outside click keep a running export open and running", () => {
    const signal = startPendingExport();

    pressEscape();
    pressOutside();

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("progressbar")).toBeInTheDocument();
    expect(signal()?.aborted).toBe(false);
  });

  test("the close button aborts a running export", async () => {
    const signal = startPendingExport();

    fireEvent.click(screen.getByRole("button", { name: "common.close" }));

    expect(signal()?.aborted).toBe(true);
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
  });

  test("the password dialog stays open on Escape and an outside click while exporting", async () => {
    let signal: AbortSignal | undefined;
    onExport.mockImplementation((request) => {
      signal = request.signal;
    });
    render(
      <DataExportButton
        viewMode="DROPDOWN"
        supportFormats={[ExportFormat.CSV]}
        supportPassword
        onExport={onExport}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: "common.export" }));
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "sql-editor.download-as-file" })
    );
    fireEvent.click(await screen.findByRole("button", { name: "common.export" }));

    pressEscape();
    pressOutside();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(signal?.aborted).toBe(false);

    cancel();
    expect(signal?.aborted).toBe(true);
  });
});

describe("DataExportButton row limits", () => {
  beforeEach(() => {
    onExport.mockReset();
    vi.mocked(pushNotification).mockReset();
  });

  test("SharePoint without policy cap starts at 1000, offers All rows, and submits limit 0", async () => {
    onExport.mockImplementation(({ resolve }) => resolve({ sharepoint: [] }));
    renderButton([ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD]);
    openDrawer();

    const rowTrigger = screen.getByRole("button", {
      name: /^sql-editor\.result-limit\.self/,
    });
    expect(rowTrigger).toHaveTextContent("common.rows.n-rows:1000");

    openRowLimitPopover();
    const allRowsButton = await screen.findByRole("button", {
      name: "export-data.all-rows",
    });
    fireEvent.click(allRowsButton);

    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("export-data.all-rows");

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(0);
    expect(onExport.mock.calls[0][0].options.destination).toBe(
      ExportDestination.SHAREPOINT
    );
  });

  test("SharePoint with active policy row cap hides All rows and clamps to policy cap", async () => {
    onExport.mockImplementation(({ resolve }) => resolve({ sharepoint: [] }));
    renderButton([ExportDestination.SHAREPOINT], 5000);
    openDrawer();
    openRowLimitPopover();

    const input = await screen.findByRole("spinbutton");
    expect(
      screen.queryByRole("button", { name: "export-data.all-rows" })
    ).not.toBeInTheDocument();

    fireEvent.change(input, { target: { value: "99999" } });
    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(5000);
  });

  test("Download without policy cap hides All rows and caps at 100000", async () => {
    onExport.mockImplementation(({ resolve }) => resolve([]));
    renderButton([ExportDestination.DOWNLOAD]);
    openDrawer();
    openRowLimitPopover();

    const input = await screen.findByRole("spinbutton");
    expect(
      screen.queryByRole("button", { name: "export-data.all-rows" })
    ).not.toBeInTheDocument();

    fireEvent.change(input, { target: { value: "250000" } });
    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(100000);
  });

  test("switching from SharePoint All rows to Download resets limit to 100000", async () => {
    onExport.mockImplementation(({ resolve }) => resolve([]));
    renderButton([ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD]);
    openDrawer();
    openRowLimitPopover();

    fireEvent.click(
      await screen.findByRole("button", { name: "export-data.all-rows" })
    );
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("export-data.all-rows");

    const radios = screen.getAllByRole("radio");
    fireEvent.click(radios[1]);

    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:100000");

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(100000);
    expect(onExport.mock.calls[0][0].options.destination).toBe(
      ExportDestination.DOWNLOAD
    );
  });

  test("switching from SharePoint custom >100000 limit to Download resets limit to 100000", async () => {
    onExport.mockImplementation(({ resolve }) => resolve([]));
    renderButton([ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD]);
    openDrawer();
    openRowLimitPopover();

    const input = await screen.findByRole("spinbutton");
    fireEvent.change(input, { target: { value: "250000" } });
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:250000");

    const radios = screen.getAllByRole("radio");
    fireEvent.click(radios[1]);

    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:100000");

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(100000);
  });

  test("policy cap above 100000 applies to SharePoint while Download stays capped at 100000", async () => {
    onExport.mockImplementation(({ resolve }) => resolve([]));
    renderButton(
      [ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD],
      500_000
    );
    openDrawer();
    openRowLimitPopover();

    const input = await screen.findByRole("spinbutton");
    expect(
      screen.queryByRole("button", { name: "export-data.all-rows" })
    ).not.toBeInTheDocument();

    fireEvent.change(input, { target: { value: "500000" } });
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:500000");

    const radios = screen.getAllByRole("radio");
    fireEvent.click(radios[1]);

    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:100000");

    openRowLimitPopover();
    const downloadInput = await screen.findByRole("spinbutton");
    fireEvent.change(downloadInput, { target: { value: "500000" } });

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.destination).toBe(
      ExportDestination.DOWNLOAD
    );
    expect(onExport.mock.calls[0][0].options.limit).toBe(100000);
  });

  test("clamps All rows when maximumExportCount resolves after drawer opens", async () => {
    onExport.mockImplementation(({ resolve }) => resolve({ sharepoint: [] }));
    const { rerender } = renderButton([
      ExportDestination.SHAREPOINT,
      ExportDestination.DOWNLOAD,
    ]);
    openDrawer();
    openRowLimitPopover();

    fireEvent.click(
      await screen.findByRole("button", { name: "export-data.all-rows" })
    );
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("export-data.all-rows");

    rerender(
      <DataExportButton
        viewMode="DRAWER"
        supportFormats={[ExportFormat.CSV]}
        supportPassword
        destinations={[ExportDestination.SHAREPOINT, ExportDestination.DOWNLOAD]}
        maximumExportCount={5000}
        sharepointUrl={sharepointUrl}
        onExport={onExport}
      />
    );

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
      ).toHaveTextContent("common.rows.n-rows:5000");
    });

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(5000);
  });

  test("clamps custom >100000 limit when maximumExportCount resolves lower", async () => {
    onExport.mockImplementation(({ resolve }) => resolve({ sharepoint: [] }));
    const { rerender } = renderButton([ExportDestination.SHAREPOINT]);
    openDrawer();
    openRowLimitPopover();

    const input = await screen.findByRole("spinbutton");
    fireEvent.change(input, { target: { value: "250000" } });
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("common.rows.n-rows:250000");

    rerender(
      <DataExportButton
        viewMode="DRAWER"
        supportFormats={[ExportFormat.CSV]}
        supportPassword
        destinations={[ExportDestination.SHAREPOINT]}
        maximumExportCount={500}
        sharepointUrl={sharepointUrl}
        onExport={onExport}
      />
    );

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
      ).toHaveTextContent("common.rows.n-rows:500");
    });

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.limit).toBe(500);
  });

  test("reconciles destination and clamps All rows when SharePoint is removed", async () => {
    onExport.mockImplementation(({ resolve }) => resolve([]));
    const { rerender } = renderButton([
      ExportDestination.SHAREPOINT,
      ExportDestination.DOWNLOAD,
    ]);
    openDrawer();
    openRowLimitPopover();

    fireEvent.click(
      await screen.findByRole("button", { name: "export-data.all-rows" })
    );
    expect(
      screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
    ).toHaveTextContent("export-data.all-rows");

    rerender(
      <DataExportButton
        viewMode="DRAWER"
        supportFormats={[ExportFormat.CSV]}
        supportPassword
        destinations={[ExportDestination.DOWNLOAD]}
        sharepointUrl={sharepointUrl}
        onExport={onExport}
      />
    );

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /^sql-editor\.result-limit\.self/ })
      ).toHaveTextContent("common.rows.n-rows:100000");
    });

    confirmExport();
    await waitFor(() => expect(onExport).toHaveBeenCalledTimes(1));
    expect(onExport.mock.calls[0][0].options.destination).toBe(
      ExportDestination.DOWNLOAD
    );
    expect(onExport.mock.calls[0][0].options.limit).toBe(100000);
  });
});

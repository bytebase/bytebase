import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";
import { AgentSqlCode } from "./AgentSqlCode";

afterEach(cleanup);

describe("AgentSqlCode", () => {
  test("highlights SQL without changing its text or code layout", () => {
    const sql = "  SELECT 'example', 42\nFROM employee; -- comment\n";
    const { container } = render(
      <pre>
        <AgentSqlCode sql={sql} className="block font-mono text-xs" />
      </pre>
    );
    const code = container.querySelector("code")!;

    expect(code.textContent).toBe(sql);
    expect(code.querySelector(".hljs-keyword")).toHaveTextContent("SELECT");
    expect(code.querySelector(".hljs-string")).toHaveTextContent("'example'");
    expect(code.querySelector(".hljs-comment")).toHaveTextContent("-- comment");
    expect(code).toHaveClass("block", "font-mono", "text-xs");
    expect(code).not.toHaveClass("hljs");
  });

  test("keeps HTML in SQL strings and comments as inert text", () => {
    const sql =
      "SELECT '<img src=x onerror=alert(1)>'; -- <script>alert(1)</script>";
    const { container } = render(<AgentSqlCode sql={sql} />);

    expect(container.querySelector("code")?.textContent).toBe(sql);
    expect(container.querySelector(".hljs-string")).toHaveTextContent(
      "'<img src=x onerror=alert(1)>'"
    );
    expect(container.querySelector("img, script, [onerror]")).toBeNull();
  });

  test("updates highlighted tokens when the SQL changes", () => {
    const { container, rerender } = render(<AgentSqlCode sql="SELECT 1;" />);

    rerender(<AgentSqlCode sql="UPDATE employee SET active = true;" />);

    expect(container.querySelector("code")?.textContent).toBe(
      "UPDATE employee SET active = true;"
    );
    expect(container.querySelector(".hljs-keyword")).toHaveTextContent("UPDATE");
    expect(container).not.toHaveTextContent("SELECT");
  });
});

import { describe, expect, test } from "vitest";
import {
  detectBinaryFormat,
  getBinaryFormatByColumnType,
} from "./binary-format";

describe("getBinaryFormatByColumnType", () => {
  test.each([
    ["RAW", "HEX"],
    ["LONGRAW", "HEX"],
    ["BYTEA", "HEX"],
    ["BIT", "BINARY"],
    ["VARCHAR", undefined],
  ])("%s → %s", (columnType, want) => {
    expect(getBinaryFormatByColumnType(columnType)).toBe(want);
  });
});

describe("detectBinaryFormat", () => {
  test("shows an Oracle BLOB that is not text as hex", () => {
    expect(
      detectBinaryFormat({
        bytesValue: new Uint8Array([0x00, 0xff, 0x41]),
        columnType: "LONGRAW",
      })
    ).toBe("HEX");
  });
});

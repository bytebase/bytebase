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

  test.each([
    ["BYTEA", 0x00, "HEX"],
    ["BYTEA", 0x01, "HEX"],
    ["BIT", 0x01, "BOOLEAN"],
  ])("a single byte in a %s column of %d → %s", (columnType, byte, want) => {
    expect(
      detectBinaryFormat({ bytesValue: new Uint8Array([byte]), columnType })
    ).toBe(want);
  });

  test("shows a BIT value whose bytes are printable as binary digits", () => {
    expect(
      detectBinaryFormat({
        bytesValue: new Uint8Array([0x41]),
        columnType: "BIT",
      })
    ).toBe("BINARY");
  });

  test("shows a printable BINARY value as text", () => {
    expect(
      detectBinaryFormat({
        bytesValue: new Uint8Array([0x41, 0x42]),
        columnType: "VARBINARY",
      })
    ).toBe("TEXT");
  });
});

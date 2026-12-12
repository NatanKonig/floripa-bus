import { describe, expect, it } from "vitest";
import { formatClock, formatNumericDay } from "./format";

describe("formatClock", () => {
  it("passa da meia-noite volta a 00", () => expect(formatClock(24 * 3600 + 90)).toBe("00:01"));
});

describe("formatNumericDay", () => {
  it("dia/mês/ano", () => expect(formatNumericDay("2026-12-11")).toBe("11/12/2026"));
});

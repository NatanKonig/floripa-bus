import { describe, expect, it } from "vitest";
import { dayKind, hourlyMedian, hourlyPath, lineChartsHtml, niceTop } from "./charts";
import type { DayHistory } from "./live";

describe("hourlyPath", () => {
  it("interrompe nas horas sem medida", () => {
    const values: (number | null)[] = Array(24).fill(null);
    values[0] = 0;
    values[1] = 10;
    values[3] = 5;
    expect(hourlyPath(values, 240, 100, 10)).toBe("M5.0,100.0L15.0,0.0M35.0,50.0");
  });
});

describe("hourlyMedian", () => {
  const day = (value: number | null) => Array(24).fill(value);
  const testCases: { name: string; days: (number | null)[][]; want: number | null }[] = [
    { name: "ímpar", days: [day(1), day(5), day(3)], want: 3 },
    { name: "par", days: [day(2), day(4)], want: 3 },
    { name: "ignora vazios", days: [day(null), day(7)], want: 7 },
    { name: "tudo vazio", days: [day(null)], want: null },
  ];
  for (const { name, days, want } of testCases) {
    it(name, () => expect(hourlyMedian(days)).toEqual(Array(24).fill(want)));
  }
});

describe("niceTop", () => {
  const testCases: { value: number; want: number }[] = [
    { value: 7, want: 8 },
    { value: 23, want: 25 },
    { value: 140, want: 150 },
    { value: 0, want: 1 },
  ];
  for (const { value, want } of testCases) it(`${value} → ${want}`, () => expect(niceTop(value)).toBe(want));
});

describe("dayKind", () => {
  const testCases: { day: string; want: string }[] = [
    { day: "2026-12-11", want: "útil" },
    { day: "2026-12-12", want: "sábado" },
    { day: "2026-12-13", want: "domingo" },
  ];
  for (const { day, want } of testCases) it(`${day} é ${want}`, () => expect(dayKind(day)).toBe(want));
});

describe("lineChartsHtml", () => {
  const day = (date: string, complete: boolean): DayHistory => ({
    day: date,
    buses: Array(24).fill(complete ? 10 : 0),
    seen: Array(24).fill(0),
    scheduled: Array(24).fill(0),
    headwayMinutes: Array(24).fill(null),
    tripMinutes: Array(24).fill(null),
    complete,
  });
  const testCases: { name: string; history: DayHistory[]; want: string }[] = [
    {
      name: "compara só com dias completos do mesmo tipo",
      history: [day("2026-12-04", false), day("2026-12-07", true), day("2026-12-08", true), day("2026-12-12", true), day("2026-12-09", true)],
      want: "2 dias úteis anteriores",
    },
    { name: "avisa quando não há dia completo", history: [day("2026-12-07", false), day("2026-12-08", true)], want: "ainda sem outro dia útil completo" },
  ];
  for (const { name, history, want } of testCases) it(name, () => expect(lineChartsHtml(history, 12)).toContain(want));
});

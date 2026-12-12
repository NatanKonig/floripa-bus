import { describe, expect, it } from "vitest";
import { busesByMinute } from "./summary";
import type { Trip } from "./trips";

function trip(vehicleId: string, startMinute: number, endMinute: number): Trip {
  return { routeId: 1, vehicleId, path: [[0, 0], [0.01, 0]], timestamps: [startMinute * 60, endMinute * 60 + 30] };
}

describe("busesByMinute", () => {
  it("conta quem está na rua em cada minuto, inclusive o último", () => {
    const got = busesByMinute([trip("a", 1, 3), trip("b", 2, 2)]);
    expect(got.slice(0, 5)).toEqual([0, 1, 2, 1, 0]);
    expect(got).toHaveLength(1440);
  });
});

import { describe, expect, it } from "vitest";
import { cleanStopName, fractionAtTime, groupStops, pointAtFraction, type NetworkStop } from "./live";
import { metersPerDegree, type LngLat, type Reading } from "./trips";

describe("fractionAtTime", () => {
  const fiveKilometers: LngLat[] = [[0, 0], [5_000 / metersPerDegree, 0]];
  const readings: Reading[] = [[100, 0.1], [130, 0.2], [160, 0.19], [190, 0.3]];
  const testCases: { name: string; seconds: number; want: number }[] = [
    { name: "antes da primeira leitura espera nela", seconds: 50, want: 0.1 },
    { name: "interpola entre duas leituras", seconds: 115, want: 0.15 },
    { name: "recuo do GPS vira parada", seconds: 145, want: 0.2 },
    { name: "depois da última fica nela", seconds: 500, want: 0.3 },
  ];
  for (const { name, seconds, want } of testCases) {
    it(name, () => expect(fractionAtTime(readings, fiveKilometers, seconds)).toBeCloseTo(want));
  }

  it("sem leituras não tem posição", () => expect(fractionAtTime([], fiveKilometers, 100)).toBeNull());
  it("leitura única não tem trecho limpo", () => expect(fractionAtTime([[100, 0.4]], fiveKilometers, 100)).toBeNull());
  it("buraco longo: usa só o trecho mais recente", () => {
    expect(fractionAtTime([[0, 0.1], [30, 0.12], [1000, 0.5], [1030, 0.52]], fiveKilometers, 10)).toBeCloseTo(0.5);
  });
});

describe("pointAtFraction", () => {
  const shape: LngLat[] = [[0, 0], [1, 0], [1, 1]];
  const testCases: { fraction: number; want: LngLat }[] = [
    { fraction: 0, want: [0, 0] },
    { fraction: 0.25, want: [0.5, 0] },
    { fraction: 0.75, want: [1, 0.5] },
    { fraction: 1, want: [1, 1] },
  ];
  for (const { fraction, want } of testCases) {
    it(`fração ${fraction} cai em ${want}`, () => {
      const got = pointAtFraction(shape, fraction);
      expect(got[0]).toBeCloseTo(want[0]);
      expect(got[1]).toBeCloseTo(want[1]);
    });
  }
});

describe("groupStops", () => {
  const stop = (sequence: number, name: string): NetworkStop => ({ sequence, name, lng: 0, lat: 0 });
  it("junta só paradas seguidas com o mesmo nome", () => {
    const got = groupStops([stop(1, "Terminal"), stop(2, "Avenida"), stop(3, "Avenida"), stop(4, "Praça"), stop(5, "Avenida")]);
    expect(got).toEqual([
      { name: "Terminal", first: 1, last: 1, count: 1 },
      { name: "Avenida", first: 2, last: 3, count: 2 },
      { name: "Praça", first: 4, last: 4, count: 1 },
      { name: "Avenida", first: 5, last: 5, count: 1 },
    ]);
  });
});

describe("cleanStopName", () => {
  it("tira espaço duplo e das pontas", () => expect(cleanStopName("  Rodovia  SC 401 ")).toBe("Rodovia SC 401"));
});

import { describe, expect, it } from "vitest";
import { buildPath, cleanReadings, cumulativeLengths, positionAt, type LngLat, type Reading } from "./trips";

// Trajeto em L: 10 de comprimento, com o vértice da curva em 6.
const shape: LngLat[] = [[0, 0], [6, 0], [6, 4]];
const lengths = cumulativeLengths(shape);

describe("cleanReadings", () => {
  const routeMeters = 1_000;
  const testCases: { name: string; readings: Reading[]; want: Reading[][] }[] = [
    { name: "fração que recua fica parada", readings: [[0, 0.5], [20, 0.48], [40, 0.6]], want: [[[0, 0.5], [20, 0.5], [40, 0.6]]] },
    { name: "acima de 90 km/h é descartado", readings: [[0, 0.1], [20, 0.9], [40, 0.15]], want: [[[0, 0.1], [40, 0.15]]] },
    { name: "buraco longo quebra a viagem", readings: [[0, 0.1], [20, 0.2], [900, 0.5], [920, 0.6]], want: [[[0, 0.1], [20, 0.2]], [[900, 0.5], [920, 0.6]]] },
    { name: "trecho de uma leitura some", readings: [[0, 0.1], [900, 0.5]], want: [] },
  ];
  for (const testCase of testCases) {
    it(testCase.name, () => expect(cleanReadings(testCase.readings, routeMeters)).toEqual(testCase.want));
  }
});

describe("buildPath", () => {
  it("passa pela curva com o horário interpolado pela distância", () => {
    const got = buildPath(shape, lengths, [[0, 0.2], [80, 1]]);
    expect(got.path).toEqual([[2, 0], [6, 0], [6, 4]]);
    expect(got.timestamps).toEqual([0, 40, 80]);
  });

  it("não repete o vértice quando a leitura cai em cima dele", () => {
    const got = buildPath(shape, lengths, [[0, 0], [60, 0.6], [100, 1]]);
    expect(got.path).toEqual([[0, 0], [6, 0], [6, 4]]);
    expect(got.timestamps).toEqual([0, 60, 100]);
  });
});

describe("positionAt", () => {
  const trip = { routeId: 1, vehicleId: "1", ...buildPath(shape, lengths, [[0, 0.2], [80, 1]]) };
  const testCases: { seconds: number; want: LngLat | null }[] = [
    { seconds: 20, want: [4, 0] },
    { seconds: 60, want: [6, 2] },
    { seconds: -1, want: null },
    { seconds: 81, want: null },
  ];
  for (const testCase of testCases) {
    it(`em ${testCase.seconds}s`, () => expect(positionAt(trip, testCase.seconds)).toEqual(testCase.want));
  }
});

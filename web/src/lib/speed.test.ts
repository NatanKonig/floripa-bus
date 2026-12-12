import { describe, expect, it } from "vitest";
import { cityMedianKmh, hourlyByCell, kmhAt, speedColor, streetSegments, type HourlyKmh, type SpeedData } from "./speed";
import type { LngLat } from "./trips";

const data: SpeedData = {
  from: "2026-12-08",
  to: "2026-12-12",
  cells: [
    [-48.5, -27.5, [[10, 40], [11, 20]]],
    [-48.4, -27.4, [[10, 10]]],
  ],
};
const cells = hourlyByCell(data);

describe("streetSegments", () => {
  it("liga o trecho à célula do ponto médio e não repete trecho de outra linha", () => {
    const shape: LngLat[] = [[-48.501, -27.5], [-48.499, -27.5], [-48.2, -27.2]];
    const got = streetSegments([shape, shape], cells);
    expect(got).toHaveLength(1);
    expect(got[0].path).toEqual([[-48.501, -27.5], [-48.499, -27.5]]);
    expect(got[0].kmhByHour[10]).toBe(40);
  });
});

describe("kmhAt", () => {
  const kmhByHour: HourlyKmh = cells.get("-19400,-11000")!;
  const testCases = [
    { name: "hora cheia", hour: 10, want: 40 },
    { name: "meia hora interpola", hour: 10.5, want: 30 },
    { name: "vizinha sem medida usa a mais próxima", hour: 11.4, want: 20 },
    { name: "longe de qualquer medida", hour: 3, want: null },
  ];
  for (const testCase of testCases) {
    it(testCase.name, () => expect(kmhAt(kmhByHour, testCase.hour)).toBe(testCase.want));
  }
});

describe("cityMedianKmh", () => {
  it("mediana das células com medida", () => expect(cityMedianKmh(cells.values(), 10)).toBe(25));
  it("nula sem nenhuma medida", () => expect(cityMedianKmh(cells.values(), 3)).toBeNull());
});

describe("speedColor", () => {
  it("abaixo do piso é o tom mais escuro", () => expect(speedColor(0)).toEqual([70, 30, 8]));
  it("acima do topo satura no mais claro", () => expect(speedColor(80)).toEqual([255, 232, 140]));
  it("meio da escala", () => expect(speedColor(22)).toEqual([163, 131, 74]));
});

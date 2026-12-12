import type { LngLat } from "./trips";

export interface SpeedData {
  from: string;
  to: string;
  cells: [lng: number, lat: number, hours: [hour: number, medianKmh: number][]][];
}

export type Color = [number, number, number];

// Velocidade mediana por hora de uma célula de ~250 m (null = sem medida).
export type HourlyKmh = (number | null)[];

export interface StreetSegment {
  path: [LngLat, LngLat];
  kmhByHour: HourlyKmh;
}

// O mesmo passo do ST_SnapToGrid do export-speed.sql.
const gridStep = 0.0025;

const cellKey = ([lng, lat]: LngLat) => `${Math.round(lng / gridStep)},${Math.round(lat / gridStep)}`;

export function hourlyByCell(data: SpeedData): Map<string, HourlyKmh> {
  const cells = new Map<string, HourlyKmh>();
  for (const [lng, lat, hours] of data.cells) {
    const kmhByHour: HourlyKmh = Array(24).fill(null);
    for (const [hour, kmh] of hours) kmhByHour[hour] = kmh;
    cells.set(cellKey([lng, lat]), kmhByHour);
  }
  return cells;
}

// Cada trecho entre dois vértices de um trajeto herda a célula do seu ponto
// médio; trechos repetidos por várias linhas entram uma vez só.
export function streetSegments(shapes: LngLat[][], cells: Map<string, HourlyKmh>): StreetSegment[] {
  const seen = new Set<string>();
  const segments: StreetSegment[] = [];
  for (const shape of shapes) {
    for (let index = 1; index < shape.length; index++) {
      const start = shape[index - 1];
      const end = shape[index];
      const id = `${start}|${end}`;
      if (seen.has(id)) continue;
      seen.add(id);
      const kmhByHour = cells.get(cellKey([(start[0] + end[0]) / 2, (start[1] + end[1]) / 2]));
      if (kmhByHour) segments.push({ path: [start, end], kmhByHour });
    }
  }
  return segments;
}

// Hora fracionária (17.5 = 17h30) interpolada entre as horas vizinhas.
export function kmhAt(kmhByHour: HourlyKmh, hour: number): number | null {
  const lower = Math.floor(hour) % 24;
  const upper = (lower + 1) % 24;
  const ratio = hour - Math.floor(hour);
  const [a, b] = [kmhByHour[lower], kmhByHour[upper]];
  if (a === null) return ratio > 0.5 ? b : null;
  if (b === null) return ratio <= 0.5 ? a : null;
  return a + (b - a) * ratio;
}

export function cityMedianKmh(cells: Iterable<HourlyKmh>, hour: number): number | null {
  const values: number[] = [];
  for (const kmhByHour of cells) {
    const kmh = kmhByHour[hour];
    if (kmh !== null) values.push(kmh);
  }
  if (values.length === 0) return null;
  values.sort((a, b) => a - b);
  const middle = values.length >> 1;
  return values.length % 2 ? values[middle] : (values[middle - 1] + values[middle]) / 2;
}

// Escala sequencial de um só tom, o amarelo das linhas: mais claro = mais rápido.
// O domínio cobre a faixa onde estão quase todos os trechos, para os tons se separarem.
const slowColor: Color = [70, 30, 8];
const fastColor: Color = [255, 232, 140];
export const bottomKmh = 8;
export const topKmh = 36;

export function speedColor(kmh: number): Color {
  const ratio = Math.min(1, Math.max(0, (kmh - bottomKmh) / (topKmh - bottomKmh)));
  return slowColor.map((channel, index) => Math.round(channel + (fastColor[index] - channel) * ratio)) as Color;
}

export type LngLat = [number, number];

export type Reading = [seconds: number, fraction: number];

export interface DayData {
  day: string;
  routes: Record<string, [shortName: string, longName: string, color: string]>;
  shapes: Record<string, LngLat[]>;
  runs: [tripId: number, routeId: number, vehicleId: string, readings: Reading[]][];
}

export interface Manifest {
  positions: number;
  vehicles: number;
  since: string;
  days: [day: string, positions: number, vehicles: number][];
}

export interface Trip {
  routeId: number;
  vehicleId: string;
  path: LngLat[];
  timestamps: number[];
}

const maxGapSeconds = 300;
const maxSpeedMetersPerSecond = 25;
export const metersPerDegree = 105_000;

// Divide as leituras em trechos contínuos. A fração nunca recua (o GPS oscila
// em volta do trajeto); acima de 90 km/h é erro de projeção, comum em trajeto
// que passa duas vezes pelo mesmo lugar; e um buraco longo quebra a viagem,
// para o ônibus não "voar" por onde não foi visto.
export function cleanReadings(readings: Reading[], routeMeters: number): Reading[][] {
  const segments: Reading[][] = [];
  let current: Reading[] = [];
  for (const [seconds, fraction] of readings) {
    const last = current[current.length - 1];
    if (last && seconds - last[0] > maxGapSeconds) {
      segments.push(current);
      current = [];
    } else if (last && (fraction - last[1]) * routeMeters > maxSpeedMetersPerSecond * Math.max(1, seconds - last[0])) {
      continue;
    }
    const previous = current[current.length - 1];
    current.push([seconds, previous ? Math.max(fraction, previous[1]) : fraction]);
  }
  segments.push(current);
  return segments.filter((segment) => segment.length >= 2);
}

// Distâncias em graus, como o ST_LineLocatePoint do PostGIS que gerou a fração.
export function cumulativeLengths(shape: LngLat[]): number[] {
  const lengths = [0];
  for (let index = 1; index < shape.length; index++) {
    const [x0, y0] = shape[index - 1];
    const [x1, y1] = shape[index];
    lengths.push(lengths[index - 1] + Math.hypot(x1 - x0, y1 - y0));
  }
  return lengths;
}

export function pointAtDistance(shape: LngLat[], lengths: number[], distance: number): LngLat {
  let low = 0;
  let high = lengths.length - 1;
  while (high - low > 1) {
    const middle = (low + high) >> 1;
    if (lengths[middle] <= distance) low = middle;
    else high = middle;
  }
  const span = lengths[high] - lengths[low];
  const ratio = span > 0 ? (distance - lengths[low]) / span : 0;
  const [x0, y0] = shape[low];
  const [x1, y1] = shape[high];
  return [x0 + (x1 - x0) * ratio, y0 + (y1 - y0) * ratio];
}

// Entre duas leituras o ônibus percorre os vértices do trajeto entre elas,
// com o horário interpolado pela distância: ele anda pela rua, não em linha reta.
export function buildPath(shape: LngLat[], lengths: number[], readings: Reading[]): Pick<Trip, "path" | "timestamps"> {
  const total = lengths[lengths.length - 1];
  const path: LngLat[] = [];
  const timestamps: number[] = [];
  let vertex = 0;
  readings.forEach(([seconds, fraction], index) => {
    const distance = fraction * total;
    if (index > 0) {
      const [previousSeconds, previousFraction] = readings[index - 1];
      const previousDistance = previousFraction * total;
      while (vertex < lengths.length && lengths[vertex] <= previousDistance) vertex++;
      for (; vertex < lengths.length && lengths[vertex] < distance; vertex++) {
        const ratio = (lengths[vertex] - previousDistance) / (distance - previousDistance);
        path.push(shape[vertex]);
        timestamps.push(previousSeconds + (seconds - previousSeconds) * ratio);
      }
    }
    path.push(pointAtDistance(shape, lengths, distance));
    timestamps.push(seconds);
  });
  return { path, timestamps };
}

export function buildTrips(data: DayData): Trip[] {
  const lengthsByTrip = new Map<string, number[]>();
  const trips: Trip[] = [];
  for (const [tripId, routeId, vehicleId, readings] of data.runs) {
    const shape = data.shapes[tripId];
    if (!shape || shape.length < 2) continue;
    let lengths = lengthsByTrip.get(String(tripId));
    if (!lengths) {
      lengths = cumulativeLengths(shape);
      lengthsByTrip.set(String(tripId), lengths);
    }
    const routeMeters = lengths[lengths.length - 1] * metersPerDegree;
    for (const segment of cleanReadings(readings, routeMeters)) {
      trips.push({ routeId, vehicleId, ...buildPath(shape, lengths, segment) });
    }
  }
  return trips;
}

export function positionAt(trip: Trip, seconds: number): LngLat | null {
  const { timestamps, path } = trip;
  if (seconds < timestamps[0] || seconds > timestamps[timestamps.length - 1]) return null;
  let low = 0;
  let high = timestamps.length - 1;
  while (high - low > 1) {
    const middle = (low + high) >> 1;
    if (timestamps[middle] <= seconds) low = middle;
    else high = middle;
  }
  const span = timestamps[high] - timestamps[low];
  const ratio = span > 0 ? (seconds - timestamps[low]) / span : 0;
  const [x0, y0] = path[low];
  const [x1, y1] = path[high];
  return [x0 + (x1 - x0) * ratio, y0 + (y1 - y0) * ratio];
}

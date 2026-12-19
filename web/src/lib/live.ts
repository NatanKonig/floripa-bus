import { cleanReadings, cumulativeLengths, metersPerDegree, pointAtDistance, type LngLat, type Reading } from "./trips";

export interface LiveVehicle {
  vehicleId: string;
  tripId: number;
  routeId: number;
  lng: number;
  lat: number;
  heading: number;
  positionAt: string;
  percentTravelled: number;
  stopSequence: number | null;
  scheduledStart: number;
  readings: Reading[]; // segundos Unix
}

export interface NetworkStop {
  sequence: number;
  name: string;
  lng: number;
  lat: number;
}

export interface NetworkDirection {
  routeId: number;
  headsign: string;
  shape: LngLat[];
  stops: NetworkStop[];
}

export interface Network {
  routes: Record<string, [shortName: string, longName: string]>;
  directions: Record<string, NetworkDirection>;
}

export interface DayHistory {
  day: string;
  buses: number[];
  seen: number[];
  scheduled: number[];
  headwayMinutes: (number | null)[];
  tripMinutes: (number | null)[];
  timetableSince?: string;
  complete: boolean;
}

export const playbackDelaySeconds = 90;

const cleanByReadings = new WeakMap<Reading[], Reading[]>();

function lastCleanSegment(readings: Reading[], shape: LngLat[]): Reading[] {
  let clean = cleanByReadings.get(readings);
  if (!clean) {
    const segments = cleanReadings(readings, routeMeters(shape));
    clean = segments.length ? segments[segments.length - 1] : [];
    cleanByReadings.set(readings, clean);
  }
  return clean;
}

export function fractionAtTime(readings: Reading[], shape: LngLat[], seconds: number): number | null {
  const clean = lastCleanSegment(readings, shape);
  if (!clean.length) return null;
  if (seconds <= clean[0][0]) return clean[0][1];
  for (let index = 1; index < clean.length; index++) {
    const [time, fraction] = clean[index];
    if (seconds <= time) {
      const [previousTime, previousFraction] = clean[index - 1];
      return previousFraction + ((fraction - previousFraction) * (seconds - previousTime)) / (time - previousTime);
    }
  }
  return clean[clean.length - 1][1];
}

function routeMeters(shape: LngLat[]): number {
  const lengths = lengthsOf(shape);
  return lengths[lengths.length - 1] * metersPerDegree;
}

const lengthsByShape = new WeakMap<LngLat[], number[]>();

function lengthsOf(shape: LngLat[]): number[] {
  let lengths = lengthsByShape.get(shape);
  if (!lengths) {
    lengths = cumulativeLengths(shape);
    lengthsByShape.set(shape, lengths);
  }
  return lengths;
}

export function pointAtFraction(shape: LngLat[], fraction: number): LngLat {
  const lengths = lengthsOf(shape);
  return pointAtDistance(shape, lengths, fraction * lengths[lengths.length - 1]);
}

export interface StopGroup {
  name: string;
  first: number;
  last: number;
  count: number;
}

// O catálogo repete o nome em paradas seguidas (sete "Avenida Deputado Diomício
// Freitas" na 461): na lista, viram uma linha só.
export function groupStops(stops: NetworkStop[]): StopGroup[] {
  const groups: StopGroup[] = [];
  for (const stop of stops) {
    const previous = groups[groups.length - 1];
    if (previous?.name === stop.name) {
      previous.last = stop.sequence;
      previous.count++;
    } else groups.push({ name: stop.name, first: stop.sequence, last: stop.sequence, count: 1 });
  }
  return groups;
}

export const cleanStopName = (name: string) => name.replace(/\s+/g, " ").trim();

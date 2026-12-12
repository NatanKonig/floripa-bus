import type { Trip } from "./trips";

export function busesByMinute(trips: Trip[]): number[] {
  const differences = Array(1441).fill(0);
  for (const { timestamps } of trips) {
    const first = Math.max(0, Math.floor(timestamps[0] / 60));
    const last = Math.min(1439, Math.floor(timestamps[timestamps.length - 1] / 60));
    if (first > last) continue;
    differences[first]++;
    differences[last + 1]--;
  }
  const counts: number[] = [];
  let running = 0;
  for (let minute = 0; minute < 1440; minute++) counts.push((running += differences[minute]));
  return counts;
}

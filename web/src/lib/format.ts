const integer = new Intl.NumberFormat("pt-BR");

export const formatInteger = (value: number) => integer.format(Math.round(value));

export function formatClock(seconds: number): string {
  const minutes = Math.floor(seconds / 60);
  return `${String(Math.floor(minutes / 60) % 24).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

export function heartbeatPath(counts: number[], width: number, height: number): string {
  const peak = Math.max(1, ...counts);
  const step = width / counts.length;
  const points = counts.map((count, minute) => `${(minute * step).toFixed(1)},${(height - (count / peak) * height).toFixed(1)}`);
  return `M0,${height} L${points.join(" L")} L${width},${height} Z`;
}

export function formatNumericDay(isoDay: string): string {
  const [year, month, day] = isoDay.split("-");
  return `${day}.${month}.${year}`;
}

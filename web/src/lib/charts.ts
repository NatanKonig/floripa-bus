import { formatInteger, formatNumericDay } from "./format";
import type { DayHistory } from "./live";

export function hourlyPath(values: (number | null)[], width: number, height: number, top: number): string {
  const step = width / 24;
  let path = "";
  let drawing = false;
  values.forEach((value, hour) => {
    if (value === null) {
      drawing = false;
      return;
    }
    const x = (hour + 0.5) * step;
    const y = height - (Math.min(value, top) / top) * height;
    path += `${drawing ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`;
    drawing = true;
  });
  return path;
}

export function hourlyMedian(days: (number | null)[][]): (number | null)[] {
  return Array.from({ length: 24 }, (_, hour) => {
    const values = days.map((day) => day[hour]).filter((value): value is number => typeof value === "number").sort((first, second) => first - second);
    if (!values.length) return null;
    const middle = Math.floor(values.length / 2);
    return values.length % 2 ? values[middle] : (values[middle - 1] + values[middle]) / 2;
  });
}

export function niceTop(value: number): number {
  const magnitude = 10 ** Math.floor(Math.log10(Math.max(1, value)));
  for (const step of [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]) if (step * magnitude >= value) return step * magnitude;
  return 10 * magnitude;
}

export function dayKind(isoDay: string): "útil" | "sábado" | "domingo" {
  const weekday = new Date(`${isoDay}T12:00:00Z`).getUTCDay();
  return weekday === 0 ? "domingo" : weekday === 6 ? "sábado" : "útil";
}

const chartWidth = 300;
const chartHeight = 80;
const formatValue = (value: number | null, unit = "") => (value === null ? "—" : `${formatInteger(value)}${unit}`);
const sum = (values: number[]) => values.reduce((total, value) => total + value, 0);

function chartFrame(
  title: string,
  note: string,
  top: number,
  unit: string,
  nowHour: number,
  body: string,
  hover: (hour: number) => string,
  legend: string,
) {
  const nowX = (nowHour / 24) * chartWidth;
  const ticks = [0, 6, 12, 18]
    .map((hour) => `<text x="${(hour / 24) * chartWidth}" y="${chartHeight + 14}">${hour}h</text>`)
    .join("");
  const targets = Array.from(
    { length: 24 },
    (_, hour) =>
      `<rect class="target" data-hour="${hour}" x="${(hour / 24) * chartWidth}" y="0" width="${chartWidth / 24}" height="${chartHeight}"><title>${hover(hour)}</title></rect>`,
  ).join("");
  const numbers = Array.from({ length: 24 }, (_, hour) => hover(hour))
    .filter((text) => /\d/.test(text.replace(/^\d+h/, "")))
    .map((text) => `<li>${text}</li>`)
    .join("");
  return `<figure class="chart"><figcaption><strong>${title}</strong><span>${note}</span></figcaption>
    <svg viewBox="-2 -12 ${chartWidth + 4} ${chartHeight + 30}" role="img" aria-label="${title}">
      <line class="axis" x1="0" x2="${chartWidth}" y1="${chartHeight}" y2="${chartHeight}"/>
      <line class="grid" x1="0" x2="${chartWidth}" y1="0" y2="0"/><text class="top" x="0" y="-3">${formatInteger(top)}${unit}</text>
      <rect class="future" x="${nowX}" y="0" width="${chartWidth - nowX}" height="${chartHeight}"/>
      ${body}
      <line class="now" x1="${nowX}" x2="${nowX}" y1="-4" y2="${chartHeight}"/><text class="now" x="${nowX + 3}" y="-3">agora</text>
      ${ticks}${targets}
    </svg><p class="legend">${legend}</p>
    <p class="readout" aria-live="polite">toque ou clique numa hora para ver os números</p>
    ${numbers ? `<details><summary>ver números</summary><ul>${numbers}</ul></details>` : ""}</figure>`;
}

const previousLabel = {
  útil: ["dia útil anterior", "dias úteis anteriores", "dia útil"],
  sábado: ["sábado anterior", "sábados anteriores", "sábado"],
  domingo: ["domingo anterior", "domingos anteriores", "domingo"],
};

export function lineChartsHtml(history: DayHistory[], nowHour: number): string {
  const today = history[history.length - 1];
  // Sábado com sábado, dia útil com dia útil: misturar mostraria diferença de tabela, não do dia.
  // Dia de coleta parcial puxaria a mediana para zero nas horas sem consulta.
  const kind = dayKind(today.day);
  const others = history.slice(0, -1).filter((day) => dayKind(day.day) === kind && day.complete);
  // A hora em curso ainda não terminou: contada, pareceria uma queda.
  const completeHours = <T,>(values: T[]) => values.map((value, hour) => (hour < nowHour ? value : null));
  const [onePrevious, manyPrevious, kindName] = previousLabel[kind];
  const legend =
    `<span class="key today"></span>hoje` +
    (others.length
      ? `<span class="key others"></span>${others.length === 1 ? `o ${onePrevious}` : `${others.length} ${manyPrevious}`}`
      : `<span class="none">ainda sem outro ${kindName} completo gravado para comparar</span>`);

  const comparison = (title: string, note: string, unit: string, pick: (day: DayHistory) => (number | null)[]) => {
    const todayValues = completeHours(pick(today));
    const otherDays = others.map(pick);
    const median = hourlyMedian(otherDays);
    const top = niceTop(Math.max(1, ...[...todayValues, ...otherDays.flat()].filter((value): value is number => typeof value === "number")));
    if (top <= 1 && !todayValues.some((value) => typeof value === "number" && value > 0) && !otherDays.flat().some((value) => typeof value === "number")) {
      return `<figure class="chart"><figcaption><strong>${title}</strong><span>${note}</span></figcaption><p class="empty">sem medida até agora</p></figure>`;
    }
    const body =
      otherDays.map((values) => `<path class="others" d="${hourlyPath(values, chartWidth, chartHeight, top)}"/>`).join("") +
      `<path class="today" d="${hourlyPath(todayValues, chartWidth, chartHeight, top)}"/>`;
    const hover = (hour: number) =>
      `${hour}h · hoje ${formatValue(todayValues[hour], unit)}${others.length ? ` · mediana dos anteriores ${formatValue(median[hour], unit)}` : ""}`;
    return chartFrame(title, note, top, unit, nowHour, body, hover, legend);
  };

  const scheduled = today.scheduled;
  const seen = completeHours(today.seen);
  const scheduledSoFar = sum(scheduled.slice(0, nowHour));
  const seenSoFar = sum(today.seen.slice(0, nowHour));
  const barTop = niceTop(Math.max(1, ...scheduled, ...today.seen));
  const barWidth = chartWidth / 24;
  const bars = scheduled
    .map((count, hour) => {
      const x = hour * barWidth + 1;
      const scheduledHeight = (count / barTop) * chartHeight;
      const seenCount = seen[hour];
      const seenHeight = seenCount === null ? 0 : (seenCount / barTop) * chartHeight;
      return (
        `<rect class="scheduled" x="${x}" y="${chartHeight - scheduledHeight}" width="${barWidth - 2}" height="${scheduledHeight}"/>` +
        (seenCount ? `<rect class="seen" x="${x + 2}" y="${chartHeight - seenHeight}" width="${barWidth - 6}" height="${seenHeight}" rx="1"/>` : "")
      );
    })
    .join("");

  const timetable = today.timetableSince ? `Programadas pela tabela em vigor desde ${formatNumericDay(today.timetableSince)}.` : "";
  const noneSeen =
    scheduledSoFar > 0 && seenSoFar === 0
      ? " Nenhuma viagem desta linha teve GPS registrado hoje: a tabela pode ter sido substituída por outra linha."
      : "";
  return (
    comparison("Ônibus diferentes por hora", "quantos ônibus diferentes rodaram em cada hora, não quantos estão na rua agora", "", (day) => day.buses) +
    chartFrame(
      "Viagens de hoje",
      scheduledSoFar
        ? `até as ${nowHour}h, ${formatInteger(seenSoFar)} de ${formatInteger(scheduledSoFar)} viagens programadas tiveram GPS registrado`
        : `nenhuma viagem programada até as ${nowHour}h`,
      barTop,
      "",
      nowHour,
      bars,
      (hour) => `${hour}h · programadas ${scheduled[hour]} · com GPS registrado ${formatValue(seen[hour])}`,
      `<span class="key scheduled"></span>programadas <span class="key seen"></span>com GPS registrado`,
    ) +
    `<p class="chart-note">Viagem sem GPS registrado não quer dizer que não rodou: o aparelho pode estar desligado. ${timetable}${noneSeen}</p>` +
    comparison("Intervalo entre ônibus", "minutos entre passagens pelo meio do trajeto (mediana)", " min", (day) => day.headwayMinutes) +
    comparison("Tempo de viagem", "minutos de ponta a ponta, pela hora de saída (mediana)", " min", (day) => day.tripMinutes)
  );
}

import { MapboxOverlay } from "@deck.gl/mapbox";
import { PathLayer, ScatterplotLayer } from "@deck.gl/layers";
import { TripsLayer } from "@deck.gl/geo-layers";
import { formatClock, formatInteger, formatNumericDay, heartbeatPath } from "../lib/format";
import { blue, createBaseMap, setDaylight, sky } from "../lib/map";
import { busesByMinute } from "../lib/summary";
import { buildTrips, positionAt, type DayData, type LngLat, type Manifest, type Trip } from "../lib/trips";

interface Head {
  position: LngLat;
  label: string;
}

const trailSeconds = 180;

const map = createBaseMap("map");
// Por cima do mapa: intercalado, o relevo 3D esconderia os rastros nos morros.
const overlay = new MapboxOverlay({ interleaved: false, getTooltip: ({ object }) => object?.label ?? null });
map.addControl(overlay);

const loading = document.getElementById("loading")!;
const play = document.getElementById("play") as HTMLButtonElement;
const clock = document.getElementById("clock")!;
const count = document.getElementById("count")!;
const daySelect = document.getElementById("day") as HTMLSelectElement;
const pace = document.getElementById("pace") as HTMLSelectElement;
const route = document.getElementById("route") as HTMLInputElement;
const time = document.getElementById("time") as HTMLInputElement;
const pulse = document.getElementById("pulse")!;

const parameters = new URLSearchParams(location.search);
let data: DayData | null = null;
let trips: Trip[] = [];
let visibleTrips: Trip[] = [];
let shapes: LngLat[][] = [];
const requestedClock = parseClock(parameters.get("hora"));
let seconds = requestedClock ?? 6 * 3600;
let playing = requestedClock === null;
let lastFrame = performance.now();
let lastDaylight = -1;

function parseClock(value: string | null): number | null {
  const match = value?.match(/^(\d{1,2}):(\d{2})$/);
  if (!match) return null;
  const [hours, minutes] = [Number(match[1]), Number(match[2])];
  return hours < 24 && minutes < 60 ? hours * 3600 + minutes * 60 : null;
}

function saveToAddress() {
  const address = new URL(location.href);
  address.searchParams.set("dia", daySelect.value);
  address.searchParams.set("hora", formatClock(seconds));
  if (route.value.trim()) address.searchParams.set("linha", route.value.trim());
  else address.searchParams.delete("linha");
  history.replaceState(null, "", address);
}

const shortName = (routeId: number) => data?.routes[routeId]?.[0] ?? "?";

function applyRouteFilter() {
  const wanted = route.value.trim().toUpperCase();
  visibleTrips = wanted ? trips.filter((trip) => shortName(trip.routeId).toUpperCase() === wanted) : trips;
  routeMissing = Boolean(wanted) && !Object.values(data?.routes ?? {}).some(([name]) => name.toUpperCase() === wanted);
}
let routeMissing = false;

function draw() {
  const heads: Head[] = [];
  for (const trip of visibleTrips) {
    const position = positionAt(trip, seconds);
    if (position) heads.push({ position, label: `${shortName(trip.routeId)} · veículo ${trip.vehicleId}` });
  }
  overlay.setProps({
    layers: [
      new PathLayer<LngLat[]>({ id: "shapes", data: shapes, getPath: (shape) => shape, getColor: [20, 70, 160, 28], widthMinPixels: 1 }),
      new TripsLayer<Trip>({
        id: "trips",
        data: visibleTrips,
        getPath: (trip) => trip.path,
        getTimestamps: (trip) => trip.timestamps,
        getColor: sky,
        currentTime: seconds,
        trailLength: trailSeconds,
        fadeTrail: true,
        widthMinPixels: 3,
        capRounded: true,
        jointRounded: true,
      }),
      new ScatterplotLayer<Head>({
        id: "heads",
        data: heads,
        getPosition: (head) => head.position,
        getFillColor: blue,
        getLineColor: [255, 255, 255],
        stroked: true,
        lineWidthMinPixels: 1,
        radiusMinPixels: 3.5,
        radiusMaxPixels: 7,
        getRadius: 25,
        pickable: true,
      }),
    ],
  });
  clock.textContent = formatClock(seconds);
  const tenMinutes = Math.floor(seconds / 600);
  if (tenMinutes !== lastDaylight) {
    lastDaylight = tenMinutes;
    setDaylight(map, (tenMinutes * 600) / 3600);
  }
  count.textContent = routeMissing ? `a linha ${route.value.trim()} não rodou neste dia` : `${formatInteger(heads.length)} ônibus em circulação`;
  time.value = String(Math.floor(seconds));
}

// O passo é limitado para não pular horas quando a aba volta do segundo plano.
function frame(now: number) {
  const elapsed = Math.min(0.1, (now - lastFrame) / 1000);
  lastFrame = now;
  if (playing && data) {
    seconds = (seconds + elapsed * Number(pace.value) * 60) % 86_400;
    draw();
  }
  requestAnimationFrame(frame);
}

function setPlaying(value: boolean) {
  playing = value;
  play.textContent = playing ? "❚❚" : "▶";
  play.setAttribute("aria-label", playing ? "pausar" : "tocar");
  if (!playing) saveToAddress();
}

async function loadDay(day: string) {
  loading.hidden = false;
  loading.classList.remove("error");
  loading.textContent = "carregando o dia…";
  data = null;
  visibleTrips = [];
  shapes = [];
  overlay.setProps({ layers: [] });
  const response = await fetch(`/data/days/${day}.json`);
  if (!response.ok) throw new Error(`dia ${day}: ${response.status}`);
  const loaded: DayData = await response.json();
  if (day !== daySelect.value) return;
  data = loaded;
  trips = buildTrips(data);
  shapes = Object.values(data.shapes);
  routeOptions.replaceChildren(
    ...Object.values(data.routes)
      .sort(([first], [second]) => first.localeCompare(second, "pt-BR", { numeric: true }))
      .map(([name, longName]) => {
        const option = document.createElement("option");
        option.value = name;
        option.label = longName;
        return option;
      }),
  );
  pulse.setAttribute("d", heartbeatPath(busesByMinute(trips), 1440, 28));
  applyRouteFilter();
  draw();
  loading.hidden = true;
  saveToAddress();
}

function showError() {
  loading.hidden = false;
  loading.classList.add("error");
  const retry = document.createElement("button");
  retry.type = "button";
  retry.textContent = "tentar de novo";
  retry.onclick = () => loadDay(daySelect.value).catch(showError);
  loading.replaceChildren("Não foi possível carregar este dia. ", retry);
}

const routeOptions = document.getElementById("routes")!;
const notice = document.getElementById("notice")!;

async function loadManifest(): Promise<boolean> {
  const response = await fetch("/data/manifest.json").catch(() => null);
  const manifest: Manifest | null = response?.ok ? await response.json() : null;
  if (!manifest?.days?.length) {
    document.getElementById("panel")!.hidden = true;
    const live = document.createElement("a");
    live.href = "/";
    live.textContent = "← ver o mapa ao vivo";
    loading.replaceChildren("O acervo ainda não foi publicado. ", live);
    loading.classList.add("error");
    loading.hidden = false;
    return false;
  }
  daySelect.replaceChildren(
    ...[...manifest.days].reverse().map(([day, positions]) => {
      const option = document.createElement("option");
      option.value = day;
      option.textContent = `${formatNumericDay(day)} · ${formatInteger(positions)} posições`;
      return option;
    }),
  );
  const requestedDay = parameters.get("dia");
  const dayExists = [...daySelect.options].some((option) => option.value === requestedDay);
  if (dayExists) daySelect.value = requestedDay!;
  if ((requestedDay && !dayExists) || (parameters.has("hora") && requestedClock === null)) {
    notice.textContent = requestedDay && !dayExists ? `O dia ${requestedDay} não está no acervo: mostrando o mais recente.` : "Horário inválido no endereço: mostrando 06:00.";
    notice.hidden = false;
    setTimeout(() => (notice.hidden = true), 6000);
  }
  return true;
}

route.value = parameters.get("linha") ?? "";
play.textContent = playing ? "❚❚" : "▶";
play.setAttribute("aria-label", playing ? "pausar" : "tocar");

play.onclick = () => setPlaying(!playing);
daySelect.onchange = () => loadDay(daySelect.value).catch(showError);
time.oninput = () => {
  seconds = Number(time.value);
  draw();
};
time.onchange = saveToAddress;
route.oninput = () => {
  applyRouteFilter();
  draw();
  saveToAddress();
};

const manifestLoaded = loadManifest();
map.once("load", async () => {
  if (!(await manifestLoaded)) return;
  await loadDay(daySelect.value).catch(showError);
  requestAnimationFrame(frame);
});

import { MapboxOverlay } from "@deck.gl/mapbox";
import { IconLayer, PathLayer, ScatterplotLayer } from "@deck.gl/layers";
import type { PickingInfo } from "@deck.gl/core";
import { lineChartsHtml } from "../lib/charts";
import { formatClock, formatInteger, formatNumericDay } from "../lib/format";
import {
  cleanStopName,
  fractionAtTime,
  groupStops,
  playbackDelaySeconds,
  pointAtFraction,
  type DayHistory,
  type LiveVehicle,
  type Network,
  type NetworkDirection,
  type NetworkStop,
} from "../lib/live";
import { blue, createBaseMap, setDaylight, sky } from "../lib/map";
import type { LngLat, Manifest } from "../lib/trips";

interface Bus {
  vehicle: LiveVehicle;
  position: [number, number, number];
  heading: number;
  dimmed: boolean;
}

type IconStyle = "bus" | "number";

const pollIntervalMilliseconds = 10_000;
const timeZone = "America/Sao_Paulo";

const svgUrl = (svg: string) => "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);

const silhouette = svgUrl(
  `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 48 48"><circle cx="24" cy="24" r="17" fill="#fff" stroke="#1446a0" stroke-width="2.5"/><rect x="11" y="16" width="26" height="15" rx="3" fill="#fff" stroke="#1446a0" stroke-width="1.6"/><rect x="11" y="25" width="26" height="6" rx="1" fill="#1446a0"/><path d="M11 25 L37 22 L37 25 Z" fill="#38a8e0"/><rect x="13.5" y="18" width="4.5" height="4" fill="#1446a0" opacity=".75"/><rect x="19.5" y="18" width="4.5" height="4" fill="#1446a0" opacity=".75"/><rect x="25.5" y="18" width="4.5" height="4" fill="#1446a0" opacity=".75"/><rect x="31.5" y="18" width="4" height="6" fill="#1446a0" opacity=".75"/><circle cx="16" cy="31.5" r="2.6" fill="#0d1b2e"/><circle cx="32" cy="31.5" r="2.6" fill="#0d1b2e"/></svg>`,
);
const arrow = svgUrl(
  `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 48 48"><path d="M24 0.5 L29.5 7.5 L18.5 7.5 Z" fill="#1446a0" stroke="#fff" stroke-width="1.2" stroke-linejoin="round"/></svg>`,
);

const escapeXml = (text: string) => text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const badges = new Map<string, { id: string; url: string; width: number; height: number }>();

function numberBadge(shortName: string) {
  const cached = badges.get(shortName);
  if (cached) return cached;
  const width = 16 + shortName.length * 10;
  const height = 26;
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width * 2}" height="${height * 2}" viewBox="0 0 ${width} ${height}"><rect x="1.2" y="1.2" width="${width - 2.4}" height="${height - 2.4}" rx="5" fill="#1446a0" stroke="#fff" stroke-width="2.4"/><rect x="2.4" y="${height - 7}" width="${width - 4.8}" height="4.6" fill="#38a8e0"/><text x="${width / 2}" y="16.5" text-anchor="middle" font-family="IBM Plex Mono, ui-monospace, monospace" font-weight="700" font-size="14" fill="#fff">${escapeXml(shortName)}</text></svg>`;
  const badge = { id: `number-${shortName}`, url: svgUrl(svg), width: width * 2, height: height * 2 };
  badges.set(shortName, badge);
  return badge;
}

const map = createBaseMap("map");
const overlay = new MapboxOverlay({
  interleaved: false,
  // Ícone de ~22 px no celular: o toque um pouco fora também seleciona.
  pickingRadius: 12,
  onClick: (info: PickingInfo<Bus>) => {
    if (dragged) return;
    if (info.object) selectBus(info.object.vehicle.vehicleId);
    else if (!info.layer) closePanels();
  },
  getCursor: ({ isHovering }) => (isHovering ? "pointer" : "grab"),
  getTooltip: ({ object }: PickingInfo<Bus>) => {
    if (!object) return null;
    const direction = directionOf(object.vehicle);
    return `${shortName(object.vehicle.routeId)}${direction ? ` → ${direction.headsign}` : ""}`;
  },
});
map.addControl(overlay);

const element = (id: string) => document.getElementById(id)!;
const status = element("status");
const statusText = element("status-text");
const card = element("card");
const linePanel = element("line-panel");
const follow = element("follow") as HTMLButtonElement;
const search = element("route") as HTMLInputElement;

const parameters = new URLSearchParams(location.search);
let network: Network | null = null;
let vehicles: LiveVehicle[] = [];
let selectedId: string | null = parameters.get("onibus");
let lineId: number | null = null;
let following = false;
let renderedStopsKey = "";
let failed = false;
let dragged = false;
let showAllBuses = false;
let iconStyle: IconStyle = localStorage.getItem("icon-style") === "number" ? "number" : "bus";

const shortName = (routeId: number) => network?.routes[routeId]?.[0] ?? "?";
const directionOf = (vehicle: LiveVehicle) => network?.directions[vehicle.tripId];
const selected = () => vehicles.find((vehicle) => vehicle.vehicleId === selectedId) ?? null;
const ageSeconds = (vehicle: LiveVehicle) => Math.max(0, Math.round((Date.now() - Date.parse(vehicle.positionAt)) / 1000));
const localHour = () => {
  const [hours, minutes] = new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
    .format(new Date())
    .split(":")
    .map(Number);
  return hours + minutes / 60;
};

function saveToAddress() {
  const address = new URL(location.href);
  address.searchParams.delete("onibus");
  address.searchParams.delete("linha");
  if (selectedId) address.searchParams.set("onibus", selectedId);
  else if (lineId !== null) address.searchParams.set("linha", shortName(lineId));
  history.replaceState(null, "", address);
}

// Sem a altura do relevo, o ônibus afunda nos morros.
function lifted([lng, lat]: LngLat): [number, number, number] {
  return [lng, lat, map.queryTerrainElevation([lng, lat]) ?? 0];
}

function headingAlong(shape: LngLat[], fraction: number, fallback: number): number {
  const [lng0, lat0] = pointAtFraction(shape, Math.max(0, fraction - 0.002));
  const [lng1, lat1] = pointAtFraction(shape, Math.min(1, fraction + 0.002));
  if (lng0 === lng1 && lat0 === lat1) return fallback;
  return (Math.atan2((lng1 - lng0) * Math.cos((lat0 * Math.PI) / 180), lat1 - lat0) * 180) / Math.PI;
}

function placeBus(vehicle: LiveVehicle, seconds: number): { position: [number, number, number]; heading: number } {
  const shape = directionOf(vehicle)?.shape;
  if (shape && shape.length > 1) {
    const fraction = fractionAtTime(vehicle.readings, shape, seconds);
    if (fraction !== null) {
      return { position: lifted(pointAtFraction(shape, fraction)), heading: headingAlong(shape, fraction, vehicle.heading) };
    }
  }
  return { position: lifted([vehicle.lng, vehicle.lat]), heading: vehicle.heading };
}

async function loadNetwork(): Promise<boolean> {
  try {
    const response = await fetch("/api/network");
    if (!response.ok) throw new Error(String(response.status));
    network = await response.json();
  } catch {
    return false;
  }
  for (const direction of Object.values(network!.directions)) {
    for (const stop of direction.stops) stop.name = cleanStopName(stop.name);
  }
  element("lines").replaceChildren(
    ...Object.values(network!.routes)
      .sort(([first], [second]) => first.localeCompare(second, "pt-BR", { numeric: true }))
      .map(([name, longName]) => {
        const option = document.createElement("option");
        option.value = name;
        option.label = longName;
        return option;
      }),
  );
  return true;
}

function showNotice(text: string) {
  const notice = element("notice");
  notice.textContent = text;
  notice.hidden = false;
  clearTimeout(noticeTimer);
  noticeTimer = window.setTimeout(() => (notice.hidden = true), 6000);
}
let noticeTimer = 0;

async function poll() {
  const wasFailed = failed;
  if (!network && !(await loadNetwork())) {
    failed = true;
    updateStatus();
    return;
  }
  try {
    const response = await fetch("/api/live", { cache: "no-store" });
    if (!response.ok) throw new Error(String(response.status));
    vehicles = await response.json();
    failed = false;
  } catch {
    failed = true;
  }
  // O status não é região viva (falaria a cada 10 s); a falha é avisada uma vez.
  if (failed && !wasFailed) showNotice("Ao vivo indisponível no momento. Tentando de novo a cada 10 s.");
  if (selectedId && !selected()) {
    showNotice(`O ônibus ${selectedId} não está circulando agora.`);
    selectBus(null);
  }
  updateStatus();
  updateCard();
  updateLineNow();
}

function updateStatus() {
  status.classList.toggle("live", !failed && vehicles.length > 0);
  if (failed) {
    statusText.textContent = "ao vivo indisponível no momento";
    return;
  }
  statusText.textContent = vehicles.length
    ? `${formatInteger(vehicles.length)} ônibus circulando agora`
    : "nenhum ônibus circulando agora";
}

function renderStops(stops: NetworkStop[], next: number | null) {
  const list = element("card-stops");
  list.replaceChildren(
    ...groupStops(stops).map((group) => {
      const item = document.createElement("li");
      item.textContent = group.count > 1 ? `${group.name} · ${group.count} paradas` : group.name;
      if (next !== null && group.last < next) item.className = "passed";
      if (next !== null && group.first <= next && next <= group.last) item.className = "next";
      return item;
    }),
  );
  // Rola só a lista: scrollIntoView rolava o cartão inteiro e escondia o cabeçalho no celular.
  const nextItem = list.querySelector<HTMLElement>(".next");
  list.scrollTop = nextItem ? nextItem.offsetTop - list.clientHeight / 2 : 0;
}

function stopPosition(stops: NetworkStop[], sequence: number | null): string {
  const index = stops.findIndex((stop) => stop.sequence === sequence);
  return index === -1 ? "" : `parada ${index + 1} de ${stops.length}`;
}

function updateCard() {
  const vehicle = selected();
  card.hidden = !vehicle;
  if (!vehicle) return;
  const direction = directionOf(vehicle);
  const stops = direction?.stops ?? [];
  const nextStop = stops.find((stop) => stop.sequence === vehicle.stopSequence);
  element("card-line").textContent = shortName(vehicle.routeId);
  element("card-name").textContent = network?.routes[vehicle.routeId]?.[1] ?? "";
  element("card-headsign").textContent = direction ? `sentido ${direction.headsign}` : "";
  element("card-next").textContent = nextStop?.name ?? "—";
  element("card-next-position").textContent = stopPosition(stops, vehicle.stopSequence);
  element("card-vehicle").textContent = vehicle.vehicleId;
  element("card-start").textContent = formatClock(vehicle.scheduledStart);
  element("card-progress").textContent = `${vehicle.percentTravelled}%`;
  element("card-age").textContent = `há ${ageSeconds(vehicle)} s`;
  const stopsKey = `${vehicle.tripId}:${vehicle.stopSequence}`;
  if (stopsKey !== renderedStopsKey) {
    renderedStopsKey = stopsKey;
    renderStops(stops, vehicle.stopSequence);
  }
}

function panelPadding(open: boolean) {
  const mobile = window.innerWidth <= 700;
  const panel = card.hidden ? linePanel : card;
  return {
    top: mobile ? 100 : 80,
    left: 0,
    bottom: open && mobile ? panel.offsetHeight : 0,
    right: open && !mobile ? panel.offsetWidth + 12 : 0,
  };
}

function setExpanded(panel: HTMLElement, value: boolean) {
  panel.classList.toggle("expanded", value);
  const handle = panel.querySelector(".handle")!;
  handle.setAttribute("aria-expanded", String(value));
  handle.setAttribute("aria-label", value ? "recolher o painel" : "expandir o painel");
}

function selectBus(vehicleId: string | null) {
  selectedId = vehicleId;
  renderedStopsKey = "";
  setFollowing(false);
  setExpanded(card, false);
  const vehicle = selected();
  if (!vehicle) selectedId = null;
  linePanel.hidden = vehicle !== null || lineId === null;
  updateCard();
  saveToAddress();
  map.easeTo({
    padding: panelPadding(Boolean(vehicle)),
    duration: 900,
    ...(vehicle && { center: placeBus(vehicle, Date.now() / 1000 - playbackDelaySeconds).position.slice(0, 2) as LngLat, zoom: Math.max(map.getZoom(), 13.5) }),
  });
}

function closePanels() {
  lineId = null;
  linePanel.hidden = true;
  search.value = "";
  selectBus(null);
}

function setFollowing(value: boolean) {
  following = value;
  follow.setAttribute("aria-pressed", String(value));
  follow.textContent = value ? "seguindo" : "seguir ônibus";
}

function lineDirections(routeId: number): NetworkDirection[] {
  return Object.values(network?.directions ?? {}).filter((direction) => direction.routeId === routeId);
}

const compactBusCount = 4;

function updateLineNow() {
  if (lineId === null) return;
  const onLine = vehicles.filter((vehicle) => vehicle.routeId === lineId);
  element("line-now").textContent = onLine.length ? `${onLine.length} ônibus circulando agora` : "nenhum ônibus circulando agora";
  const shown = showAllBuses ? onLine : onLine.slice(0, compactBusCount);
  const more = element("line-more") as HTMLButtonElement;
  more.hidden = onLine.length <= compactBusCount;
  more.textContent = showAllBuses ? "mostrar menos" : `ver todos os ${onLine.length}`;
  element("line-buses").replaceChildren(
    ...shown.map((vehicle) => {
      const button = document.createElement("button");
      button.type = "button";
      const direction = directionOf(vehicle);
      const stops = direction?.stops ?? [];
      const next = stops.find((stop) => stop.sequence === vehicle.stopSequence)?.name;
      const headsign = document.createElement("span");
      headsign.textContent = direction ? `→ ${direction.headsign}` : "sentido desconhecido";
      const detail = document.createElement("small");
      detail.textContent = next ? `próxima: ${next} (${stopPosition(stops, vehicle.stopSequence)})` : "";
      const vehicleLine = document.createElement("small");
      vehicleLine.textContent = `veículo ${vehicle.vehicleId}`;
      button.append(headsign, ...(next ? [detail] : []), vehicleLine);
      button.onclick = () => selectBus(vehicle.vehicleId);
      const item = document.createElement("li");
      item.append(button);
      return item;
    }),
  );
}

async function openLine(routeId: number) {
  if (!network?.routes[routeId]) return;
  lineId = routeId;
  selectedId = null;
  showAllBuses = false;
  search.setCustomValidity("");
  card.hidden = true;
  linePanel.hidden = false;
  setExpanded(linePanel, false);
  search.value = shortName(routeId);
  element("line-badge").textContent = shortName(routeId);
  element("line-name").textContent = network.routes[routeId][1];
  const headsigns = [...new Set(lineDirections(routeId).map((direction) => direction.headsign))];
  element("line-directions").textContent =
    headsigns.length === 1 ? (headsigns[0] === network.routes[routeId][1] ? "sentido único" : `sentido único: ${headsigns[0]}`) : headsigns.join(" ⇄ ");
  element("line-charts").innerHTML = `<p class="loading">carregando o histórico…</p>`;
  updateLineNow();
  saveToAddress();

  const points = lineDirections(routeId).flatMap((direction) => direction.shape);
  if (points.length) {
    const { bottom, right } = panelPadding(true);
    map.setPadding({ top: 0, bottom: 0, left: 0, right: 0 });
    const lngs = points.map(([lng]) => lng);
    const lats = points.map(([, lat]) => lat);
    map.fitBounds(
      [
        [Math.min(...lngs), Math.min(...lats)],
        [Math.max(...lngs), Math.max(...lats)],
      ],
      { padding: { top: 100, left: 40, right, bottom: bottom + 30 }, pitch: 45, duration: 1200 },
    );
  }

  try {
    const response = await fetch(`/api/routes/${routeId}/history`);
    if (!response.ok) throw new Error(String(response.status));
    const history: DayHistory[] = await response.json();
    if (lineId === routeId) element("line-charts").innerHTML = lineChartsHtml(history, Math.floor(localHour()));
  } catch {
    if (lineId === routeId) element("line-charts").innerHTML = `<p class="loading">histórico indisponível agora</p>`;
  }
}

let shapesKey = "";
let shapes: LngLat[][] = [];

function highlightedShapes(current: LiveVehicle | null): LngLat[][] {
  const key = current ? `trip:${current.tripId}` : `line:${lineId}`;
  if (key !== shapesKey) {
    shapesKey = key;
    shapes = current
      ? [directionOf(current)?.shape].filter((shape): shape is LngLat[] => Boolean(shape))
      : lineId !== null
        ? lineDirections(lineId).map((direction) => direction.shape)
        : [];
  }
  return shapes;
}

function draw() {
  const seconds = Date.now() / 1000 - playbackDelaySeconds;
  const current = selected();
  const buses: Bus[] = vehicles.map((vehicle) => ({
    vehicle,
    ...placeBus(vehicle, seconds),
    dimmed: (current !== null && vehicle !== current) || (lineId !== null && vehicle.routeId !== lineId),
  }));
  buses.sort((first, second) => Number(!first.dimmed) - Number(!second.dimmed) || Number(first.vehicle === current) - Number(second.vehicle === current));

  const highlighted = highlightedShapes(current);
  const stops = current ? (directionOf(current)?.stops ?? []) : [];
  const bearing = map.getBearing();
  const size = (bus: Bus) => (bus.vehicle === current ? 44 : 30);
  const badged = iconStyle === "number" ? spreadBadges(buses) : buses;
  const withBadge = new Set(badged);
  const dots = iconStyle === "number" ? buses.filter((bus) => !withBadge.has(bus)) : [];

  overlay.setProps({
    layers: [
      new PathLayer<LngLat[]>({
        id: "route-casing",
        data: highlighted,
        getPath: (shape) => shape,
        getColor: [255, 255, 255],
        widthMinPixels: 9,
        capRounded: true,
        jointRounded: true,
      }),
      new PathLayer<LngLat[]>({
        id: "route",
        data: highlighted,
        getPath: (shape) => shape,
        getColor: sky,
        widthMinPixels: 5,
        capRounded: true,
        jointRounded: true,
      }),
      new ScatterplotLayer<NetworkStop>({
        id: "stops",
        data: stops,
        getPosition: (stop) => [stop.lng, stop.lat],
        getFillColor: (stop) => (stop.sequence === current?.stopSequence ? sky : [255, 255, 255]),
        getLineColor: blue,
        getRadius: (stop) => (stop.sequence === current?.stopSequence ? 7 : 4),
        radiusUnits: "pixels",
        stroked: true,
        lineWidthMinPixels: 2,
        updateTriggers: { getFillColor: current?.stopSequence, getRadius: current?.stopSequence },
      }),
      new ScatterplotLayer<Bus>({
        id: "buses-dot",
        data: dots,
        getPosition: (bus) => bus.position,
        getFillColor: (bus) => [...blue, bus.dimmed ? 60 : 255],
        getLineColor: (bus) => [255, 255, 255, bus.dimmed ? 60 : 255],
        getRadius: 5,
        radiusUnits: "pixels",
        stroked: true,
        lineWidthMinPixels: 1.5,
        pickable: true,
        // Sem teste de profundidade: os selos, desenhados depois, ficam por cima dos pontos.
        parameters: { depthCompare: "always", depthWriteEnabled: false },
      }),
      new IconLayer<Bus>({
        id: "bus-arrows",
        data: badged,
        iconAtlas: arrow,
        iconMapping: { arrow: { x: 0, y: 0, width: 96, height: 96, mask: false } },
        getIcon: () => "arrow",
        getPosition: (bus) => bus.position,
        getAngle: (bus) => bearing - bus.heading,
        getSize: (bus) => size(bus) * (iconStyle === "number" ? 1.55 : 1.12),
        getColor: (bus) => [255, 255, 255, bus.dimmed ? 60 : 255],
        sizeUnits: "pixels",
      }),
      iconStyle === "number"
        ? new IconLayer<Bus>({
            id: "buses-number",
            data: badged,
            getIcon: (bus) => numberBadge(shortName(bus.vehicle.routeId)),
            getPosition: (bus) => bus.position,
            getSize: (bus) => size(bus) * 0.8,
            getColor: (bus) => [255, 255, 255, bus.dimmed ? 60 : 255],
            sizeUnits: "pixels",
            pickable: true,
          })
        : new IconLayer<Bus>({
            id: "buses-silhouette",
            data: buses,
            iconAtlas: silhouette,
            iconMapping: { bus: { x: 0, y: 0, width: 96, height: 96, mask: false } },
            getIcon: () => "bus",
            getPosition: (bus) => bus.position,
            getSize: size,
            getColor: (bus) => [255, 255, 255, bus.dimmed ? 60 : 255],
            sizeUnits: "pixels",
            pickable: true,
          }),
    ],
  });

  if (following && current) {
    const bus = buses.find((candidate) => candidate.vehicle === current);
    if (bus) map.jumpTo({ center: [bus.position[0], bus.position[1]] });
  }
  requestAnimationFrame(draw);
}

// Modo número: selos que se cobririam na tela viram um ponto. Os ônibus vêm
// ordenados do menos ao mais importante, então o selecionado e os da linha
// aberta ganham o selo primeiro.
function spreadBadges(buses: Bus[]): Bus[] {
  const height = 26;
  // Largura do selo na tela, como em numberBadge, na escala de getSize.
  const width = (bus: Bus) => ((16 + shortName(bus.vehicle.routeId).length * 10) * 24) / 26 + 4;
  const cellWidth = 80;
  const cells = new Map<string, { x: number; y: number; width: number }[]>();
  const shown: Bus[] = [];
  for (let index = buses.length - 1; index >= 0; index--) {
    const bus = buses[index];
    const { x, y } = map.project([bus.position[0], bus.position[1]]);
    const badge = { x, y, width: width(bus) };
    const column = Math.floor(x / cellWidth);
    const row = Math.floor(y / height);
    let overlaps = false;
    for (let dx = -1; dx <= 1 && !overlaps; dx++) {
      for (let dy = -1; dy <= 1 && !overlaps; dy++) {
        overlaps = (cells.get(`${column + dx}:${row + dy}`) ?? []).some(
          (other) => Math.abs(other.x - x) < (other.width + badge.width) / 2 && Math.abs(other.y - y) < height,
        );
      }
    }
    if (overlaps) continue;
    const key = `${column}:${row}`;
    cells.set(key, [...(cells.get(key) ?? []), badge]);
    shown.push(bus);
  }
  return shown.reverse();
}

function setIconStyle(style: IconStyle) {
  iconStyle = style;
  localStorage.setItem("icon-style", style);
  for (const button of document.querySelectorAll<HTMLButtonElement>("[data-icon]")) {
    button.setAttribute("aria-pressed", String(button.dataset.icon === style));
  }
}

function openLineFromSearch() {
  const wanted = search.value.trim().split(" ")[0].toUpperCase();
  const routeId = Object.entries(network?.routes ?? {}).find(([, [name]]) => name.toUpperCase() === wanted)?.[0];
  if (routeId) {
    openLine(Number(routeId));
    return;
  }
  search.setCustomValidity(wanted ? `Linha ${wanted} não encontrada. Digite o número, como 221 ou D-260.` : "");
  search.reportValidity();
}

element("card-close").onclick = () => selectBus(null);
element("line-close").onclick = closePanels;
element("card-line-open").onclick = () => {
  const vehicle = selected();
  if (vehicle) openLine(vehicle.routeId);
};
follow.onclick = () => {
  setFollowing(!following);
  if (following) map.easeTo({ zoom: Math.max(map.getZoom(), 15.5), duration: 600 });
};
for (const panel of [card, linePanel]) {
  const handle = panel.querySelector<HTMLButtonElement>(".handle")!;
  let startY = 0;
  let swiped = false;
  handle.onclick = () => {
    if (!swiped) setExpanded(panel, !panel.classList.contains("expanded"));
    swiped = false;
  };
  const head = panel.querySelector<HTMLElement>(".card-head")!;
  for (const area of [handle, head]) {
    area.addEventListener("pointerdown", (event) => (startY = event.clientY));
    area.addEventListener("pointerup", (event) => {
      const moved = event.clientY - startY;
      swiped = Math.abs(moved) > 30;
      if (swiped) setExpanded(panel, moved < 0);
    });
  }
}
search.addEventListener("change", openLineFromSearch);
search.addEventListener("input", () => search.setCustomValidity(""));
element("line-more").onclick = () => {
  showAllBuses = !showAllBuses;
  updateLineNow();
};
element("line-charts").addEventListener("click", (event) => {
  const target = (event.target as Element).closest("rect[data-hour]");
  const figure = target?.closest("figure");
  if (!target || !figure) return;
  figure.querySelector(".picked")?.classList.remove("picked");
  target.classList.add("picked");
  figure.querySelector(".readout")!.textContent = target.querySelector("title")!.textContent;
});
element("status-info").onclick = () => (element("metodo") as HTMLDialogElement).showModal();
for (const button of document.querySelectorAll<HTMLButtonElement>("[data-icon]")) {
  button.onclick = () => setIconStyle(button.dataset.icon as IconStyle);
}
setIconStyle(iconStyle);
map.on("dragstart", () => {
  dragged = true;
  setFollowing(false);
});
map.getCanvasContainer().addEventListener("pointerdown", () => (dragged = false), true);
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && !(element("metodo") as HTMLDialogElement).open) closePanels();
});
for (const link of document.querySelectorAll<HTMLAnchorElement>('a[href="#metodo"]')) {
  link.onclick = (event) => {
    event.preventDefault();
    const menu = element("menu");
    if (menu.matches(":popover-open")) menu.hidePopover();
    (element("metodo") as HTMLDialogElement).showModal();
  };
}
setInterval(() => {
  const vehicle = selected();
  if (vehicle) element("card-age").textContent = `há ${ageSeconds(vehicle)} s`;
}, 1000);

async function loadArchive() {
  const response = await fetch("/data/manifest.json");
  if (!response.ok) return;
  const manifest: Manifest = await response.json();
  if (!manifest.days?.length) return;
  element("archive-since").textContent = formatNumericDay(manifest.since.slice(0, 10));
  element("archive-positions").textContent = formatInteger(manifest.positions);
  element("archive-days").textContent = String(manifest.days.length);
  element("archive-vehicles").textContent = formatInteger(manifest.vehicles);
  element("archive-numbers").hidden = false;
}
loadArchive().catch(() => undefined);

map.once("load", async () => {
  // O mapa já recebe o foco pelo canvas do MapLibre; o do deck.gl só repetiria a parada.
  map.getContainer().querySelector("#deckgl-overlay")?.setAttribute("tabindex", "-1");
  setDaylight(map, localHour());
  setInterval(() => setDaylight(map, localHour()), 60_000);
  if (location.hash === "#metodo") (element("metodo") as HTMLDialogElement).showModal();
  await poll();
  const requestedLine = parameters.get("linha");
  if (selectedId) selectBus(selectedId);
  else if (requestedLine) {
    search.value = requestedLine;
    openLineFromSearch();
  }
  setInterval(poll, pollIntervalMilliseconds);
  requestAnimationFrame(draw);
});

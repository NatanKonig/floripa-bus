import "maplibre-gl/dist/maplibre-gl.css";
import "./style.css";
import * as maplibregl from "maplibre-gl";
import { MapboxOverlay } from "@deck.gl/mapbox";
import { PathLayer, ScatterplotLayer } from "@deck.gl/layers";
import { TripsLayer } from "@deck.gl/geo-layers";
import { buildTrips, positionAt, type DayData, type LngLat, type Trip } from "./trips";
import { createControls } from "./controls";

type Color = [number, number, number];

const trailSeconds = 180;

function hexToColor(hex: string): Color {
  const value = parseInt(hex.replace("#", ""), 16);
  return Number.isNaN(value) ? [200, 200, 200] : [(value >> 16) & 255, (value >> 8) & 255, value & 255];
}

const map = new maplibregl.Map({
  container: "map",
  style: "https://tiles.openfreemap.org/styles/dark",
  center: [-48.52, -27.6],
  zoom: window.innerWidth < 600 ? 10.3 : 11.2,
  pitch: 40,
  bearing: -12,
  pixelRatio: Math.min(2, window.devicePixelRatio),
  attributionControl: { compact: true },
});

map.on("load", () => {
  // O estilo escuro pinta pista de aeroporto de preto puro e pede um sprite que não existe.
  for (const layerId of ["aeroway-runway-casing", "aeroway-runway", "aeroway-taxiway", "aeroway-area", "landcover_wood"]) {
    if (map.getLayer(layerId)) map.removeLayer(layerId);
  }
  map.addSource("dem", {
    type: "raster-dem",
    tiles: ["https://s3.amazonaws.com/elevation-tiles-prod/terrarium/{z}/{x}/{y}.png"],
    encoding: "terrarium",
    tileSize: 256,
    maxzoom: 13,
  });
  map.addLayer({
    id: "hillshade",
    type: "hillshade",
    source: "dem",
    paint: { "hillshade-exaggeration": 0.35, "hillshade-shadow-color": "#000000", "hillshade-highlight-color": "#3a4156" },
  });
});

const overlay = new MapboxOverlay({
  interleaved: true,
  getTooltip: ({ object }) => object?.label ?? null,
});
map.addControl(overlay);

interface Head {
  position: LngLat;
  color: Color;
  label: string;
}

async function start() {
  const response = await fetch("/data/day.json");
  if (!response.ok) throw new Error(`day.json: ${response.status}`);
  const data: DayData = await response.json();
  const trips = buildTrips(data);
  const colors = new Map(Object.entries(data.routes).map(([routeId, [, , color]]) => [Number(routeId), hexToColor(color)]));
  const shortName = (routeId: number) => data.routes[routeId]?.[0] ?? "?";
  const shapes = Object.values(data.shapes);

  let visibleTrips = trips;
  let firstSecond = Infinity;
  let lastSecond = -Infinity;
  for (const trip of trips) {
    firstSecond = Math.min(firstSecond, trip.timestamps[0]);
    lastSecond = Math.max(lastSecond, trip.timestamps[trip.timestamps.length - 1]);
  }

  const backgroundLayer = new PathLayer<LngLat[]>({
    id: "shapes",
    data: shapes,
    getPath: (shape) => shape,
    getColor: [120, 140, 180, 40],
    widthMinPixels: 1,
  });

  function render(seconds: number) {
    const heads: Head[] = [];
    for (const trip of visibleTrips) {
      const position = positionAt(trip, seconds);
      if (position) {
        heads.push({ position, color: colors.get(trip.routeId) ?? [200, 200, 200], label: `${shortName(trip.routeId)} · veículo ${trip.vehicleId}` });
      }
    }
    overlay.setProps({
      layers: [
        backgroundLayer,
        new TripsLayer<Trip>({
          id: "trips",
          data: visibleTrips,
          getPath: (trip) => trip.path,
          getTimestamps: (trip) => trip.timestamps,
          getColor: (trip) => colors.get(trip.routeId) ?? [200, 200, 200],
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
          getFillColor: (head) => head.color,
          getLineColor: [255, 255, 255, 220],
          lineWidthMinPixels: 1,
          stroked: true,
          radiusMinPixels: 3.5,
          radiusMaxPixels: 7,
          getRadius: 25,
          pickable: true,
        }),
      ],
    });
    return heads.length;
  }

  createControls({
    firstSecond,
    lastSecond,
    initialSecond: Math.max(firstSecond, 6 * 3600),
    render,
    filter: (routeShortName) => {
      visibleTrips = routeShortName ? trips.filter((trip) => shortName(trip.routeId) === routeShortName) : trips;
    },
  });
  document.getElementById("loading")!.remove();
}

start().catch((error) => {
  document.getElementById("loading")!.textContent = `erro ao carregar: ${error.message}`;
});

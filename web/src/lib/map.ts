import "maplibre-gl/dist/maplibre-gl.css";
import * as maplibregl from "maplibre-gl";

export const blue: [number, number, number] = [20, 70, 160];
export const sky: [number, number, number] = [56, 168, 224];

// Ilha inteira, de Jurerê ao Pântano do Sul.
const island: maplibregl.LngLatBoundsLike = [
  [-48.58, -27.84],
  [-48.36, -27.38],
];

const locale = {
  "Map.Title": "Mapa",
  "AttributionControl.ToggleAttribution": "Mostrar ou esconder créditos",
  "AttributionControl.MapFeedback": "Corrigir o mapa",
};

export function createBaseMap(container: string, options: Partial<maplibregl.MapOptions> = {}): maplibregl.Map {
  // No celular em pé, centro e zoom fixos cortavam o leste da ilha.
  const view: Partial<maplibregl.MapOptions> =
    window.innerWidth < 600
      ? { bounds: island, fitBoundsOptions: { padding: { top: 110, bottom: 130, left: 8, right: 8 } } }
      : { center: [-48.52, -27.6], zoom: 11.2 };
  const map = new maplibregl.Map({
    container,
    style: "https://tiles.openfreemap.org/styles/positron",
    ...view,
    locale,
    pitch: 45,
    bearing: -12,
    maxPitch: 75,
    pixelRatio: Math.min(2, window.devicePixelRatio),
    attributionControl: { compact: true },
    ...options,
  });

  map.on("load", () => {
    // Recolhe os créditos no botão (i): abertos, cobrem os controles no celular.
    map.getContainer().querySelector(".maplibregl-ctrl-attrib")?.classList.remove("maplibregl-compact-show");
    // A água em azul-gelo desenha o contorno da ilha, que no positron some no cinza.
    map.setPaintProperty("background", "background-color", "#f4f6f7");
    map.setPaintProperty("water", "fill-color", "#cfe1ec");

    // Mapterhorn não traz o fundo do mar: com a batimetria do terrarium da AWS,
    // a água descia em degraus e virava paredões cinza na costa.
    // O tilejson não diz o zoom máximo: sem ele, o mapa pede o z13 e recebe 404.
    const elevation: maplibregl.RasterDEMSourceSpecification = {
      type: "raster-dem",
      tiles: ["https://tiles.mapterhorn.com/{z}/{x}/{y}.webp"],
      encoding: "terrarium",
      tileSize: 512,
      maxzoom: 12,
      attribution: '<a href="https://mapterhorn.com/attribution">© Mapterhorn</a>',
    };
    map.addSource("terrain", elevation);
    map.addSource("hillshade", elevation);
    map.addLayer(
      {
        id: "hillshade",
        type: "hillshade",
        source: "hillshade",
        paint: {
          "hillshade-exaggeration": 0.5,
          "hillshade-shadow-color": "#8796ab",
          "hillshade-highlight-color": "#ffffff",
          "hillshade-accent-color": "#b9c4d2",
        },
      },
      "building",
    );
    map.setTerrain({ source: "terrain", exaggeration: 1.3 });

    map.addLayer(
      {
        id: "building-3d",
        type: "fill-extrusion",
        source: "openmaptiles",
        "source-layer": "building",
        minzoom: 12.5,
        paint: {
          "fill-extrusion-color": ["interpolate", ["linear"], ["coalesce", ["get", "render_height"], 6], 0, "#e6e9ed", 40, "#c9d3df", 120, "#aab9cc"],
          "fill-extrusion-height": ["coalesce", ["get", "render_height"], 6],
          "fill-extrusion-base": ["coalesce", ["get", "render_min_height"], 0],
          "fill-extrusion-opacity": ["interpolate", ["linear"], ["zoom"], 12.5, 0, 13.5, 0.9],
          "fill-extrusion-vertical-gradient": true,
        },
      },
      "highway-name-path",
    );
  });
  return map;
}

type Rgb = [number, number, number];

const daylight: { hour: number; sky: Rgb; horizon: Rgb; fog: Rgb; light: Rgb; intensity: number }[] = [
  { hour: 0, sky: [70, 92, 130], horizon: [150, 168, 196], fog: [222, 228, 238], light: [190, 205, 235], intensity: 0.25 },
  { hour: 6, sky: [246, 200, 170], horizon: [252, 228, 206], fog: [244, 236, 230], light: [255, 232, 212], intensity: 0.4 },
  { hour: 9, sky: [188, 217, 239], horizon: [238, 244, 248], fog: [238, 243, 246], light: [255, 255, 255], intensity: 0.5 },
  { hour: 16, sky: [188, 217, 239], horizon: [238, 244, 248], fog: [238, 243, 246], light: [255, 255, 255], intensity: 0.5 },
  { hour: 18.5, sky: [243, 201, 160], horizon: [251, 227, 200], fog: [246, 231, 216], light: [255, 232, 212], intensity: 0.45 },
  { hour: 20.5, sky: [70, 92, 130], horizon: [150, 168, 196], fog: [222, 228, 238], light: [190, 205, 235], intensity: 0.25 },
  { hour: 24, sky: [70, 92, 130], horizon: [150, 168, 196], fog: [222, 228, 238], light: [190, 205, 235], intensity: 0.25 },
];

const cssColor = ([red, green, blue]: Rgb) => `rgb(${Math.round(red)}, ${Math.round(green)}, ${Math.round(blue)})`;
const mixColor = (from: Rgb, to: Rgb, ratio: number): Rgb => [0, 1, 2].map((index) => from[index] + (to[index] - from[index]) * ratio) as Rgb;

export function setDaylight(map: maplibregl.Map, anyHour: number) {
  const hour = ((anyHour % 24) + 24) % 24;
  const next = daylight.findIndex((moment) => moment.hour > hour);
  const from = daylight[Math.max(0, next - 1)];
  const to = daylight[next === -1 ? daylight.length - 1 : next];
  const ratio = to.hour > from.hour ? (hour - from.hour) / (to.hour - from.hour) : 0;
  map.setSky({
    "sky-color": cssColor(mixColor(from.sky, to.sky, ratio)),
    "horizon-color": cssColor(mixColor(from.horizon, to.horizon, ratio)),
    "fog-color": cssColor(mixColor(from.fog, to.fog, ratio)),
    "sky-horizon-blend": 0.5,
    "horizon-fog-blend": 0.5,
    "fog-ground-blend": 0.6,
  });
  // No hemisfério sul o sol do meio-dia fica ao norte: nasce a leste (90°),
  // passa pelo norte (0°) e se põe a oeste (270°).
  const sunAzimuth = (450 - ((hour - 6) / 12) * 180) % 360;
  map.setLight({
    anchor: "map",
    position: [1.5, sunAzimuth, Math.min(75, 30 + Math.abs(12 - hour) * 6)],
    color: cssColor(mixColor(from.light, to.light, ratio)),
    intensity: from.intensity + (to.intensity - from.intensity) * ratio,
  });
}

interface ControlsOptions {
  firstSecond: number;
  lastSecond: number;
  initialSecond: number;
  render: (seconds: number) => number;
  filter: (routeShortName: string) => void;
}

function formatClock(seconds: number): string {
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60) % 24;
  return `${String(hours).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

export function createControls({ firstSecond, lastSecond, initialSecond, render, filter }: ControlsOptions) {
  const panel = document.getElementById("panel")!;
  const play = document.getElementById("play") as HTMLButtonElement;
  const clock = document.getElementById("clock")!;
  const count = document.getElementById("count")!;
  const speed = document.getElementById("speed") as HTMLSelectElement;
  const route = document.getElementById("route") as HTMLInputElement;
  const time = document.getElementById("time") as HTMLInputElement;

  let seconds = initialSecond;
  let playing = true;
  let lastFrame = performance.now();

  time.min = String(Math.floor(firstSecond));
  time.max = String(Math.ceil(lastSecond));
  panel.hidden = false;

  function draw() {
    const buses = render(seconds);
    clock.textContent = formatClock(seconds);
    count.textContent = `${buses} ônibus`;
    time.value = String(Math.floor(seconds));
  }

  // Limitar o passo evita um salto de horas quando a aba volta do segundo plano.
  function frame(now: number) {
    const elapsed = Math.min(0.1, (now - lastFrame) / 1000);
    lastFrame = now;
    if (playing) {
      seconds += elapsed * Number(speed.value) * 60;
      if (seconds > lastSecond) seconds = firstSecond;
      draw();
    }
    requestAnimationFrame(frame);
  }

  function setPlaying(value: boolean) {
    playing = value;
    play.textContent = playing ? "⏸" : "▶";
    play.setAttribute("aria-label", playing ? "pausar" : "tocar");
  }

  play.onclick = () => setPlaying(!playing);
  time.oninput = () => {
    seconds = Number(time.value);
    draw();
  };
  route.oninput = () => {
    filter(route.value.trim());
    draw();
  };

  setPlaying(true);
  draw();
  requestAnimationFrame(frame);
}

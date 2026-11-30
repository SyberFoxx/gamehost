// Two behaviours for the page: reveal sections once, copy the install command,
// and drift a wall of real console output behind the hero.
// Nothing loops on a timer and nothing runs while hidden.

const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const targets = document.querySelectorAll(".reveal");

if (reduced || !("IntersectionObserver" in window)) {
  targets.forEach((el) => el.classList.add("in"));
} else {
  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        entry.target.classList.add("in");
        observer.unobserve(entry.target);
      }
    },
    { rootMargin: "0px 0px -12% 0px" }
  );
  targets.forEach((el) => observer.observe(el));
}

for (const button of document.querySelectorAll(".copy")) {
  const label = button.querySelector(".copy-label");
  const original = label.textContent;

  button.addEventListener("click", async () => {
    const text = button.dataset.copy ?? "";
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      label.textContent = "Select and copy";
      return;
    }
    button.dataset.copied = "true";
    label.textContent = "Copied";
    window.setTimeout(() => {
      button.dataset.copied = "false";
      label.textContent = original;
    }, 1600);
  });
}

// ── hero backdrop: the console the tool supervises ──────────────────────────

const canvas = document.getElementById("hero-bg");

if (canvas) {
  // Lines the tool really prints, short enough to read as texture.
  const output = [
    "$ gamehost list",
    "keepers   corekeeper         6 players",
    "knox      projectzomboid    12 players",
    "dst       dontstarvetogether   8 players",
    "phase running   pid 194820   up 2m30s",
    "game id RaP4jnHQWJbAbrm",
    "ECSManager: found 387 converter type(s)",
    "PugDatabase initialized 3235 datablocks",
    "world creation version is Ck130",
    "timescale = 0",
    "backup keepers: 8 files, 43.9 KiB",
    "pruning archives older than the newest 5",
    "stop keepers: SIGTERM, grace 90s",
    "keepers stopped after 2m30s (exit 0)",
    "steamcmd: update state 0x61 downloading",
    "install: CoreKeeperServer is ready",
    "doctor: ok steamcmd ok display :0",
    "lock held by keepers, refusing a second server",
    "log retention: keeping the newest 10 runs",
    "service install: gamehost-knox.service",
    "$ gamehost status dst",
    "cluster   Don't Starve Together",
  ];

  // Two columns, right-aligned so nothing ever clips at the edge, drifting at
  // different speeds so the wall reads with some depth.
  const layers = [
    { speed: 11, alpha: 0.28, size: 13, x: 24, offset: 0 },
    { speed: 18, alpha: 0.16, size: 13, x: 0.46, offset: -190 },
  ];

  const ctx = canvas.getContext("2d");
  let width = 0;
  let height = 0;
  let lineHeight = 24;
  let visible = true;
  let last = 0;
  let frame = 0;

  const colour = (alpha) => `rgba(163, 169, 184, ${alpha})`;
  const accent = (alpha) => `rgba(56, 189, 248, ${alpha})`;

  function resize() {
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const rect = canvas.getBoundingClientRect();
    width = rect.width;
    height = rect.height;
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    lineHeight = 24;
  }

  function draw() {
    ctx.clearRect(0, 0, width, height);
    ctx.textAlign = "left";
    ctx.textBaseline = "top";

    // One column only on a narrow screen: two would overlap and read as noise.
    const active = width < 700 ? [layers[0]] : layers;

    for (const layer of active) {
      ctx.font = `${layer.size}px "IBM Plex Mono", ui-monospace, monospace`;

      const step = lineHeight;
      // Draw only the lines that can land in the band, indexing the pool
      // cyclically, so the stream never shows a gap or a flicker.
      const span = height + step;
      const shift = ((layer.offset % span) + span) % span;
      const first = Math.floor(-shift / step);
      const count = Math.ceil(span / step) + 1;

      for (let k = 0; k < count; k++) {
        const index = first + k;
        const y = index * step + shift;
        if (y < -step || y > span) continue;

        const line = output[((index % output.length) + output.length) % output.length];
        const isPrompt = line.startsWith("$");
        ctx.fillStyle = isPrompt ? accent(layer.alpha) : colour(layer.alpha);
        const x = typeof layer.x === "number" && layer.x < 1
          ? Math.round(width * layer.x) + 24
          : layer.x;
        ctx.fillText(line, x, y);
      }
    }
  }

  function tick(now) {
    frame = 0;
    const dt = last ? Math.min((now - last) / 1000, 0.05) : 0;
    last = now;

    if (!visible || reduced) return;

    layers[0].offset -= layers[0].speed * dt;
    layers[1].offset -= layers[1].speed * dt;
    draw();
    frame = requestAnimationFrame(tick);
  }

  function start() {
    if (reduced) {
      draw();
      return;
    }
    if (!frame) {
      last = 0;
      frame = requestAnimationFrame(tick);
    }
  }

  function stop() {
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
    last = 0;
  }

  resize();
  draw();

  window.addEventListener("resize", () => {
    resize();
    draw();
  });

  document.addEventListener("visibilitychange", () => {
    if (document.hidden) {
      stop();
    } else {
      start();
    }
  });

  if ("IntersectionObserver" in window) {
    new IntersectionObserver(
      (entries) => {
        visible = entries[0].isIntersecting;
        if (visible) start();
        else stop();
      },
      { threshold: 0 }
    ).observe(canvas);
  } else {
    start();
  }
}

const paths = {
  sidebar: "M3 4h18v16H3zM9 4v16",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0m-2 5 6 6",
  history: "M3 4v6h6M3 10a9 9 0 1 1 2 8M12 7v5l3 2",
  sun: "M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5",
  moon: "M20.5 14A9 9 0 0 1 10 3.5 9 9 0 1 0 20.5 14Z",
  plus: "M5 12h14M12 5v14",
  refresh: "M3 5v5h5M21 19v-5h-5M3 10a9 9 0 0 1 16-4m2 8a9 9 0 0 1-16 4",
  lock: "M7.5 10V7a4.5 4.5 0 0 1 9 0v3M6 10h12q2 0 2 2v7q0 2-2 2H6q-2 0-2-2v-7q0-2 2-2M12 14v3",
  params: "M9 3H7q-2 0-2 3v3q0 3-3 3 3 0 3 3v3q0 3 2 3h2M15 3h2q2 0 2 3v3q0 3 3 3-3 0-3 3v3q0 3-2 3h-2",
  sliders: "M3 7h4m4 0h10M3 17h10m4 0h4M11 7a2 2 0 1 1-4 0 2 2 0 1 1 4 0m6 10a2 2 0 1 1-4 0 2 2 0 1 1 4 0",
  expand: "M4 9V4h5M15 4h5v5M4 15v5h5M15 20h5v-5",
  down: "M6 9l6 6 6-6",
  close: "M6 6l12 12M6 18 18 6",
  network:
    "M7 7l10 4M7 17l10-4M5 9v6 M8 6a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M8 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M22 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0",
  book: "M12 6Q8 3 2 5v14q6-2 10 1 4-3 10-1V5Q16 3 12 6v14",
  play: "M6 4l13 8-13 8z",
  table: "M3 4h18v16H3zM3 10h18M3 15h18M10 10v10",
  fit: "M4 9V4h5m6 0h5v5m0 6v5h-5M9 20H4v-5",
  node: "M4 8l8-5 8 5v9l-8 5-8-5zM4 8l8 5 8-5m-8 5v9",
  edge: "M3 12h17m-6-6 6 6-6 6",
  fragment: "M4 8V4h4m8 0h4v4m0 8v4h-4m-8 0H4v-4M8 8h8v8H8z",
  Клиент: "M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0M4 21v-2q0-5 8-5t8 5v2",
  Шлюз: "M3 8h17l-4-4M21 16H4l4 4",
  Партнёр: "M2 9l10-6 10 6zM5 12v6m5-6v6m4-6v6m5-6v6M3 21h18",
  Хранилище: "M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0",
};
const glyph = (name, size = 17) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" stroke="currentColor" fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${Object.hasOwn(paths, name) ? paths[name] : paths.node}"/></svg>`;
document.querySelectorAll("[data-icon]").forEach((el) => (el.innerHTML = glyph(el.dataset.icon)));

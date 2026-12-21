import Link from "next/link";

const strokes = {
  home: "m3 10 9-7.5 9 7.5v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1Z",
  folder: "M3 5a1 1 0 0 1 1-1h5l2.5 3H20a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1Zm0 5h18",
  page: "M5 4a2 2 0 0 1 2-2h7l5 5v13a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2Zm9-2v6h5M9 12h6m-6 4h4",
  image: "M5 3h14q2 0 2 2v14q0 2-2 2H5q-2 0-2-2V5q0-2 2-2Zm-2 14 5-5 4 4 5-6 4 4M10 8a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0",
  send: "M21 3 3 10.5l7.5 3 3 7.5L21 3ZM10.5 13.5 21 3",
  users: "M14 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM2.5 20c.4-7.5 14.6-7.5 15 0M17 4.5a3.6 3.6 0 0 1 0 7M18.5 15q3 1 3.5 5",
  bell: "M5.5 10a6.5 6.5 0 1 1 13 0c0 4.5 2 5.5 2 7.5h-17c0-2 2-3 2-7.5ZM10 21q2 1.5 4 0",
  tune: "M3 7h3m5 0h10M3 17h10m5 0h3M11 7a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0Zm7 10a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0Z",
  logout: "M10 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h5M9 12h12m-5-5 5 5-5 5",
  chat: "M4 20.5 5 17a9 9 0 1 1 3.7 2.6L4 20.5ZM8 10h8m-8 4h5",
  eye: "M2 12s3-7 10-7 10 7 10 7-3 7-10 7S2 12 2 12Zm13 0a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z",
  arrow: "M4 12h16m-6-6 6 6-6 6",
  external: "M5.5 18.5 18 6M6.5 6H18v11.5",
  expand: "M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5",
  restore: "M9 4v5H4m16 0h-5V4m0 16v-5h5M4 15h5v5",
  down: "m6 9 6 6 6-6",
  check: "m4 12 5 5 11-11",
  plus: "M12 4v16M4 12h16",
  close: "m6 6 12 12M6 18 18 6",
  menu: "M3 7.5h18M3 16.5h18",
  globe: "M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM2 12h20M12 2c-6 5.4-6 14.6 0 20 6-5.4 6-14.6 0-20Z",
  system: "M4 3.5h16a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2ZM12 16.5v4m-4.5 0h9",
  light: "M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0ZM12 1v2m0 18v2M1 12h2m18 0h2M4.2 4.2l1.5 1.5m12.6 12.6 1.5 1.5m0-15.6-1.5 1.5M5.7 18.3l-1.5 1.5",
  dark: "M21 14.1A9.3 9.3 0 0 1 9.9 3 9.4 9.4 0 1 0 21 14.1Z",
  pen: "m4 16 13-13a2 2 0 0 1 3 0l1 1a2 2 0 0 1 0 3L8 20l-6 2 2-6Zm11-11 4 4M4 16l4 4",
  compass: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0Zm-5.6-4.4-2.6 6.2-6.2 2.6 2.6-6.2Z",
  search: "M17.5 10.5a7 7 0 1 1-14 0 7 7 0 0 1 14 0ZM16 16l5 5",
  list: "M8 5h13M8 12h13M8 19h13M3 5h.6M3 12h.6M3 19h.6",
  grid: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  rss: "M4 4a16 16 0 0 1 16 16M4 10a10 10 0 0 1 10 10m-7.7-1a1.4 1.4 0 1 1-2.8 0 1.4 1.4 0 1 1 2.8 0Z",
  link: "m9.5 14.5 5-5m-4.2-2 3.2-3.2a4.4 4.4 0 0 1 6.2 6.2l-3.2 3.2M7.5 10.3l-3.2 3.2a4.4 4.4 0 0 0 6.2 6.2l3.2-3.2",
  clock: "M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 1 1 19 0ZM12 6.7V12l3.5 2.2",
  bookmark: "M5 5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16l-7-4.5L5 21Z",
  layers: "m2 7 10-5 10 5-10 5ZM2 12l10 5 10-5M2 17l10 5 10-5",
  stars: "M9.5 4C8 10 8 11 2 13c6 1.5 6.5 2 7.5 8 1.5-6 2-6.5 8-8-6-2-6.5-3-8-9ZM19 2v6m-3-3h6m-2 12v4m-2-2h4",
  trash: "M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13M10 11v6m4-6v6",
};

export type SymbolName = keyof typeof strokes;
export function Icon({ name, size = 18 }: { name: SymbolName; size?: number }) {
  return <svg aria-hidden="true" width={size} height={size} viewBox="0 0 24 24" stroke="currentColor" strokeWidth="1.8"
    strokeLinecap="round" strokeLinejoin="round" fill="none"><path d={strokes[name]} /></svg>;
}

export function Wordmark() {
  return <Link className="is-wordmark" href="/" data-route-transition="none" aria-label="星屿 Xingyu">
    <svg width="41" height="38" viewBox="0 0 44 40" fill="currentColor" aria-hidden="true">
      <path d="M2 29c9-4 12-17 18-17s8 10 12 11.2c-5-.4-9 .3-14.2 2.4C10 28.5 7 30 2 29Z"/>
      <path d="M5 33c10-.5 20-10.2 36-5.3-10 .8-12 2.4-21 5.3-6.2 2-11 1.8-15 0Z"/>
      <path d="M32 1c1.5 7.4 2.8 8.5 10 10-7.2 1.5-8.5 2.6-10 10-1.5-7.4-2.6-8.5-10-10 7.4-1.5 8.5-2.6 10-10Z"/>
    </svg>
    <span>星屿</span><b>Xingyu</b>
  </Link>;
}

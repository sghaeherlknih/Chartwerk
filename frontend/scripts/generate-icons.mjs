/**
 * Writes the PNG app icons (web app manifest, Apple home screen) next to public/icon.svg.
 *
 * The design is the one of public/icon.svg on a 64-unit grid: a framed square with three
 * candles. It consists only of axis-aligned rectangles, so every pixel's coverage is computed
 * exactly (anti-aliased edges at any size) and no image library is needed.
 *
 * Run after changing the icon: node scripts/generate-icons.mjs
 */
import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { deflateSync } from "node:zlib";

const PUBLIC_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "public");

const BACKGROUND = "#07090d";
const ACCENT = "#f9ad2b";
const WICK = "#8a94a4";
const UP = "#26a69a";
const DOWN = "#ef5350";

/** Rectangles [x, y, width, height, colour] on the 64-unit grid, painted in order. */
function frame() {
  // public/icon.svg: a 3-unit stroke centred on the square from 4 to 60.
  return [
    [2.5, 2.5, 59, 3, ACCENT],
    [2.5, 58.5, 59, 3, ACCENT],
    [2.5, 2.5, 3, 59, ACCENT],
    [58.5, 2.5, 3, 59, ACCENT],
  ];
}

function candles() {
  const wick = (x, from, to) => [x - 1, from, 2, to - from, WICK];
  return [
    wick(18, 32, 40), wick(18, 24, 28),
    wick(30, 38, 44), wick(30, 20, 34), wick(30, 14, 16),
    wick(42, 26, 36), wick(42, 16, 22),
    [15, 28, 6, 8, UP],
    [27, 20, 6, 14, DOWN],
    [39, 22, 6, 10, UP],
  ];
}

function parseColour(hex) {
  return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
}

/**
 * Renders the shapes into an RGB buffer of size × size pixels: the 64-unit grid fills the icon,
 * or, with `fit`, the shapes' bounding box is centred and scaled to that share of the size.
 */
function render(size, shapes, fit) {
  const pixels = new Float64Array(size * size * 3);
  const background = parseColour(BACKGROUND);
  for (let i = 0; i < size * size; i++) pixels.set(background, i * 3);
  let scale = size / 64;
  let offsetX = 0;
  let offsetY = 0;
  if (fit) {
    const minX = Math.min(...shapes.map(([x]) => x));
    const minY = Math.min(...shapes.map(([, y]) => y));
    const maxX = Math.max(...shapes.map(([x, , width]) => x + width));
    const maxY = Math.max(...shapes.map(([, y, , height]) => y + height));
    scale = (fit * size) / Math.max(maxX - minX, maxY - minY);
    offsetX = size / 2 - ((minX + maxX) / 2) * scale;
    offsetY = size / 2 - ((minY + maxY) / 2) * scale;
  }
  for (const [x, y, width, height, colour] of shapes) {
    const rgb = parseColour(colour);
    const left = offsetX + x * scale;
    const top = offsetY + y * scale;
    const right = left + width * scale;
    const bottom = top + height * scale;
    for (let py = Math.max(0, Math.floor(top)); py < Math.min(size, Math.ceil(bottom)); py++) {
      const coverY = Math.min(bottom, py + 1) - Math.max(top, py);
      for (let px = Math.max(0, Math.floor(left)); px < Math.min(size, Math.ceil(right)); px++) {
        const coverage = coverY * (Math.min(right, px + 1) - Math.max(left, px));
        const index = (py * size + px) * 3;
        for (let c = 0; c < 3; c++) pixels[index + c] += (rgb[c] - pixels[index + c]) * coverage;
      }
    }
  }
  return pixels;
}

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});

function crc32(buffer) {
  let crc = 0xffffffff;
  for (const byte of buffer) crc = CRC_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const length = Buffer.alloc(4);
  length.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body));
  return Buffer.concat([length, body, crc]);
}

/** Encodes an RGB buffer as an 8-bit truecolour PNG. */
function png(size, pixels) {
  const header = Buffer.alloc(13);
  header.writeUInt32BE(size, 0);
  header.writeUInt32BE(size, 4);
  header.set([8, 2, 0, 0, 0], 8);
  const raw = Buffer.alloc(size * (size * 3 + 1));
  for (let y = 0; y < size; y++) {
    raw[y * (size * 3 + 1)] = 0; // filter: none
    for (let i = 0; i < size * 3; i++) raw[y * (size * 3 + 1) + 1 + i] = Math.round(pixels[y * size * 3 + i]);
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", header),
    chunk("IDAT", deflateSync(raw, { level: 9 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

const ICONS = [
  { file: "icon-192.png", size: 192, shapes: [...frame(), ...candles()] },
  { file: "icon-512.png", size: 512, shapes: [...frame(), ...candles()] },
  // Launchers may cut maskable icons to a circle (safe zone: radius 40 %): candles only, centred
  // in a square whose corners stay inside that circle.
  { file: "icon-maskable-512.png", size: 512, shapes: candles(), fit: 0.56 },
  { file: "apple-touch-icon.png", size: 180, shapes: [...frame(), ...candles()] },
];

for (const icon of ICONS) {
  writeFileSync(join(PUBLIC_DIR, icon.file), png(icon.size, render(icon.size, icon.shapes, icon.fit)));
  console.log(`wrote public/${icon.file}`);
}

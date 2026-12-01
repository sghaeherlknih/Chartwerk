/**
 * Decorative instrument dial for the sign-in pages: a tick ring, a sweeping amber sector and a
 * small candlestick group in the centre. Purely visual, hidden from assistive technology.
 */

const CENTER = 240;
const OUTER_RADIUS = 200;
const TICK_COUNT = 120;

/** Point on a circle around the centre; 0 degrees is the top, angles grow clockwise. */
function polar(radius: number, degrees: number): { x: number; y: number } {
  const radians = ((degrees - 90) * Math.PI) / 180;
  return { x: CENTER + radius * Math.cos(radians), y: CENTER + radius * Math.sin(radians) };
}

function sectorPath(radius: number, fromDegrees: number, toDegrees: number): string {
  const start = polar(radius, fromDegrees);
  const end = polar(radius, toDegrees);
  return `M ${CENTER} ${CENTER} L ${start.x} ${start.y} A ${radius} ${radius} 0 0 1 ${end.x} ${end.y} Z`;
}

const ticks = Array.from({ length: TICK_COUNT }, (_, index) => {
  const degrees = (index * 360) / TICK_COUNT;
  const isMajor = index % 5 === 0;
  return { degrees, inner: polar(isMajor ? 182 : 188, degrees), outer: polar(196, degrees), isMajor };
});

const candles = [
  { x: 214, wickTop: 214, wickBottom: 270, bodyTop: 226, bodyHeight: 30, rising: true },
  { x: 236, wickTop: 200, wickBottom: 262, bodyTop: 210, bodyHeight: 38, rising: false },
  { x: 258, wickTop: 208, wickBottom: 276, bodyTop: 220, bodyHeight: 42, rising: true },
];

export function AuthShowcase() {
  const sweepEdge = polar(OUTER_RADIUS, -40);
  return (
    <svg viewBox="0 0 480 480" aria-hidden="true" focusable="false" className="w-full max-w-[460px]">
      <g stroke="var(--border)" fill="none">
        <circle cx={CENTER} cy={CENTER} r={OUTER_RADIUS} />
        <circle cx={CENTER} cy={CENTER} r={150} strokeDasharray="2 6" />
        <circle cx={CENTER} cy={CENTER} r={110} />
        <line x1={CENTER} y1={20} x2={CENTER} y2={48} />
        <line x1={CENTER} y1={432} x2={CENTER} y2={460} />
        <line x1={20} y1={CENTER} x2={48} y2={CENTER} />
        <line x1={432} y1={CENTER} x2={460} y2={CENTER} />
      </g>
      <g stroke="var(--muted-foreground)">
        {ticks.map((tick) => (
          <line
            key={tick.degrees}
            x1={tick.inner.x}
            y1={tick.inner.y}
            x2={tick.outer.x}
            y2={tick.outer.y}
            strokeOpacity={tick.isMajor ? 0.55 : 0.25}
          />
        ))}
      </g>
      <g className="animate-sweep">
        <path d={sectorPath(OUTER_RADIUS, -80, -40)} fill="var(--primary)" fillOpacity={0.08} />
        <line x1={CENTER} y1={CENTER} x2={sweepEdge.x} y2={sweepEdge.y} stroke="var(--primary)" strokeOpacity={0.7} />
      </g>
      <circle cx={CENTER} cy={CENTER} r={72} fill="var(--card)" stroke="var(--border)" />
      {candles.map((candle) => {
        const color = candle.rising ? "var(--market-up)" : "var(--market-down)";
        return (
          <g key={candle.x}>
            <line x1={candle.x + 4} y1={candle.wickTop} x2={candle.x + 4} y2={candle.wickBottom} stroke={color} strokeWidth={2} />
            <rect x={candle.x} y={candle.bodyTop} width={8} height={candle.bodyHeight} fill={color} />
          </g>
        );
      })}
      <circle cx={polar(150, -62).x} cy={polar(150, -62).y} r={4} fill="var(--muted-foreground)" />
      <circle cx={polar(124, 64).x} cy={polar(124, 64).y} r={4} fill="var(--muted-foreground)" />
      <circle cx={polar(164, 168).x} cy={polar(164, 168).y} r={6} fill="var(--primary)" />
    </svg>
  );
}

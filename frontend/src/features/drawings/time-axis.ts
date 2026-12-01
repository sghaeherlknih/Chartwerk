/**
 * Converts between bar times and the chart's logical bar index. Times between two bars map to
 * fractional indices; times before the first or after the last bar continue the outer spacing.
 * Drawings store times, so they stay put when the timeframe changes.
 */

/** Logical index of `time` within sorted bar times. */
export function timeToLogical(times: readonly number[], time: number): number {
  const count = times.length;
  if (count === 0) {
    return 0;
  }
  if (count === 1) {
    return 0;
  }
  if (time <= times[0]) {
    return (time - times[0]) / (times[1] - times[0]);
  }
  if (time >= times[count - 1]) {
    return count - 1 + (time - times[count - 1]) / (times[count - 1] - times[count - 2]);
  }
  let low = 0;
  let high = count - 1;
  while (high - low > 1) {
    const middle = Math.floor((low + high) / 2);
    if (times[middle] <= time) {
      low = middle;
    } else {
      high = middle;
    }
  }
  return low + (time - times[low]) / (times[high] - times[low]);
}

/** Bar time at a (possibly fractional or out-of-range) logical index. */
export function logicalToTime(times: readonly number[], logical: number): number {
  const count = times.length;
  if (count === 0) {
    return 0;
  }
  if (count === 1) {
    return times[0];
  }
  if (logical <= 0) {
    return times[0] + logical * (times[1] - times[0]);
  }
  if (logical >= count - 1) {
    return times[count - 1] + (logical - (count - 1)) * (times[count - 1] - times[count - 2]);
  }
  const index = Math.floor(logical);
  return times[index] + (logical - index) * (times[index + 1] - times[index]);
}

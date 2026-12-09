// Keeps the head and the tail: generated ids differ at the end (ev-...-643), digests at
// both ends, so the middle is the part that can go.
export function middle(value: string, max: number): string {
  if (value.length <= max) return value;
  const keep = max - 1;
  const head = Math.ceil(keep / 2);
  return `${value.slice(0, head)}…${value.slice(value.length - (keep - head))}`;
}

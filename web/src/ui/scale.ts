/** Round numbers for an axis that starts at zero and has room for all values. */
export function scale(values: number[]) {
  const low = Math.min(0, ...values), high = Math.max(0, ...values)
  const rough = (high - low) / 4 || 1
  const power = 10 ** Math.floor(Math.log10(rough))
  let step = [1, 2, 5, 10].find((n) => n * power >= rough)! * power
  // Half a conversation is no help.
  if (step < 1 && values.every(Number.isInteger)) step = 1
  const from = Math.floor(low / step), to = Math.max(from + 1, Math.ceil(high / step))
  return Array.from({ length: to - from + 1 }, (_, n) => Number(((from + n) * step).toPrecision(12)))
}

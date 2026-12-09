// Ring geometry for the pie and donut marks. A circle of radius r has circumference 2*PI*r; each value
// is an arc of it, as long as its share of total, starting where the arc before it ends. A pie is
// one ring of the counts; a ring of rates is one value over a total of 1.

// ringSlices returns [{ i, value, c, len, off }] for values on a circle of radius r: len is the arc
// (a dash length) and off the dash offset that starts it. total defaults to the sum of the values.
export function ringSlices(values, r, total = values.reduce((a, b) => a + b, 0)) {
  const c = 2 * Math.PI * r;
  let acc = 0;
  return values.map((value, i) => {
    const frac = value / total;
    const s = { i, value, c, len: frac * c, off: -acc * c };
    acc += frac;
    return s;
  });
}

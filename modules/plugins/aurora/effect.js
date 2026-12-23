export default function create({ ctx, params, color, rgba }) {
  let w = 0, h = 0, time = 0;
  const bands = [[0.22, 0.0, 1], [0.36, 2.1, 0], [0.3, 4.4, 1], [0.48, 1.2, 0]];
  return {
    scale: 0.25, // soft shapes: draw small, let the browser stretch
    resize(nw, nh) { w = nw; h = nh; },
    frame(t, dt) {
      time += dt * params.speed / 60;
      ctx.clearRect(0, 0, w, h);
      ctx.globalCompositeOperation = 'lighter';
      const step = Math.max(6, w / 60);
      for (const [base, phase, own] of bands) {
        const paint = own ? color : (a) => rgba(params.color2, a);
        for (let x = -step; x < w + step; x += step) {
          const u = x / w * 5;
          const y = h * base + Math.sin(u + time * 0.5 + phase) * h * 0.09 + Math.sin(u * 2.3 - time * 0.33 + phase) * h * 0.05;
          const len = h * (0.34 + 0.16 * Math.sin(u * 1.7 + time * 0.7 + phase * 2));
          const a = params.strength / 100 * (0.16 + 0.14 * Math.sin(u * 3.1 + time + phase));
          const g = ctx.createLinearGradient(0, y - len * 0.35, 0, y + len);
          g.addColorStop(0, paint(0)); g.addColorStop(0.3, paint(Math.max(0, a))); g.addColorStop(1, paint(0));
          ctx.fillStyle = g;
          ctx.fillRect(x, y - len * 0.35, step * 1.6, len * 1.35);
        }
      }
      ctx.globalCompositeOperation = 'source-over';
    },
  };
}

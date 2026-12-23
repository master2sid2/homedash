export default function create({ ctx, params, color }) {
  let w = 0, h = 0, time = 0;
  const flies = Array.from({ length: params.count }, () => ({ x: Math.random(), y: Math.random(), a: Math.random() * 6.283, b: Math.random() * 6.283, s: 0.4 + Math.random() * 0.6 }));
  return {
    resize(nw, nh) { w = nw; h = nh; },
    frame(t, dt) {
      time += dt * params.speed / 60;
      ctx.clearRect(0, 0, w, h);
      for (const f of flies) {
        const x = (f.x + Math.sin(time * 0.31 * f.s + f.a) * 0.09 + Math.sin(time * 0.13 + f.b) * 0.05) * w;
        const y = (f.y + Math.cos(time * 0.27 * f.s + f.b) * 0.1) * h;
        const r = params.size * f.s, glow = 0.25 + 0.35 * (1 + Math.sin(t * (0.5 + f.s) + f.a)) / 2;
        const g = ctx.createRadialGradient(x, y, 0, x, y, r);
        g.addColorStop(0, color(glow)); g.addColorStop(0.15, color(glow * 0.55)); g.addColorStop(1, color(0));
        ctx.fillStyle = g; ctx.fillRect(x - r, y - r, r * 2, r * 2);
      }
    },
  };
}

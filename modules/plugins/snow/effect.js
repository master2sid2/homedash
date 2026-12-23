export default function create({ ctx, params, color }) {
  let w = 0, h = 0, flakes = [];
  return {
    resize(nw, nh) {
      w = nw; h = nh;
      flakes = Array.from({ length: params.count }, () => ({ x: Math.random() * w, y: Math.random() * h, z: 0.3 + Math.random() * 0.7, p: Math.random() * 6.283 }));
    },
    frame(t, dt) {
      ctx.clearRect(0, 0, w, h);
      const wind = Math.sin(t * 0.13) * 14;
      for (const f of flakes) {
        f.y += f.z * params.speed * 1.6 * dt; f.x += (wind * f.z + Math.sin(t * 0.8 + f.p) * 12) * dt;
        if (f.y > h + 4) { f.y = -4; f.x = Math.random() * w; }
        f.x = (f.x + w) % w;
        ctx.fillStyle = color(0.25 + f.z * 0.6);
        ctx.beginPath(); ctx.arc(f.x, f.y, f.z * 2.6, 0, 6.283); ctx.fill();
      }
    },
  };
}

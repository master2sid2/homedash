export default function create({ ctx, params, color }) {
  let w = 0, h = 0, drops = [], rings = [];
  const drop = (y) => ({ x: Math.random() * (w + 300) - 150, y, z: 0.4 + Math.random() * 0.6 });
  const k = Math.tan(params.slant * Math.PI / 180);
  return {
    resize(nw, nh) { w = nw; h = nh; rings = []; drops = Array.from({ length: params.count }, () => drop(Math.random() * h)); },
    frame(t, dt) {
      ctx.clearRect(0, 0, w, h);
      drops.forEach((d, i) => {
        const v = d.z * params.speed * 16 * dt, len = d.z * 22;
        d.y += v; d.x += v * k;
        ctx.strokeStyle = color(d.z * 0.45); ctx.lineWidth = d.z * 1.3;
        ctx.beginPath(); ctx.moveTo(d.x, d.y); ctx.lineTo(d.x - len * k, d.y - len); ctx.stroke();
        if (d.y > h) { if (d.z > 0.7) rings.push({ x: d.x, r: 1 }); drops[i] = drop(-20); }
      });
      rings = rings.filter((r) => (r.r += dt * 34) < 14);
      for (const r of rings) {
        ctx.strokeStyle = color(0.4 * (1 - r.r / 14)); ctx.lineWidth = 1;
        ctx.beginPath(); ctx.ellipse(r.x, h - 3, r.r, r.r * 0.3, 0, 0, 6.283); ctx.stroke();
      }
    },
  };
}

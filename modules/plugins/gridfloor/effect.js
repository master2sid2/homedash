export default function create({ ctx, params, color }) {
  let w = 0, h = 0, off = 0;
  return {
    resize(nw, nh) { w = nw; h = nh; },
    frame(t, dt) {
      off = (off + dt * params.speed / 60) % 1;
      ctx.clearRect(0, 0, w, h);
      const y0 = h * params.horizon / 100, d = h - y0, a = params.strength / 100;
      const g = ctx.createLinearGradient(0, y0, 0, h);
      g.addColorStop(0, color(0)); g.addColorStop(1, color(a));
      ctx.strokeStyle = g; ctx.lineWidth = 1; ctx.beginPath();
      for (let i = -30; i <= 30; i++) { ctx.moveTo(w / 2 + i * w * 0.012, y0); ctx.lineTo(w / 2 + i * w * 0.16, h); }
      ctx.stroke();
      for (let i = 0; i < 26; i++) {
        const z = i + 1 - off, y = y0 + d / z;
        ctx.strokeStyle = color(a * Math.min(1, 1.6 / z)); ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(w, y); ctx.stroke();
      }
      const s = ctx.createLinearGradient(0, y0 - d * 0.5, 0, y0);
      s.addColorStop(0, color(0)); s.addColorStop(1, color(a * 0.35));
      ctx.fillStyle = s; ctx.fillRect(0, y0 - d * 0.5, w, d * 0.5);
    },
  };
}
